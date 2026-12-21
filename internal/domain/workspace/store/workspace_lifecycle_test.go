package store_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func mustExecStore(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := testDB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec store fixture: %v\nquery: %s", err, query)
	}
}

func TestWorkspaceInvitationStoreAcceptJoinsWorkspaceAndGuards(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID    = "accept-owner"
		inviteeID  = "accept-invitee"
		wrongID    = "accept-wrong"
		noEmailID  = "accept-no-email"
		linkUserID = "accept-link-user"
		lateID     = "accept-late"
		rollbackID = "accept-rollback-user"
		ghostID    = "accept-ghost"
	)
	mustInsertUser(t, ownerID)
	mustInsertUserWithEmail(t, inviteeID, "Invitee@Example.com")
	mustInsertUserWithEmail(t, wrongID, "wrong@example.com")
	mustInsertUser(t, noEmailID)
	mustInsertUserWithEmail(t, linkUserID, "link@example.com")
	mustInsertUserWithEmail(t, lateID, "late@example.com")
	mustInsertUser(t, rollbackID)

	t0 := time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)
	now := t0
	clock := func() time.Time { return now }
	seedWorkspace(t, "ws-accept-a", ownerID, "Accept A", "accept-a", t0)

	ownerInvs := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ownerID, Clock: clock,
	})
	email := "invitee@example.com"
	single, err := ownerInvs.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-accept-a", Email: &email, Role: "admin", Token: "token-single",
	})
	if err != nil {
		t.Fatalf("create email invitation: %v", err)
	}

	wrongInvs := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: wrongID, Clock: clock,
	})
	if _, err := wrongInvs.AcceptInvitation(context.Background(), single.Token); !errors.Is(err, store.ErrInvitationEmailMismatch) {
		t.Fatalf("wrong user accept error = %v, want ErrInvitationEmailMismatch", err)
	}
	noEmailInvs := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: noEmailID, Clock: clock,
	})
	if _, err := noEmailInvs.AcceptInvitation(context.Background(), single.Token); !errors.Is(err, store.ErrInvitationEmailMismatch) {
		t.Fatalf("null-email user accept error = %v, want ErrInvitationEmailMismatch", err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id IN ($2, $3)", "ws-accept-a", wrongID, noEmailID); got != 0 {
		t.Fatalf("rejected accept leaked %d membership rows", got)
	}
	if current, err := ownerInvs.FindByToken(context.Background(), single.Token); err != nil ||
		current == nil || current.Status != store.InvitationStatusPending {
		t.Fatalf("invitation after rejected accepts = %+v err=%v", current, err)
	}

	now = t0.Add(time.Hour)
	inviteeInvs := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: inviteeID, Clock: clock,
	})
	accepted, err := inviteeInvs.AcceptInvitation(context.Background(), single.Token)
	if err != nil || accepted == nil || accepted.Status != store.InvitationStatusAccepted {
		t.Fatalf("accept single-use invitation = %+v err=%v", accepted, err)
	}
	role, deletedAt, config := queryMembership(t, "ws-accept-a", inviteeID)
	if role != "admin" || deletedAt.Valid || config != "{}" {
		t.Fatalf("accepted membership = role:%q deleted:%v config:%q", role, deletedAt, config)
	}
	var joinedAt, updatedAt time.Time
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT joined_at, updated_at FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2`,
		"ws-accept-a", inviteeID,
	).Scan(&joinedAt, &updatedAt); err != nil {
		t.Fatalf("read accepted membership timestamps: %v", err)
	}
	if !joinedAt.Equal(now) || !updatedAt.Equal(now) {
		t.Fatalf("accepted membership timestamps = %v/%v, want %v", joinedAt, updatedAt, now)
	}
	if _, err := inviteeInvs.AcceptInvitation(context.Background(), single.Token); !errors.Is(err, store.ErrInvitationNotPending) {
		t.Fatalf("repeated single-use accept error = %v, want ErrInvitationNotPending", err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = $2", "ws-accept-a", inviteeID); got != 1 {
		t.Fatalf("membership rows after repeat accept = %d, want 1", got)
	}

	// Reusable link: an active member is reused without changing their role,
	// a new user is inserted, and repeating the link accept is idempotent.
	link, err := ownerInvs.CreateLinkInvitation(context.Background(), store.CreateLinkInvitationInput{
		WorkspaceID: "ws-accept-a", Role: "viewer", Token: "token-link",
	})
	if err != nil {
		t.Fatalf("create link invitation: %v", err)
	}
	linkAccepted, err := inviteeInvs.AcceptInvitation(context.Background(), link.Token)
	if err != nil || linkAccepted == nil || linkAccepted.Status != store.InvitationStatusPending || !linkAccepted.Reusable {
		t.Fatalf("existing member accepts link = %+v err=%v", linkAccepted, err)
	}
	if role, _, _ := queryMembership(t, "ws-accept-a", inviteeID); role != "admin" {
		t.Fatalf("existing member role changed by link accept: %q", role)
	}
	linkUserInvs := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: linkUserID, Clock: clock,
	})
	if first, err := linkUserInvs.AcceptInvitation(context.Background(), link.Token); err != nil ||
		first == nil || first.Status != store.InvitationStatusPending {
		t.Fatalf("link user first accept = %+v err=%v", first, err)
	}
	if second, err := linkUserInvs.AcceptInvitation(context.Background(), link.Token); err != nil ||
		second == nil || second.Status != store.InvitationStatusPending {
		t.Fatalf("link user second accept = %+v err=%v", second, err)
	}
	if role, deletedAt, _ := queryMembership(t, "ws-accept-a", linkUserID); role != "viewer" || deletedAt.Valid {
		t.Fatalf("link user membership = role:%q deleted:%v", role, deletedAt)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = $2", "ws-accept-a", linkUserID); got != 1 {
		t.Fatalf("link user membership rows = %d, want 1", got)
	}

	// Expired invitations are rejected without creating membership or changing status.
	now = t0.Add(2 * time.Hour)
	expiresAt := now
	lateEmail := "late@example.com"
	expiredInvite, err := ownerInvs.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-accept-a", Email: &lateEmail, Token: "token-expired", ExpiresAt: &expiresAt,
	})
	if err != nil {
		t.Fatalf("create expired invitation: %v", err)
	}
	lateInvs := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: lateID, Clock: clock,
	})
	if _, err := lateInvs.AcceptInvitation(context.Background(), expiredInvite.Token); !errors.Is(err, store.ErrInvitationExpired) {
		t.Fatalf("expired accept error = %v, want ErrInvitationExpired", err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = $2", "ws-accept-a", lateID); got != 0 {
		t.Fatalf("expired accept leaked membership rows: %d", got)
	}
	if current, err := ownerInvs.FindByToken(context.Background(), expiredInvite.Token); err != nil ||
		current == nil || current.Status != store.InvitationStatusPending {
		t.Fatalf("expired invitation status mutated: %+v err=%v", current, err)
	}

	// Revoked invitations stay rejected.
	revokedInvite, err := ownerInvs.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-accept-a", Email: &lateEmail, Token: "token-revoked",
	})
	if err != nil {
		t.Fatalf("create revoked invitation: %v", err)
	}
	if _, err := ownerInvs.RevokeInvitation(context.Background(), "ws-accept-a", revokedInvite.ID); err != nil {
		t.Fatalf("revoke invitation: %v", err)
	}
	if _, err := lateInvs.AcceptInvitation(context.Background(), revokedInvite.Token); !errors.Is(err, store.ErrInvitationNotPending) {
		t.Fatalf("revoked accept error = %v, want ErrInvitationNotPending", err)
	}

	// A missing user cannot join (FK failure rolls back the accept transaction).
	openInvite, err := ownerInvs.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-accept-a", Token: "token-open",
	})
	if err != nil {
		t.Fatalf("create open invitation: %v", err)
	}
	ghostInvs := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: ghostID, Clock: clock,
	})
	if _, err := ghostInvs.AcceptInvitation(context.Background(), openInvite.Token); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("ghost accept error = %v, want ErrReferenceViolation", err)
	}
	if current, err := ownerInvs.FindByToken(context.Background(), openInvite.Token); err != nil ||
		current == nil || current.Status != store.InvitationStatusPending {
		t.Fatalf("failed accept changed invitation status: %+v err=%v", current, err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = $2", "ws-accept-a", ghostID); got != 0 {
		t.Fatalf("ghost membership rows = %d, want 0", got)
	}

	// A failure after membership insertion (here a failing status update)
	// rolls the membership write back with the invitation transition.
	mustExecStore(t, `DROP TRIGGER IF EXISTS lobe_test_fail_invitation_update_trg ON workspace_invitations`)
	mustExecStore(t, `DROP FUNCTION IF EXISTS lobe_test_fail_invitation_update()`)
	mustExecStore(t, `CREATE FUNCTION lobe_test_fail_invitation_update() RETURNS trigger AS $$
		BEGIN
			IF OLD.token = 'token-rollback' THEN
				RAISE EXCEPTION 'forced invitation update failure';
			END IF;
			RETURN NEW;
		END;
	$$ LANGUAGE plpgsql`)
	mustExecStore(t, `CREATE TRIGGER lobe_test_fail_invitation_update_trg
		BEFORE UPDATE ON workspace_invitations
		FOR EACH ROW EXECUTE FUNCTION lobe_test_fail_invitation_update()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(),
			`DROP TRIGGER IF EXISTS lobe_test_fail_invitation_update_trg ON workspace_invitations`)
		_, _ = testDB.ExecContext(context.Background(), `DROP FUNCTION IF EXISTS lobe_test_fail_invitation_update()`)
	})

	rollbackInvite, err := ownerInvs.CreateInvitation(context.Background(), store.CreateInvitationInput{
		WorkspaceID: "ws-accept-a", Token: "token-rollback",
	})
	if err != nil {
		t.Fatalf("create rollback invitation: %v", err)
	}
	rollbackInvs := store.NewWorkspaceInvitationStore(testDB, store.WorkspaceInvitationStoreOptions{
		UserID: rollbackID, Clock: clock,
	})
	if _, err := rollbackInvs.AcceptInvitation(context.Background(), rollbackInvite.Token); err == nil {
		t.Fatal("accept with failing status update unexpectedly succeeded")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("failing status update error = %v, want ErrDatabase", err)
	}
	if current, err := ownerInvs.FindByToken(context.Background(), rollbackInvite.Token); err != nil ||
		current == nil || current.Status != store.InvitationStatusPending {
		t.Fatalf("rolled-back accepted invitation status = %+v err=%v", current, err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = $2", "ws-accept-a", rollbackID); got != 0 {
		t.Fatalf("rolled-back membership rows = %d, want 0", got)
	}
}

func TestWorkspaceMemberStoreLeaveRemoveCrossDomainCleanupAndGuards(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID    = "life-owner"
		adminID    = "life-admin"
		targetID   = "life-target"
		viewerID   = "life-viewer"
		otherID    = "life-other"
		roleID     = "life-role-target"
		rollbackID = "life-rollback"
		outsiderID = "life-outsider"
	)
	for _, id := range []string{ownerID, adminID, targetID, viewerID, otherID, roleID, rollbackID, outsiderID} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	now := t0
	clock := func() time.Time { return now }
	seedWorkspace(t, "ws-life-a", ownerID, "Life A", "life-a", t0)
	seedWorkspace(t, "ws-life-b", outsiderID, "Life B", "life-b", t0)
	for _, member := range []struct {
		userID string
		role   string
	}{
		{adminID, "admin"},
		{targetID, "member"},
		{viewerID, "viewer"},
		{otherID, "member"},
		{roleID, "member"},
		{rollbackID, "member"},
	} {
		seedMember(t, "ws-life-a", member.userID, member.role, t0)
	}
	seedMember(t, "ws-life-b", targetID, "member", t0)

	mustExecStore(t, `INSERT INTO projects (id, name, user_id, workspace_id) VALUES
		('life-proj-a', 'Project A', $1, 'ws-life-a'),
		('life-proj-b', 'Project B', $2, 'ws-life-b')`, ownerID, outsiderID)
	mustExecStore(t, `INSERT INTO workspace_teams (id, workspace_id, name, identifier, created_by) VALUES
		('life-team-a', 'ws-life-a', 'Team A', 'TA', $1),
		('life-team-b', 'ws-life-b', 'Team B', 'TB', $2)`, ownerID, outsiderID)
	mustExecStore(t, `INSERT INTO workspace_team_members (team_id, workspace_id, user_id, role) VALUES
		('life-team-a', 'ws-life-a', $1, 'member'),
		('life-team-a', 'ws-life-a', $2, 'member'),
		('life-team-a', 'ws-life-a', $3, 'member'),
		('life-team-a', 'ws-life-a', $4, 'member'),
		('life-team-b', 'ws-life-b', $1, 'member')`,
		targetID, viewerID, rollbackID, roleID)
	mustExecStore(t, `INSERT INTO devices (device_id, identity_source, user_id, workspace_id, visibility, shared_from_device_id) VALUES
		('life-dev-target-private', 'machine-id', $1, 'ws-life-a', 'private', NULL),
		('life-dev-target-shared', 'machine-id', $1, 'ws-life-a', 'public', 'life-dev-personal'),
		('life-dev-target-public', 'machine-id', $1, 'ws-life-a', 'public', NULL),
		('life-dev-target-personal', 'machine-id', $1, NULL, 'private', NULL),
		('life-dev-target-b-private', 'machine-id', $1, 'ws-life-b', 'private', NULL),
		('life-dev-other-private', 'machine-id', $2, 'ws-life-a', 'private', NULL),
		('life-dev-viewer-private', 'machine-id', $3, 'ws-life-a', 'private', NULL),
		('life-dev-rollback-private', 'machine-id', $4, 'ws-life-a', 'private', NULL)`,
		targetID, otherID, viewerID, rollbackID)
	mustExecStore(t, `INSERT INTO resource_permissions (resource_type, resource_id, workspace_id, access_level, user_id) VALUES
		('agent', 'life-agent-1', 'ws-life-a', 'edit', $1),
		('agent', 'life-agent-1', 'ws-life-b', 'edit', $1),
		('agent', 'life-agent-1', 'ws-life-a', 'edit', $2),
		('agent', 'life-agent-1', 'ws-life-a', 'edit', NULL),
		('agent', 'life-agent-1', 'ws-life-a', 'edit', $3),
		('agent', 'life-agent-1', 'ws-life-a', 'edit', $4)`,
		targetID, otherID, viewerID, rollbackID)
	mustExecStore(t, `INSERT INTO project_members (project_id, workspace_id, user_id, role) VALUES
		('life-proj-a', 'ws-life-a', $1, 'member'),
		('life-proj-b', 'ws-life-b', $1, 'member'),
		('life-proj-a', 'ws-life-a', $2, 'member'),
		('life-proj-a', 'ws-life-a', $3, 'member'),
		('life-proj-a', 'ws-life-a', $4, 'member')`,
		targetID, otherID, viewerID, rollbackID)
	mustExecStore(t, `INSERT INTO tasks (id, identifier, seq, created_by_user_id, workspace_id, assignee_user_id, instruction) VALUES
		('life-task-target', 'LIFE-1', 1, $1, 'ws-life-a', $2, 'target task'),
		('life-task-other', 'LIFE-2', 2, $1, 'ws-life-a', $3, 'other task'),
		('life-task-target-b', 'LIFE-3', 1, $4, 'ws-life-b', $2, 'other workspace task'),
		('life-task-viewer', 'LIFE-4', 3, $1, 'ws-life-a', $5, 'viewer task'),
		('life-task-role', 'LIFE-5', 4, $1, 'ws-life-a', $6, 'role task'),
		('life-task-rollback', 'LIFE-6', 5, $1, 'ws-life-a', $7, 'rollback task')`,
		ownerID, targetID, otherID, outsiderID, viewerID, roleID, rollbackID)

	ownerStore := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{UserID: ownerID, Clock: clock})
	adminStore := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{UserID: adminID, Clock: clock})
	viewerStore := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{UserID: viewerID, Clock: clock})
	outsiderStore := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{UserID: outsiderID, Clock: clock})

	title, responsibilities, nickname, badge := "Engineer", "Platform", "Target", "#123456"
	if _, err := adminStore.UpdateMemberProfile(context.Background(), "ws-life-a", targetID, store.MemberProfileUpdate{
		Title:            store.SetOptional(&title),
		Responsibilities: store.SetOptional(&responsibilities),
		Nickname:         store.SetOptional(&nickname),
		BadgeColor:       store.SetOptional(&badge),
	}); err != nil {
		t.Fatalf("seed target profile: %v", err)
	}

	// Guards: manager cannot remove self, primary owner cannot be removed,
	// non-managers cannot remove, and owner cannot leave.
	if _, err := adminStore.RemoveMember(context.Background(), "ws-life-a", adminID); !errors.Is(err, store.ErrCannotRemoveSelf) {
		t.Fatalf("self remove error = %v, want ErrCannotRemoveSelf", err)
	}
	if _, err := adminStore.RemoveMember(context.Background(), "ws-life-a", ownerID); !errors.Is(err, store.ErrOwnerCannotBeRemoved) {
		t.Fatalf("owner remove error = %v, want ErrOwnerCannotBeRemoved", err)
	}
	if _, err := viewerStore.RemoveMember(context.Background(), "ws-life-a", otherID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer remove error = %v, want ErrPermissionDenied", err)
	}
	if _, err := ownerStore.LeaveWorkspace(context.Background(), "ws-life-a"); !errors.Is(err, store.ErrOwnerCannotLeave) {
		t.Fatalf("owner leave error = %v, want ErrOwnerCannotLeave", err)
	}
	if _, err := outsiderStore.LeaveWorkspace(context.Background(), "ws-life-a"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider leave error = %v, want ErrPermissionDenied", err)
	}
	pinnedOutsider := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: outsiderID, WorkspaceID: stringPointer("ws-life-b"), Clock: clock,
	})
	if _, err := pinnedOutsider.LeaveWorkspace(context.Background(), "ws-life-a"); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped leave error = %v, want ErrScopeMismatch", err)
	}
	if _, err := adminStore.UpdateMemberRole(context.Background(), "ws-life-b", targetID, "viewer"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("cross-workspace remove/role check error = %v", err)
	}

	// A manager cannot remove a member of another workspace they administer
	// unless they hold a role there; cross-workspace cleanup stays untouched.
	if _, err := outsiderStore.RemoveMember(context.Background(), "ws-life-a", targetID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("cross-workspace remove error = %v, want ErrPermissionDenied", err)
	}

	// Role downgrade to viewer clears assigned tasks in the same transaction.
	if affected, err := adminStore.UpdateMemberRole(context.Background(), "ws-life-a", roleID, "viewer"); err != nil || affected != 1 {
		t.Fatalf("downgrade role-target = %d err=%v", affected, err)
	}
	var roleTaskAssignee sql.NullString
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT assignee_user_id FROM tasks WHERE id = 'life-task-role'`).Scan(&roleTaskAssignee); err != nil || roleTaskAssignee.Valid {
		t.Fatalf("task assignment after viewer downgrade = %v err=%v, want NULL", roleTaskAssignee, err)
	}

	// Remove target: all workspace-owned cross-domain rows are cleaned and
	// other workspaces / other members / workspace-wide rows are untouched.
	now = now.Add(time.Hour)
	removed, err := adminStore.RemoveMember(context.Background(), "ws-life-a", targetID)
	if err != nil {
		t.Fatalf("remove target: %v", err)
	}
	if !removed.Removed || removed.TeamMembershipsRemoved != 1 ||
		!reflect.DeepEqual(removed.RemovedDeviceIDs, []string{"life-dev-target-private", "life-dev-target-shared"}) ||
		removed.ResourcePermissionsRemoved != 1 || removed.ProjectMembersRemoved != 1 ||
		removed.TaskAssignmentsCleared != 1 {
		t.Fatalf("remove result = %+v", removed)
	}
	role, deletedAt, config := queryMembership(t, "ws-life-a", targetID)
	if role != "member" || !deletedAt.Valid || config != "{}" {
		t.Fatalf("removed target membership = role:%q deleted:%v config:%q", role, deletedAt, config)
	}
	var titleNull, responsibilitiesNull bool
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT title IS NULL, responsibilities IS NULL FROM workspace_members
		WHERE workspace_id = 'ws-life-a' AND user_id = $1`, targetID,
	).Scan(&titleNull, &responsibilitiesNull); err != nil || !titleNull || !responsibilitiesNull {
		t.Fatalf("removed profile not cleared: titleNull=%v respNull=%v err=%v",
			titleNull, responsibilitiesNull, err)
	}
	if roleB, deletedB, _ := queryMembership(t, "ws-life-b", targetID); roleB != "member" || deletedB.Valid {
		t.Fatalf("other workspace membership changed: role=%q deleted=%v", roleB, deletedB)
	}

	deviceRows, err := testDB.QueryContext(context.Background(), `SELECT device_id FROM devices ORDER BY device_id`)
	if err != nil {
		t.Fatalf("list remaining devices: %v", err)
	}
	var remainingDevices []string
	for deviceRows.Next() {
		var id string
		if scanErr := deviceRows.Scan(&id); scanErr != nil {
			t.Fatalf("scan remaining device: %v", scanErr)
		}
		remainingDevices = append(remainingDevices, id)
	}
	_ = deviceRows.Close()
	wantDevices := []string{
		"life-dev-other-private", "life-dev-rollback-private", "life-dev-target-b-private",
		"life-dev-target-personal", "life-dev-target-public", "life-dev-viewer-private",
	}
	if !reflect.DeepEqual(remainingDevices, wantDevices) {
		t.Fatalf("remaining devices = %v, want %v", remainingDevices, wantDevices)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = $1 AND user_id = $2", "ws-life-a", targetID); got != 0 {
		t.Fatalf("target resource permissions remaining = %d", got)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = 'ws-life-a' AND user_id IS NULL"); got != 1 {
		t.Fatalf("workspace-wide permissions remaining = %d, want 1", got)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = 'ws-life-b' AND user_id = $1", targetID); got != 1 {
		t.Fatalf("other workspace permissions remaining = %d, want 1", got)
	}
	if got := countRows(t, "project_members", "workspace_id = 'ws-life-a' AND user_id = $1", targetID); got != 0 {
		t.Fatalf("target project membership remaining = %d", got)
	}
	if got := countRows(t, "project_members", "project_id = 'life-proj-b' AND user_id = $1", targetID); got != 1 {
		t.Fatalf("other workspace project membership remaining = %d, want 1", got)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = 'ws-life-a' AND user_id = $1", targetID); got != 0 {
		t.Fatalf("target team membership remaining = %d", got)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = 'ws-life-b' AND user_id = $1", targetID); got != 1 {
		t.Fatalf("other workspace team membership remaining = %d, want 1", got)
	}
	var taskTarget, taskTargetB, taskOther sql.NullString
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT assignee_user_id FROM tasks WHERE id = 'life-task-target'`).Scan(&taskTarget); err != nil || taskTarget.Valid {
		t.Fatalf("target task assignment = %v err=%v, want NULL", taskTarget, err)
	}
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT assignee_user_id FROM tasks WHERE id = 'life-task-target-b'`).Scan(&taskTargetB); err != nil || !taskTargetB.Valid || taskTargetB.String != targetID {
		t.Fatalf("other workspace task assignment = %v err=%v, want target", taskTargetB, err)
	}
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT assignee_user_id FROM tasks WHERE id = 'life-task-other'`).Scan(&taskOther); err != nil || !taskOther.Valid || taskOther.String != otherID {
		t.Fatalf("other member task assignment = %v err=%v, want other", taskOther, err)
	}
	if again, err := adminStore.RemoveMember(context.Background(), "ws-life-a", targetID); err != nil || again.Removed {
		t.Fatalf("second remove = %+v err=%v", again, err)
	}

	// Leave viewer: same cleanup, self-service, idempotent after leaving.
	now = now.Add(time.Minute)
	left, err := viewerStore.LeaveWorkspace(context.Background(), "ws-life-a")
	if err != nil {
		t.Fatalf("viewer leave: %v", err)
	}
	if !left.Removed || left.TeamMembershipsRemoved != 1 ||
		!reflect.DeepEqual(left.RemovedDeviceIDs, []string{"life-dev-viewer-private"}) ||
		left.ResourcePermissionsRemoved != 1 || left.ProjectMembersRemoved != 1 ||
		left.TaskAssignmentsCleared != 1 {
		t.Fatalf("leave result = %+v", left)
	}
	if role, deletedAt, config := queryMembership(t, "ws-life-a", viewerID); role != "viewer" || !deletedAt.Valid || config != "{}" {
		t.Fatalf("left viewer membership = role:%q deleted:%v config:%q", role, deletedAt, config)
	}
	if got := countRows(t, "devices", "device_id = 'life-dev-viewer-private'"); got != 0 {
		t.Fatalf("viewer device rows remaining = %d", got)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = 'ws-life-a' AND user_id = $1", viewerID); got != 0 {
		t.Fatalf("viewer permission rows remaining = %d", got)
	}
	if got := countRows(t, "project_members", "workspace_id = 'ws-life-a' AND user_id = $1", viewerID); got != 0 {
		t.Fatalf("viewer project rows remaining = %d", got)
	}
	if again, err := viewerStore.LeaveWorkspace(context.Background(), "ws-life-a"); err != nil || again.Removed {
		t.Fatalf("second leave = %+v err=%v", again, err)
	}

	// Transaction rollback: a failure in the last cleanup step restores the
	// membership and every earlier cross-domain deletion.
	mustExecStore(t, `DROP TRIGGER IF EXISTS lobe_test_fail_task_update_trg ON tasks`)
	mustExecStore(t, `DROP FUNCTION IF EXISTS lobe_test_fail_task_update()`)
	mustExecStore(t, `CREATE FUNCTION lobe_test_fail_task_update() RETURNS trigger AS $$
		BEGIN
			IF NEW.id = 'life-task-rollback' THEN
				RAISE EXCEPTION 'forced task cleanup failure';
			END IF;
			RETURN NEW;
		END;
	$$ LANGUAGE plpgsql`)
	mustExecStore(t, `CREATE TRIGGER lobe_test_fail_task_update_trg
		BEFORE UPDATE ON tasks
		FOR EACH ROW EXECUTE FUNCTION lobe_test_fail_task_update()`)
	t.Cleanup(func() {
		_, _ = testDB.ExecContext(context.Background(), `DROP TRIGGER IF EXISTS lobe_test_fail_task_update_trg ON tasks`)
		_, _ = testDB.ExecContext(context.Background(), `DROP FUNCTION IF EXISTS lobe_test_fail_task_update()`)
	})

	if _, err := adminStore.RemoveMember(context.Background(), "ws-life-a", rollbackID); err == nil {
		t.Fatal("remove with failing cleanup unexpectedly succeeded")
	} else if !errors.Is(err, store.ErrDatabase) {
		t.Fatalf("failing cleanup error = %v, want ErrDatabase", err)
	}
	if role, deletedAt, _ := queryMembership(t, "ws-life-a", rollbackID); role != "member" || deletedAt.Valid {
		t.Fatalf("rolled-back membership = role:%q deleted:%v, want active", role, deletedAt)
	}
	if got := countRows(t, "devices", "device_id = 'life-dev-rollback-private'"); got != 1 {
		t.Fatalf("rolled-back device rows = %d, want 1", got)
	}
	if got := countRows(t, "resource_permissions", "workspace_id = 'ws-life-a' AND user_id = $1", rollbackID); got != 1 {
		t.Fatalf("rolled-back permission rows = %d, want 1", got)
	}
	if got := countRows(t, "project_members", "workspace_id = 'ws-life-a' AND user_id = $1", rollbackID); got != 1 {
		t.Fatalf("rolled-back project rows = %d, want 1", got)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = 'ws-life-a' AND user_id = $1", rollbackID); got != 1 {
		t.Fatalf("rolled-back team rows = %d, want 1", got)
	}
	var rollbackTask sql.NullString
	if err := testDB.QueryRowContext(context.Background(),
		`SELECT assignee_user_id FROM tasks WHERE id = 'life-task-rollback'`).Scan(&rollbackTask); err != nil ||
		!rollbackTask.Valid || rollbackTask.String != rollbackID {
		t.Fatalf("rolled-back task assignment = %v err=%v, want rollback user", rollbackTask, err)
	}

	// After ownership transfer the former owner may leave, while the new
	// primary owner is protected by the last-owner guard.
	if _, err := ownerStore.TransferPrimaryOwnership(context.Background(), "ws-life-a", adminID); err != nil {
		t.Fatalf("transfer ownership: %v", err)
	}
	if formerOwnerLeave, err := ownerStore.LeaveWorkspace(context.Background(), "ws-life-a"); err != nil || !formerOwnerLeave.Removed {
		t.Fatalf("former owner leave = %+v err=%v", formerOwnerLeave, err)
	}
	if _, err := adminStore.LeaveWorkspace(context.Background(), "ws-life-a"); !errors.Is(err, store.ErrOwnerCannotLeave) {
		t.Fatalf("new primary owner leave error = %v, want ErrOwnerCannotLeave", err)
	}
}

func TestWorkspaceStoreDeletePendingAgentTransferGuard(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID = "del-owner"
		otherID = "del-other"
	)
	mustInsertUser(t, ownerID)
	mustInsertUser(t, otherID)
	t0 := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-del", ownerID, "Delete Guard", "delete-guard", t0)
	seedWorkspace(t, "ws-del-other", otherID, "Delete Other", "delete-other", t0)

	ownerStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{UserID: ownerID})
	otherStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{UserID: otherID})

	mustExecStore(t, `INSERT INTO agent_history_jobs (
		id, status, type, agent_ids, session_ids, source_user_id,
		source_workspace_id, target_user_id, target_workspace_id, total_topics
	) VALUES ('job-transfer', 'pending', 'transfer', '[]'::jsonb, '[]'::jsonb, $1, 'ws-del', $2, NULL, 1)`,
		ownerID, otherID)
	if affected, err := ownerStore.Delete(context.Background(), "ws-del"); !errors.Is(err, store.ErrPendingAgentTransfer) || affected != 0 {
		t.Fatalf("delete with pending source transfer = %d err=%v, want ErrPendingAgentTransfer", affected, err)
	}
	if got := countRows(t, "workspaces", "id = 'ws-del'"); got != 1 {
		t.Fatalf("workspace deleted despite pending source transfer: rows=%d", got)
	}
	if affected, err := otherStore.Delete(context.Background(), "ws-del"); err != nil || affected != 0 {
		t.Fatalf("non-owner delete = %d err=%v, want 0 nil", affected, err)
	}
	mustExecStore(t, `UPDATE agent_history_jobs
		SET source_workspace_id = NULL, target_workspace_id = 'ws-del'
		WHERE id = 'job-transfer'`)
	if affected, err := ownerStore.Delete(context.Background(), "ws-del"); !errors.Is(err, store.ErrPendingAgentTransfer) || affected != 0 {
		t.Fatalf("delete with pending target transfer = %d err=%v, want ErrPendingAgentTransfer", affected, err)
	}
	mustExecStore(t, `UPDATE agent_history_jobs SET status = 'completed' WHERE id = 'job-transfer'`)
	mustExecStore(t, `INSERT INTO agent_history_jobs (
		id, status, type, agent_ids, session_ids, source_user_id,
		source_workspace_id, target_user_id, target_workspace_id, total_topics
	) VALUES ('job-copy', 'pending', 'copy', '[]'::jsonb, '[]'::jsonb, $1, 'ws-del', $2, NULL, 1)`,
		ownerID, otherID)
	if affected, err := ownerStore.Delete(context.Background(), "ws-del"); err != nil || affected != 1 {
		t.Fatalf("delete with completed transfer + pending copy = %d err=%v, want 1 nil", affected, err)
	}
	if got := countRows(t, "workspaces", "id = 'ws-del'"); got != 0 {
		t.Fatalf("workspace rows after delete = %d", got)
	}
}
