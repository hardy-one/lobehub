package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestWorkspaceMemberStoreCRUDProfilesAndLifecycle(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID    = "wm-crud-owner"
		adminID    = "wm-crud-admin"
		memberID   = "wm-crud-member"
		viewerID   = "wm-crud-viewer"
		outsiderID = "wm-crud-outsider"
	)
	for _, id := range []string{ownerID, adminID, memberID, viewerID, outsiderID} {
		mustInsertUser(t, id)
	}
	now := time.Date(2026, 7, 1, 8, 30, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	workspace := mustCreateWorkspace(t, ownerID, "ws_member_crud", "Member CRUD", "member-crud", now)
	otherWorkspace := mustCreateWorkspace(t, outsiderID, "ws_member_crud_other", "Other", "member-crud-other", now)
	wsStore := store.NewWorkspaceStore(testDB, store.WorkspaceStoreOptions{UserID: ownerID, Clock: clock})
	ownerMembers := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{UserID: ownerID, Clock: clock})

	ownerRecord, err := ownerMembers.GetMember(context.Background(), workspace.ID, ownerID)
	if err != nil || ownerRecord == nil {
		t.Fatalf("get owner member: %+v err=%v", ownerRecord, err)
	}
	if ownerRecord.Role != "owner" || ownerRecord.DeletedAt != nil || ownerRecord.Config == nil ||
		len(ownerRecord.Config) != 0 || !ownerRecord.JoinedAt.Equal(now) || !ownerRecord.UpdatedAt.Equal(now) {
		t.Fatalf("owner member record = %+v", ownerRecord)
	}
	if role, err := ownerMembers.GetActiveMembershipRole(context.Background(), workspace.ID, ownerID); err != nil || role != "owner" {
		t.Fatalf("owner active role = %q err=%v", role, err)
	}
	if ok, err := ownerMembers.HasActiveMembership(context.Background(), workspace.ID, ownerID); err != nil || !ok {
		t.Fatalf("owner has membership = %v err=%v", ok, err)
	}
	if ok, err := ownerMembers.HasOwnerAccess(context.Background(), workspace.ID, ownerID); err != nil || !ok {
		t.Fatalf("owner has owner access = %v err=%v", ok, err)
	}
	if ok, err := ownerMembers.HasAdminAccess(context.Background(), workspace.ID, ownerID); err != nil || !ok {
		t.Fatalf("owner has admin access = %v err=%v", ok, err)
	}

	// Add/update duplicates and defaults.
	adminRecord, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      adminID,
		Role:        "admin",
	})
	if err != nil || adminRecord == nil || adminRecord.Role != "admin" || adminRecord.DeletedAt != nil {
		t.Fatalf("add admin = %+v err=%v", adminRecord, err)
	}
	memberRecord, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      memberID,
	})
	if err != nil || memberRecord == nil || memberRecord.Role != "member" {
		t.Fatalf("add default member = %+v err=%v", memberRecord, err)
	}
	if _, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      viewerID,
		Role:        "viewer",
	}); err != nil {
		t.Fatalf("add viewer: %v", err)
	}
	now = now.Add(time.Hour)
	duplicate, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      memberID,
		Role:        "viewer",
	})
	if err != nil || duplicate.Role != "viewer" || !duplicate.JoinedAt.Equal(now) {
		t.Fatalf("duplicate member update = %+v err=%v", duplicate, err)
	}
	duplicate, err = ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      memberID,
	})
	if err != nil || duplicate.Role != "member" {
		t.Fatalf("duplicate default role = %+v err=%v", duplicate, err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1", workspace.ID); got != 4 {
		t.Fatalf("membership row count after duplicates = %d, want 4", got)
	}
	if _, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      outsiderID,
		Role:        "owner",
	}); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("add owner role error = %v, want ErrInvalidRole", err)
	}
	if _, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      "missing-user",
		Role:        "member",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("add missing user error = %v, want ErrReferenceViolation", err)
	}

	activeMembers, err := ownerMembers.ListMembers(context.Background(), workspace.ID, store.ListMembersOptions{})
	if err != nil || len(activeMembers) != 4 {
		t.Fatalf("list members = %+v err=%v", activeMembers, err)
	}
	roleByUser := make(map[string]string, len(activeMembers))
	for _, member := range activeMembers {
		roleByUser[member.UserID] = member.Role
	}
	wantRoles := map[string]string{
		ownerID:  "owner",
		adminID:  "admin",
		memberID: "member",
		viewerID: "viewer",
	}
	if !reflect.DeepEqual(roleByUser, wantRoles) {
		t.Fatalf("active roles = %#v, want %#v", roleByUser, wantRoles)
	}
	roles, err := ownerMembers.GetRolesInWorkspaces(
		context.Background(),
		[]string{workspace.ID, "missing-workspace"},
		memberID,
	)
	if err != nil || !reflect.DeepEqual(roles, map[string]string{workspace.ID: "member"}) {
		t.Fatalf("roles in workspaces = %#v err=%v", roles, err)
	}

	// Profiles and config JSON mapping.
	if _, err := testDB.ExecContext(context.Background(),
		`UPDATE workspace_members SET config = '{"other":1}'::jsonb WHERE workspace_id = $1 AND user_id = $2`,
		workspace.ID, memberID,
	); err != nil {
		t.Fatalf("seed other config key: %v", err)
	}
	title := "Engineer"
	responsibilities := "Platform"
	nickname := "Kuro"
	badgeColor := "#123456"
	profiled, err := ownerMembers.UpdateMemberProfile(context.Background(), workspace.ID, memberID, store.MemberProfileUpdate{
		Title:            store.SetOptional(&title),
		Responsibilities: store.SetOptional(&responsibilities),
		Nickname:         store.SetOptional(&nickname),
		BadgeColor:       store.SetOptional(&badgeColor),
	})
	if err != nil || profiled == nil {
		t.Fatalf("update member profile: %+v err=%v", profiled, err)
	}
	if profiled.Title == nil || *profiled.Title != title ||
		profiled.Responsibilities == nil || *profiled.Responsibilities != responsibilities {
		t.Fatalf("profile text fields = %+v", profiled)
	}
	if !reflect.DeepEqual(profiled.Config, map[string]any{
		"badgeColor": badgeColor,
		"nickname":   nickname,
		"other":      float64(1),
	}) {
		t.Fatalf("profile config = %#v", profiled.Config)
	}

	clearedNickname, err := ownerMembers.UpdateMemberProfile(context.Background(), workspace.ID, memberID, store.MemberProfileUpdate{
		Nickname: store.ClearOptional[*string](),
	})
	if err != nil || clearedNickname == nil {
		t.Fatalf("clear nickname: %+v err=%v", clearedNickname, err)
	}
	if !reflect.DeepEqual(clearedNickname.Config, map[string]any{
		"badgeColor": badgeColor,
		"other":      float64(1),
	}) {
		t.Fatalf("config after clearing nickname = %#v", clearedNickname.Config)
	}
	if clearedNickname.Title == nil || *clearedNickname.Title != title {
		t.Fatalf("omitted title was changed: %+v", clearedNickname)
	}

	memberActor := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: memberID,
		Clock:  clock,
	})
	selfTitle := "Senior Engineer"
	selfUpdated, err := memberActor.UpdateMemberProfile(context.Background(), workspace.ID, memberID, store.MemberProfileUpdate{
		Title: store.SetOptional(&selfTitle),
	})
	if err != nil || selfUpdated == nil || selfUpdated.Title == nil || *selfUpdated.Title != selfTitle {
		t.Fatalf("self profile update = %+v err=%v", selfUpdated, err)
	}
	adminTitle := "Forbidden"
	if _, err := memberActor.UpdateMemberProfile(context.Background(), workspace.ID, adminID, store.MemberProfileUpdate{
		Title: store.SetOptional(&adminTitle),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member edit other profile error = %v, want ErrPermissionDenied", err)
	}
	adminActor := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: adminID,
		Clock:  clock,
	})
	viewerNickname := "  ViewerNick  "
	viewerTitle := "Reviewer"
	if _, err := adminActor.UpdateMemberProfile(context.Background(), workspace.ID, viewerID, store.MemberProfileUpdate{
		Title:    store.SetOptional(&viewerTitle),
		Nickname: store.SetOptional(&viewerNickname),
	}); err != nil {
		t.Fatalf("admin edit viewer profile: %v", err)
	}
	blankNickname := "   "
	if _, err := ownerMembers.UpdateMemberProfile(context.Background(), workspace.ID, adminID, store.MemberProfileUpdate{
		Nickname: store.SetOptional(&blankNickname),
	}); err != nil {
		t.Fatalf("set blank nickname: %v", err)
	}
	nicknames, err := adminActor.GetNicknames(context.Background(), workspace.ID, []string{memberID, adminID, viewerID, outsiderID})
	if err != nil || !reflect.DeepEqual(nicknames, map[string]string{viewerID: "ViewerNick"}) {
		t.Fatalf("nicknames = %#v err=%v", nicknames, err)
	}
	if _, err := memberActor.GetMember(context.Background(), workspace.ID, ownerID); err != nil {
		t.Fatalf("member read teammate: %v", err)
	}
	if _, err := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: outsiderID,
		Clock:  clock,
	}).GetMember(context.Background(), workspace.ID, memberID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider read member error = %v, want ErrPermissionDenied", err)
	}
	if _, err := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: outsiderID,
		Clock:  clock,
	}).GetNicknames(context.Background(), workspace.ID, []string{memberID}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider nicknames error = %v, want ErrPermissionDenied", err)
	}

	// Role updates and authorization.
	if affected, err := memberActor.UpdateMemberRole(context.Background(), workspace.ID, viewerID, "admin"); !errors.Is(err, store.ErrPermissionDenied) || affected != 0 {
		t.Fatalf("member update role = %d err=%v, want permission denied", affected, err)
	}
	if affected, err := adminActor.UpdateMemberRole(context.Background(), workspace.ID, memberID, "admin"); err != nil || affected != 1 {
		t.Fatalf("admin update role = %d err=%v", affected, err)
	}
	if affected, err := adminActor.UpdateMemberRole(context.Background(), workspace.ID, memberID, "viewer"); err != nil || affected != 1 {
		t.Fatalf("admin downgrade role = %d err=%v", affected, err)
	}
	if affected, err := adminActor.UpdateMemberRole(context.Background(), workspace.ID, ownerID, "admin"); !errors.Is(err, store.ErrOwnerCannotBeDemoted) || affected != 0 {
		t.Fatalf("demote primary owner = %d err=%v, want ErrOwnerCannotBeDemoted", affected, err)
	}
	if _, err := adminActor.UpdateMemberRole(context.Background(), workspace.ID, viewerID, "owner"); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("assign owner role error = %v, want ErrInvalidRole", err)
	}
	if _, err := adminActor.UpdateMemberRole(context.Background(), workspace.ID, viewerID, ""); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("empty role update error = %v, want ErrInvalidRole", err)
	}
	if roles, err := ownerMembers.GetRolesInWorkspaces(context.Background(), []string{workspace.ID}, memberID); err != nil ||
		roles[workspace.ID] != "viewer" {
		t.Fatalf("role after updates = %#v err=%v", roles, err)
	}

	// Removal clears profiles/config, drops team rows in this workspace only,
	// and blocks removing the primary owner.
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO workspace_teams (id, workspace_id, name, identifier, created_by)
		VALUES ('wm-team-a', $1, 'Team A', 'TA', $2),
		       ('wm-team-other', $3, 'Other Team', 'OT', $4)`,
		workspace.ID, ownerID, otherWorkspace.ID, outsiderID,
	); err != nil {
		t.Fatalf("seed workspace teams: %v", err)
	}
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO workspace_team_members (team_id, workspace_id, user_id, role)
		VALUES ('wm-team-a', $1, $2, 'member'),
		       ('wm-team-a', $1, $3, 'member'),
		       ('wm-team-other', $4, $2, 'member')`,
		workspace.ID, viewerID, adminID, otherWorkspace.ID,
	); err != nil {
		t.Fatalf("seed team members: %v", err)
	}
	if _, err := memberActor.RemoveMember(context.Background(), workspace.ID, viewerID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member remove error = %v, want ErrPermissionDenied", err)
	}
	if _, err := adminActor.RemoveMember(context.Background(), workspace.ID, ownerID); !errors.Is(err, store.ErrOwnerCannotBeRemoved) {
		t.Fatalf("remove primary owner error = %v, want ErrOwnerCannotBeRemoved", err)
	}
	now = now.Add(time.Hour)
	removed, err := adminActor.RemoveMember(context.Background(), workspace.ID, viewerID)
	if err != nil || !removed.Removed || removed.TeamMembershipsRemoved != 1 {
		t.Fatalf("remove viewer = %+v err=%v", removed, err)
	}
	role, deletedAt, config := queryMembership(t, workspace.ID, viewerID)
	if role != "viewer" || !deletedAt.Valid || config != "{}" {
		t.Fatalf("removed membership = role:%q deleted:%v config:%q", role, deletedAt, config)
	}
	var titleNull, responsibilitiesNull bool
	if err := testDB.QueryRowContext(context.Background(), `
		SELECT title IS NULL, responsibilities IS NULL
		FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`,
		workspace.ID, viewerID,
	).Scan(&titleNull, &responsibilitiesNull); err != nil || !titleNull || !responsibilitiesNull {
		t.Fatalf("removed profile not cleared: titleNull=%v respNull=%v err=%v", titleNull, responsibilitiesNull, err)
	}
	if got := countRows(t, "workspace_team_members", "team_id = 'wm-team-a' AND user_id = $1", viewerID); got != 0 {
		t.Fatalf("viewer team membership rows = %d, want 0", got)
	}
	if got := countRows(t, "workspace_team_members", "team_id = 'wm-team-a' AND user_id = $1", adminID); got != 1 {
		t.Fatalf("admin team membership rows = %d, want 1", got)
	}
	if got := countRows(t, "workspace_team_members", "team_id = 'wm-team-other' AND user_id = $1", viewerID); got != 1 {
		t.Fatalf("other-workspace team membership rows = %d, want 1", got)
	}
	if again, err := adminActor.RemoveMember(context.Background(), workspace.ID, viewerID); err != nil || again.Removed {
		t.Fatalf("second remove = %+v err=%v", again, err)
	}
	if member, err := ownerMembers.GetMember(context.Background(), workspace.ID, viewerID); err != nil || member != nil {
		t.Fatalf("get removed member = %+v err=%v", member, err)
	}
	activeAfterRemove, err := ownerMembers.ListMembers(context.Background(), workspace.ID, store.ListMembersOptions{})
	if err != nil || len(activeAfterRemove) != 3 {
		t.Fatalf("active after remove = %+v err=%v", activeAfterRemove, err)
	}
	withDeleted, err := ownerMembers.ListMembers(context.Background(), workspace.ID, store.ListMembersOptions{IncludeDeleted: true})
	if err != nil || len(withDeleted) != 4 {
		t.Fatalf("with deleted = %+v err=%v", withDeleted, err)
	}
	if roles, err := ownerMembers.GetRolesInWorkspaces(context.Background(), []string{workspace.ID}, viewerID); err != nil || len(roles) != 0 {
		t.Fatalf("removed member roles = %#v err=%v", roles, err)
	}
	if affected, err := adminActor.UpdateMemberRole(context.Background(), workspace.ID, viewerID, "admin"); err != nil || affected != 0 {
		t.Fatalf("update removed member role = %d err=%v", affected, err)
	}
	if profile, err := ownerMembers.UpdateMemberProfile(context.Background(), workspace.ID, viewerID, store.MemberProfileUpdate{}); err != nil || profile != nil {
		t.Fatalf("update removed profile = %+v err=%v", profile, err)
	}

	// Re-add revives the same row with cleared profile fields.
	now = now.Add(time.Hour)
	revived, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: workspace.ID,
		UserID:      viewerID,
		Role:        "member",
	})
	if err != nil || revived.Role != "member" || revived.DeletedAt != nil ||
		revived.Title != nil || revived.Responsibilities != nil || len(revived.Config) != 0 ||
		!revived.JoinedAt.Equal(now) {
		t.Fatalf("revived member = %+v err=%v", revived, err)
	}

	// Restore only operates on tombstones, and purge only deletes tombstones.
	if _, err := adminActor.RestoreRemovedMember(context.Background(), workspace.ID, viewerID, "viewer"); err != nil {
		t.Fatalf("restore active member: %v", err)
	}
	if _, err := adminActor.RemoveMember(context.Background(), workspace.ID, viewerID); err != nil {
		t.Fatalf("remove before restore: %v", err)
	}
	now = now.Add(time.Hour)
	restored, err := adminActor.RestoreRemovedMember(context.Background(), workspace.ID, viewerID, "viewer")
	if err != nil || restored == nil || restored.Role != "viewer" || restored.DeletedAt != nil ||
		!restored.JoinedAt.Equal(now) {
		t.Fatalf("restore removed member = %+v err=%v", restored, err)
	}
	if missing, err := adminActor.RestoreRemovedMember(context.Background(), workspace.ID, viewerID, "viewer"); err != nil || missing != nil {
		t.Fatalf("restore active member second call = %+v err=%v", missing, err)
	}
	if _, err := adminActor.RemoveMember(context.Background(), workspace.ID, viewerID); err != nil {
		t.Fatalf("remove before purge: %v", err)
	}
	if purged, err := adminActor.PurgeRemovedMember(context.Background(), workspace.ID, viewerID); err != nil || !purged {
		t.Fatalf("purge removed member = %v err=%v", purged, err)
	}
	if purged, err := adminActor.PurgeRemovedMember(context.Background(), workspace.ID, viewerID); err != nil || purged {
		t.Fatalf("second purge = %v err=%v", purged, err)
	}
	if purged, err := adminActor.PurgeRemovedMember(context.Background(), workspace.ID, adminID); err != nil || purged {
		t.Fatalf("purge active member = %v err=%v", purged, err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = $2", workspace.ID, viewerID); got != 0 {
		t.Fatalf("viewer row count after purge = %d, want 0", got)
	}
	if count, err := wsStore.CountUserMemberships(context.Background()); err != nil || count != 1 {
		t.Fatalf("owner membership count = %d err=%v, want 1", count, err)
	}
	if active, err := ownerMembers.ListMembers(context.Background(), workspace.ID, store.ListMembersOptions{}); err != nil || len(active) != 3 {
		t.Fatalf("active members after purge = %d err=%v, want 3", len(active), err)
	}
}

func TestWorkspaceMemberStoreScopePermissionAndNormalization(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID      = "wm-scope-owner"
		memberID     = "wm-scope-member"
		outsiderID   = "wm-scope-outsider"
		otherOwnerID = "wm-scope-other-owner"
	)
	for _, id := range []string{ownerID, memberID, outsiderID, otherOwnerID} {
		mustInsertUser(t, id)
	}
	now := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	wsA := mustCreateWorkspace(t, ownerID, "ws_scope_a", "Scope A", "scope-a", now)
	wsB := mustCreateWorkspace(t, otherOwnerID, "ws_scope_b", "Scope B", "scope-b", now.Add(time.Minute))

	scopedID := wsA.ID
	scopedOwner := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID:      ownerID,
		WorkspaceID: &scopedID,
		Clock:       clock,
	})
	added, err := scopedOwner.AddMember(context.Background(), store.AddMemberInput{
		UserID: memberID,
		Role:   "member",
	})
	if err != nil || added.WorkspaceID != wsA.ID {
		t.Fatalf("scoped add member = %+v err=%v", added, err)
	}
	if members, err := scopedOwner.ListMembers(context.Background(), "", store.ListMembersOptions{}); err != nil || len(members) != 2 {
		t.Fatalf("scoped list members = %+v err=%v", members, err)
	}
	if _, err := scopedOwner.GetMember(context.Background(), wsB.ID, otherOwnerID); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped get other workspace error = %v, want ErrScopeMismatch", err)
	}
	if _, err := scopedOwner.ListMembers(context.Background(), wsB.ID, store.ListMembersOptions{}); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped list other workspace error = %v, want ErrScopeMismatch", err)
	}
	if _, err := scopedOwner.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: wsB.ID, UserID: outsiderID, Role: "member",
	}); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped add other workspace error = %v, want ErrScopeMismatch", err)
	}
	if _, err := scopedOwner.RemoveMember(context.Background(), wsB.ID, otherOwnerID); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped remove other workspace error = %v, want ErrScopeMismatch", err)
	}
	if _, err := scopedOwner.GetRolesInWorkspaces(context.Background(), []string{wsB.ID}, otherOwnerID); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped roles other workspace error = %v, want ErrScopeMismatch", err)
	}
	if _, err := scopedOwner.TransferPrimaryOwnership(context.Background(), wsB.ID, outsiderID); !errors.Is(err, store.ErrScopeMismatch) {
		t.Fatalf("scoped transfer other workspace error = %v, want ErrScopeMismatch", err)
	}

	ownerMembers := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: ownerID,
		Clock:  clock,
	})
	if _, err := ownerMembers.GetMember(context.Background(), wsB.ID, otherOwnerID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("cross-workspace get error = %v, want ErrPermissionDenied", err)
	}
	if _, err := ownerMembers.ListMembers(context.Background(), wsB.ID, store.ListMembersOptions{}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("cross-workspace list error = %v, want ErrPermissionDenied", err)
	}
	if _, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: wsB.ID, UserID: outsiderID, Role: "member",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("cross-workspace add error = %v, want ErrPermissionDenied", err)
	}
	if _, err := ownerMembers.UpdateMemberRole(context.Background(), wsB.ID, otherOwnerID, "admin"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("cross-workspace role error = %v, want ErrPermissionDenied", err)
	}
	if _, err := ownerMembers.RemoveMember(context.Background(), wsB.ID, otherOwnerID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("cross-workspace remove error = %v, want ErrPermissionDenied", err)
	}
	if _, err := ownerMembers.GetNicknames(context.Background(), wsB.ID, []string{otherOwnerID}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("cross-workspace nicknames error = %v, want ErrPermissionDenied", err)
	}
	if got := countRows(t, "workspace_members", "workspace_id = $1 AND user_id = $2", wsB.ID, outsiderID); got != 0 {
		t.Fatalf("cross-workspace write leaked a row: %d", got)
	}

	// Regular members can read the workspace directory but cannot mutate it.
	memberActor := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: memberID,
		Clock:  clock,
	})
	if members, err := memberActor.ListMembers(context.Background(), wsA.ID, store.ListMembersOptions{}); err != nil || len(members) != 2 {
		t.Fatalf("member list = %+v err=%v", members, err)
	}
	if _, err := memberActor.UpdateMemberRole(context.Background(), wsA.ID, ownerID, "admin"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member role change error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberActor.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: wsA.ID, UserID: outsiderID, Role: "member",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member add error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberActor.RemoveMember(context.Background(), wsA.ID, ownerID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member remove error = %v, want ErrPermissionDenied", err)
	}

	// Legacy owner label not bound to primary_owner_id normalizes to admin.
	if _, err := ownerMembers.AddMember(context.Background(), store.AddMemberInput{
		WorkspaceID: wsA.ID, UserID: outsiderID, Role: "admin",
	}); err != nil {
		t.Fatalf("add normalization fixture: %v", err)
	}
	if _, err := testDB.ExecContext(context.Background(),
		`UPDATE workspace_members SET role = 'admin' WHERE workspace_id = $1 AND user_id = $2`,
		wsA.ID, ownerID,
	); err != nil {
		t.Fatalf("demote primary label: %v", err)
	}
	if _, err := testDB.ExecContext(context.Background(),
		`UPDATE workspace_members SET role = 'owner' WHERE workspace_id = $1 AND user_id = $2`,
		wsA.ID, outsiderID,
	); err != nil {
		t.Fatalf("promote legacy owner label: %v", err)
	}
	if role, err := ownerMembers.GetActiveMembershipRole(context.Background(), wsA.ID, outsiderID); err != nil || role != "admin" {
		t.Fatalf("legacy owner normalized role = %q err=%v, want admin", role, err)
	}
	if owner, err := ownerMembers.HasOwnerAccess(context.Background(), wsA.ID, outsiderID); err != nil || owner {
		t.Fatalf("legacy owner HasOwnerAccess = %v err=%v, want false", owner, err)
	}
	if admin, err := ownerMembers.HasAdminAccess(context.Background(), wsA.ID, outsiderID); err != nil || !admin {
		t.Fatalf("legacy owner HasAdminAccess = %v err=%v, want true", admin, err)
	}
	if owner, err := ownerMembers.HasOwnerAccess(context.Background(), wsA.ID, ownerID); err != nil || owner {
		t.Fatalf("primary owner with demoted label HasOwnerAccess = %v err=%v, want false", owner, err)
	}
}
