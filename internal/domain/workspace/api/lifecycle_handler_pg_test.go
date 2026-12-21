package api_test

import (
	"testing"

	"connectrpc.com/connect"

	workspacev1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace"
)

func TestWorkspaceHandlerPGInvitationAcceptMembershipAndGuards(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "owner")
	insertUserWithEmail(t, "invitee", "Target@Example.com")
	insertUserWithEmail(t, "wrong", "wrong@example.com")
	insertUser(t, "linkuser")
	insertUserWithEmail(t, "late", "late@example.com")
	insertUserWithEmail(t, "cross", "cross@example.com")

	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	invitee := startWorkspaceServer(t, testDB, testActor(t, "invitee", ""))
	wrong := startWorkspaceServer(t, testDB, testActor(t, "wrong", ""))
	linkuser := startWorkspaceServer(t, testDB, testActor(t, "linkuser", ""))
	late := startWorkspaceServer(t, testDB, testActor(t, "late", ""))
	cross := startWorkspaceServer(t, testDB, testActor(t, "cross", ""))

	wsResp, err := owner.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Accept WS",
		Slug: "accept-ws",
	}))
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	wsID := wsResp.Msg.GetWorkspace().GetId()
	ws2Resp, err := cross.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Cross WS",
		Slug: "cross-ws",
	}))
	if err != nil {
		t.Fatalf("create cross workspace: %v", err)
	}
	ws2ID := ws2Resp.Msg.GetWorkspace().GetId()

	invResp, err := owner.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: wsID,
		Email:       strPtr("target@example.com"),
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN,
	}))
	if err != nil {
		t.Fatalf("create invitation: %v", err)
	}
	invite := invResp.Msg.GetInvitation()

	// Non-target user is rejected and gets no membership.
	requireCode(t, func() error {
		_, err := wrong.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: invite.GetToken(),
		}))
		return err
	}(), connect.CodePermissionDenied)
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = 'wrong'", wsID); got != 0 {
		t.Fatalf("non-target membership rows = %d, want 0", got)
	}
	if got := countRows(t, "workspace_invitations", "id = $1 AND status = 'pending'", invite.GetId()); got != 1 {
		t.Fatalf("invitation status changed after non-target rejection: pending rows = %d", got)
	}

	// Matching email (case-insensitive) accepts and joins with the invited role.
	accepted, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
		Token: invite.GetToken(),
	}))
	if err != nil || accepted.Msg.GetInvitation().GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_ACCEPTED {
		t.Fatalf("accept invitation = %+v err=%v", accepted, err)
	}
	if role, deletedAt, config := queryMembership(t, wsID, "invitee"); role != "admin" || deletedAt.Valid || config != "{}" {
		t.Fatalf("accepted membership = role:%q deleted:%v config:%q", role, deletedAt, config)
	}
	memberResp, err := owner.client.GetWorkspaceMember(ctx, connect.NewRequest(&workspacev1.GetWorkspaceMemberRequest{
		WorkspaceId: wsID,
		UserId:      "invitee",
	}))
	if err != nil || memberResp.Msg.GetMember().GetRole() != workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN {
		t.Fatalf("GetWorkspaceMember after accept = %+v err=%v", memberResp, err)
	}
	requireCode(t, func() error {
		_, err := invitee.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: invite.GetToken(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = 'invitee'", wsID); got != 1 {
		t.Fatalf("invitee membership rows after repeat accept = %d, want 1", got)
	}

	// Reusable link joins a new user and repeated accepts stay idempotent.
	linkResp, err := owner.client.CreateWorkspaceLinkInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceLinkInvitationRequest{
		WorkspaceId: wsID,
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER,
	}))
	if err != nil {
		t.Fatalf("create link invitation: %v", err)
	}
	link := linkResp.Msg.GetInvitation()
	for i := 0; i < 2; i++ {
		linkAccepted, err := linkuser.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: link.GetToken(),
		}))
		if err != nil || linkAccepted.Msg.GetInvitation().GetStatus() != workspacev1.WorkspaceInvitationStatus_WORKSPACE_INVITATION_STATUS_PENDING {
			t.Fatalf("link accept #%d = %+v err=%v", i+1, linkAccepted, err)
		}
	}
	if role, deletedAt, _ := queryMembership(t, wsID, "linkuser"); role != "viewer" || deletedAt.Valid {
		t.Fatalf("link user membership = role:%q deleted:%v", role, deletedAt)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = 'linkuser'", wsID); got != 1 {
		t.Fatalf("link user membership rows = %d, want 1", got)
	}

	// Expired and revoked invitations are rejected without joining.
	expiredResp, err := owner.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: wsID,
	}))
	if err != nil {
		t.Fatalf("create expiring invitation: %v", err)
	}
	execSQL(t, `UPDATE workspace_invitations SET expires_at = now() - interval '1 hour' WHERE id = $1`, expiredResp.Msg.GetInvitation().GetId())
	requireCode(t, func() error {
		_, err := late.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: expiredResp.Msg.GetInvitation().GetToken(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = 'late'", wsID); got != 0 {
		t.Fatalf("expired accept membership rows = %d, want 0", got)
	}

	revokedResp, err := owner.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: wsID,
	}))
	if err != nil {
		t.Fatalf("create revocable invitation: %v", err)
	}
	if _, err := owner.client.RevokeWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.RevokeWorkspaceInvitationRequest{
		WorkspaceId: wsID,
		Id:          revokedResp.Msg.GetInvitation().GetId(),
	})); err != nil {
		t.Fatalf("revoke invitation: %v", err)
	}
	requireCode(t, func() error {
		_, err := late.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: revokedResp.Msg.GetInvitation().GetToken(),
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = 'late'", wsID); got != 0 {
		t.Fatalf("revoked accept membership rows = %d, want 0", got)
	}
	requireCode(t, func() error {
		_, err := late.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
			Token: "does-not-exist",
		}))
		return err
	}(), connect.CodeNotFound)

	// Token acceptance works even when the actor is scoped to another workspace.
	crossWS2 := startWorkspaceServer(t, testDB, testActor(t, "cross", ws2ID))
	crossInvResp, err := owner.client.CreateWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceInvitationRequest{
		WorkspaceId: wsID,
		Email:       strPtr("cross@example.com"),
		Role:        workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER,
	}))
	if err != nil {
		t.Fatalf("create cross invitation: %v", err)
	}
	if _, err := crossWS2.client.AcceptWorkspaceInvitation(ctx, connect.NewRequest(&workspacev1.AcceptWorkspaceInvitationRequest{
		Token: crossInvResp.Msg.GetInvitation().GetToken(),
	})); err != nil {
		t.Fatalf("scoped cross accept: %v", err)
	}
	if role, deletedAt, _ := queryMembership(t, wsID, "cross"); role != "member" || deletedAt.Valid {
		t.Fatalf("cross-workspace accepted membership = role:%q deleted:%v", role, deletedAt)
	}
}

func TestWorkspaceHandlerPGMemberLeaveRemoveCleanupAndGuards(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "admin", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	admin := startWorkspaceServer(t, testDB, testActor(t, "admin", ""))
	member := startWorkspaceServer(t, testDB, testActor(t, "member", ""))
	viewer := startWorkspaceServer(t, testDB, testActor(t, "viewer", ""))
	outsider := startWorkspaceServer(t, testDB, testActor(t, "outsider", ""))

	wsResp, err := owner.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Lifecycle WS",
		Slug: "lifecycle-ws",
	}))
	if err != nil {
		t.Fatalf("create ws1: %v", err)
	}
	wsID := wsResp.Msg.GetWorkspace().GetId()
	ws2Resp, err := outsider.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Other WS",
		Slug: "other-ws",
	}))
	if err != nil {
		t.Fatalf("create ws2: %v", err)
	}
	ws2ID := ws2Resp.Msg.GetWorkspace().GetId()
	for _, item := range []struct {
		userID string
		role   workspacev1.WorkspaceMemberRole
	}{
		{"admin", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_ADMIN},
		{"member", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_MEMBER},
		{"viewer", workspacev1.WorkspaceMemberRole_WORKSPACE_MEMBER_ROLE_VIEWER},
	} {
		if _, err := owner.client.AddWorkspaceMember(ctx, connect.NewRequest(&workspacev1.AddWorkspaceMemberRequest{
			WorkspaceId: wsID,
			UserId:      item.userID,
			Role:        item.role,
		})); err != nil {
			t.Fatalf("add %s: %v", item.userID, err)
		}
	}
	insertWorkspaceMember(t, ws2ID, "member", "member")
	outsiderWS2 := startWorkspaceServer(t, testDB, testActor(t, "outsider", ws2ID))

	execSQL(t, `INSERT INTO projects (id, name, user_id, workspace_id) VALUES
		('api-proj-1', 'API Project 1', 'owner', $1),
		('api-proj-2', 'API Project 2', 'outsider', $2)`, wsID, ws2ID)
	execSQL(t, `INSERT INTO workspace_teams (id, workspace_id, name, identifier, created_by) VALUES
		('api-team-1', $1, 'API Team 1', 'AT1', 'owner'),
		('api-team-2', $2, 'API Team 2', 'AT2', 'outsider')`, wsID, ws2ID)
	execSQL(t, `INSERT INTO workspace_team_members (team_id, workspace_id, user_id, role) VALUES
		('api-team-1', $1, 'member', 'member'),
		('api-team-1', $1, 'viewer', 'member'),
		('api-team-2', $2, 'member', 'member')`, wsID, ws2ID)
	execSQL(t, `INSERT INTO devices (device_id, identity_source, user_id, workspace_id, visibility, shared_from_device_id) VALUES
		('api-dev-member-private', 'machine-id', 'member', $1, 'private', NULL),
		('api-dev-member-shared', 'machine-id', 'member', $1, 'public', 'api-dev-personal'),
		('api-dev-member-public', 'machine-id', 'member', $1, 'public', NULL),
		('api-dev-member-personal', 'machine-id', 'member', NULL, 'private', NULL),
		('api-dev-member-b-private', 'machine-id', 'member', $2, 'private', NULL),
		('api-dev-viewer-private', 'machine-id', 'viewer', $1, 'private', NULL)`, wsID, ws2ID)
	execSQL(t, `INSERT INTO resource_permissions (resource_type, resource_id, workspace_id, access_level, user_id) VALUES
		('agent', 'api-agent-1', $1, 'edit', 'member'),
		('agent', 'api-agent-1', $2, 'edit', 'member'),
		('agent', 'api-agent-1', $1, 'edit', 'viewer'),
		('agent', 'api-agent-1', $1, 'edit', NULL)`, wsID, ws2ID)
	execSQL(t, `INSERT INTO project_members (project_id, workspace_id, user_id, role) VALUES
		('api-proj-1', $1, 'member', 'member'),
		('api-proj-2', $2, 'member', 'member'),
		('api-proj-1', $1, 'viewer', 'member')`, wsID, ws2ID)
	execSQL(t, `INSERT INTO tasks (id, identifier, seq, created_by_user_id, workspace_id, assignee_user_id, instruction) VALUES
		('api-task-member', 'API-1', 1, 'owner', $1, 'member', 'member task'),
		('api-task-member-b', 'API-2', 1, 'outsider', $2, 'member', 'other ws task'),
		('api-task-viewer', 'API-3', 2, 'owner', $1, 'viewer', 'viewer task')`, wsID, ws2ID)

	// Guards before any removal.
	requireCode(t, func() error {
		_, err := admin.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
			WorkspaceId: wsID,
			UserId:      "admin",
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := owner.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
			WorkspaceId: wsID,
			UserId:      "owner",
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := member.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
			WorkspaceId: wsID,
			UserId:      "viewer",
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
			WorkspaceId: wsID,
			UserId:      "member",
		}))
		return err
	}(), connect.CodeNotFound)

	removeResp, err := owner.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
		WorkspaceId: wsID,
		UserId:      "member",
	}))
	if err != nil || !removeResp.Msg.GetRemoved() || removeResp.Msg.GetTeamMembershipsRemoved() != 1 {
		t.Fatalf("RemoveWorkspaceMember = %+v err=%v", removeResp, err)
	}
	if role, deletedAt, config := queryMembership(t, wsID, "member"); role != "member" || !deletedAt.Valid || config != "{}" {
		t.Fatalf("removed membership = role:%q deleted:%v config:%q", role, deletedAt, config)
	}
	if got := countRows(t, "devices", "device_id IN ('api-dev-member-private', 'api-dev-member-shared')"); got != 0 {
		t.Fatalf("departed private/shared devices remaining = %d", got)
	}
	if got := countRows(t, "devices", "device_id IN ('api-dev-member-public', 'api-dev-member-personal', 'api-dev-member-b-private')"); got != 3 {
		t.Fatalf("preserved devices = %d, want 3", got)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = $1 AND user_id = 'member'", wsID); got != 0 {
		t.Fatalf("departed member grants in ws1 = %d", got)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = $1 AND user_id = 'member'", ws2ID); got != 1 {
		t.Fatalf("departed member grants in ws2 = %d, want 1", got)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = $1 AND user_id IS NULL", wsID); got != 1 {
		t.Fatalf("workspace-wide grant remaining = %d, want 1", got)
	}
	if got := countRows(t, "project_members", "project_id = 'api-proj-1' AND user_id = 'member'"); got != 0 {
		t.Fatalf("departed project membership in ws1 = %d", got)
	}
	if got := countRows(t, "project_members", "project_id = 'api-proj-2' AND user_id = 'member'"); got != 1 {
		t.Fatalf("departed project membership in ws2 = %d, want 1", got)
	}
	if got := countRows(t, "tasks", "id = 'api-task-member' AND assignee_user_id IS NULL"); got != 1 {
		t.Fatalf("departed task assignment not cleared: %d", got)
	}
	if got := countRows(t, "tasks", "id = 'api-task-member-b' AND assignee_user_id = 'member'"); got != 1 {
		t.Fatalf("other workspace task assignment changed: %d", got)
	}
	if got := countRows(t, "workspace_team_members", "team_id = 'api-team-1' AND user_id = 'member'"); got != 0 {
		t.Fatalf("departed team memberships in ws1 = %d", got)
	}
	if got := countRows(t, "workspace_team_members", "team_id = 'api-team-2' AND user_id = 'member'"); got != 1 {
		t.Fatalf("departed team memberships in ws2 = %d, want 1", got)
	}
	if again, err := owner.client.RemoveWorkspaceMember(ctx, connect.NewRequest(&workspacev1.RemoveWorkspaceMemberRequest{
		WorkspaceId: wsID,
		UserId:      "member",
	})); err != nil || again.Msg.GetRemoved() {
		t.Fatalf("second RemoveWorkspaceMember = %+v err=%v", again, err)
	}

	// Leave uses the same cleanup and guards.
	requireCode(t, func() error {
		_, err := owner.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{
			WorkspaceId: wsID,
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	requireCode(t, func() error {
		_, err := outsider.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{
			WorkspaceId: wsID,
		}))
		return err
	}(), connect.CodePermissionDenied)
	requireCode(t, func() error {
		_, err := outsiderWS2.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{
			WorkspaceId: wsID,
		}))
		return err
	}(), connect.CodeNotFound)

	leaveResp, err := viewer.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{
		WorkspaceId: wsID,
	}))
	if err != nil || !leaveResp.Msg.GetLeft() || leaveResp.Msg.GetTeamMembershipsRemoved() != 1 {
		t.Fatalf("LeaveWorkspace = %+v err=%v", leaveResp, err)
	}
	if role, deletedAt, config := queryMembership(t, wsID, "viewer"); role != "viewer" || !deletedAt.Valid || config != "{}" {
		t.Fatalf("left viewer membership = role:%q deleted:%v config:%q", role, deletedAt, config)
	}
	if got := countRows(t, "devices", "device_id = 'api-dev-viewer-private'"); got != 0 {
		t.Fatalf("left viewer device remaining = %d", got)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = $1 AND user_id = 'viewer'", wsID); got != 0 {
		t.Fatalf("left viewer grants remaining = %d", got)
	}
	if got := countRows(t, "project_members", "workspace_id = $1 AND user_id = 'viewer'", wsID); got != 0 {
		t.Fatalf("left viewer project memberships remaining = %d", got)
	}
	if got := countRows(t, "tasks", "id = 'api-task-viewer' AND assignee_user_id IS NULL"); got != 1 {
		t.Fatalf("left viewer task assignment not cleared: %d", got)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = 'api-team-1' AND user_id = 'viewer'"); got != 0 {
		t.Fatalf("left viewer team memberships remaining = %d", got)
	}
	if again, err := viewer.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{
		WorkspaceId: wsID,
	})); err != nil || again.Msg.GetLeft() {
		t.Fatalf("second LeaveWorkspace = %+v err=%v", again, err)
	}

	// After transferring ownership, the former owner may leave; the new
	// primary owner is protected.
	if _, err := owner.client.TransferWorkspaceOwnership(ctx, connect.NewRequest(&workspacev1.TransferWorkspaceOwnershipRequest{
		WorkspaceId:           wsID,
		NewPrimaryOwnerUserId: "admin",
	})); err != nil {
		t.Fatalf("transfer ownership: %v", err)
	}
	if resp, err := owner.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{
		WorkspaceId: wsID,
	})); err != nil || !resp.Msg.GetLeft() {
		t.Fatalf("former owner leave = %+v err=%v", resp, err)
	}
	requireCode(t, func() error {
		_, err := admin.client.LeaveWorkspace(ctx, connect.NewRequest(&workspacev1.LeaveWorkspaceRequest{
			WorkspaceId: wsID,
		}))
		return err
	}(), connect.CodeFailedPrecondition)
}

func TestWorkspaceHandlerPGDeleteWorkspacePendingAgentTransferGuard(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "owner")
	insertUser(t, "other")
	ctx := workspaceTestContext(t)
	owner := startWorkspaceServer(t, testDB, testActor(t, "owner", ""))
	createResp, err := owner.client.CreateWorkspace(ctx, connect.NewRequest(&workspacev1.CreateWorkspaceRequest{
		Name: "Blocked WS",
		Slug: "blocked-ws",
	}))
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	wsID := createResp.Msg.GetWorkspace().GetId()
	execSQL(t, `INSERT INTO agent_history_jobs (
		id, status, type, agent_ids, session_ids, source_user_id,
		source_workspace_id, target_user_id, target_workspace_id, total_topics
	) VALUES ('api-job-transfer', 'pending', 'transfer', '[]'::jsonb, '[]'::jsonb,
		'owner', $1, 'other', NULL, 1)`, wsID)
	requireCode(t, func() error {
		_, err := owner.client.DeleteWorkspace(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{
			Id: wsID,
		}))
		return err
	}(), connect.CodeFailedPrecondition)
	if got := countRows(t, "workspaces", "id = $1", wsID); got != 1 {
		t.Fatalf("workspace rows after blocked delete = %d, want 1", got)
	}
	execSQL(t, `UPDATE agent_history_jobs SET status = 'completed' WHERE id = 'api-job-transfer'`)
	deleteResp, err := owner.client.DeleteWorkspace(ctx, connect.NewRequest(&workspacev1.DeleteWorkspaceRequest{
		Id: wsID,
	}))
	if err != nil || !deleteResp.Msg.GetDeleted() {
		t.Fatalf("DeleteWorkspace after transfer completed = %+v err=%v", deleteResp, err)
	}
	if got := countRows(t, "workspaces", "id = $1", wsID); got != 0 {
		t.Fatalf("workspace rows after delete = %d, want 0", got)
	}
}
