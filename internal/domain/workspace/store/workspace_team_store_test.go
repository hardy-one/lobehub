package store_test

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestWorkspaceTeamStoreCreateListFindAndScope(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID      = "team-owner"
		memberID     = "team-member"
		inactiveID   = "team-inactive"
		outsiderID   = "team-outsider"
		otherOwnerID = "team-other-owner"
		creatorID    = "team-creator"
	)
	for _, id := range []string{ownerID, memberID, inactiveID, outsiderID, otherOwnerID, creatorID} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	seedWorkspace(t, "ws-team-a", ownerID, "Team A", "team-a", t0)
	seedWorkspace(t, "ws-team-b", otherOwnerID, "Team B", "team-b", t0)
	seedMember(t, "ws-team-a", memberID, "member", t0)
	seedMember(t, "ws-team-a", inactiveID, "member", t0)
	if _, err := testDB.ExecContext(context.Background(), `
		UPDATE workspace_members SET deleted_at = $1
		WHERE workspace_id = $2 AND user_id = $3`, t0, "ws-team-a", inactiveID); err != nil {
		t.Fatalf("soft-delete inactive member: %v", err)
	}

	teamStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(t0),
	})
	description := "Builds things"
	avatar := "🛠️"
	team, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID:            "team-eng",
		WorkspaceID:   "ws-team-a",
		Name:          "Engineering",
		Identifier:    "ENG",
		Description:   &description,
		Avatar:        &avatar,
		MemberUserIDs: []string{ownerID, memberID, memberID, outsiderID, inactiveID, " "},
	})
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	if team.ID != "team-eng" || team.WorkspaceID != "ws-team-a" || team.Name != "Engineering" ||
		team.Identifier != "ENG" {
		t.Fatalf("created team = %+v", team)
	}
	if team.Description == nil || *team.Description != description {
		t.Fatalf("team description = %v, want %q", team.Description, description)
	}
	if team.Avatar == nil || *team.Avatar != avatar {
		t.Fatalf("team avatar = %v, want %q", team.Avatar, avatar)
	}
	if team.CreatedBy == nil || *team.CreatedBy != ownerID {
		t.Fatalf("team created_by = %v, want %q", team.CreatedBy, ownerID)
	}
	if !team.CreatedAt.Equal(t0) || !team.UpdatedAt.Equal(t0) {
		t.Fatalf("team timestamps = %v/%v, want %v", team.CreatedAt, team.UpdatedAt, t0)
	}

	members, err := teamStore.ListMembers(context.Background(), "ws-team-a", "team-eng")
	if err != nil {
		t.Fatalf("list team members: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("team members = %d, want 2 (active members only): %+v", len(members), members)
	}
	// Equal created_at timestamps fall back to user_id ascending.
	if members[0].UserID != memberID || members[1].UserID != ownerID {
		t.Fatalf("team member order = [%s, %s], want [%s, %s]",
			members[0].UserID, members[1].UserID, memberID, ownerID)
	}
	for _, member := range members {
		if member.TeamID != "team-eng" || member.WorkspaceID != "ws-team-a" ||
			member.Role != "member" || !member.CreatedAt.Equal(t0) {
			t.Fatalf("team member row = %+v", member)
		}
	}
	userIDs, err := teamStore.ListMemberUserIDs(context.Background(), "ws-team-a", "team-eng")
	if err != nil || !reflect.DeepEqual(userIDs, []string{memberID, ownerID}) {
		t.Fatalf("team member user ids = %v err=%v", userIDs, err)
	}
	gotMember, err := teamStore.GetMember(context.Background(), "ws-team-a", "team-eng", memberID)
	if err != nil || gotMember == nil || gotMember.Role != "member" {
		t.Fatalf("get team member = %+v err=%v", gotMember, err)
	}
	if missingMember, err := teamStore.GetMember(context.Background(), "ws-team-a", "team-eng", outsiderID); err != nil || missingMember != nil {
		t.Fatalf("outsider team member = %+v err=%v, want nil", missingMember, err)
	}

	qa, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID:          "team-qa",
		WorkspaceID: "ws-team-a",
		Name:        "QA",
		Identifier:  "QA",
		CreatedBy:   creatorID,
	})
	if err != nil {
		t.Fatalf("create team with explicit creator: %v", err)
	}
	if qa.CreatedBy == nil || *qa.CreatedBy != creatorID || qa.Description != nil || qa.Avatar != nil {
		t.Fatalf("qa team mapping = %+v", qa)
	}

	otherTeamStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: otherOwnerID,
		Clock:  fixedClock(t0),
	})
	otherTeam, err := otherTeamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID:          "team-b-eng",
		WorkspaceID: "ws-team-b",
		Name:        "Engineering B",
		Identifier:  "ENG",
	})
	if err != nil {
		t.Fatalf("same identifier in another workspace must be allowed: %v", err)
	}

	teams, err := teamStore.List(context.Background(), "ws-team-a")
	if err != nil {
		t.Fatalf("list teams: %v", err)
	}
	if len(teams) != 2 || teams[0].Name != "Engineering" || teams[0].MemberCount != 2 ||
		teams[1].Name != "QA" || teams[1].MemberCount != 0 {
		t.Fatalf("listed teams = %+v", teams)
	}
	if teams[0].CreatedAt.IsZero() || teams[0].UpdatedAt.IsZero() {
		t.Fatalf("listed team timestamps missing: %+v", teams[0])
	}

	found, err := teamStore.FindByID(context.Background(), "ws-team-a", "team-eng")
	if err != nil || found == nil || !reflect.DeepEqual(found, team) {
		t.Fatalf("find team by id = %+v err=%v", found, err)
	}
	if foreign, err := teamStore.FindByID(context.Background(), "ws-team-a", otherTeam.ID); err != nil || foreign != nil {
		t.Fatalf("foreign team find = %+v err=%v, want nil", foreign, err)
	}
	if missing, err := teamStore.FindByID(context.Background(), "ws-team-a", "missing"); err != nil || missing != nil {
		t.Fatalf("missing team find = %+v err=%v, want nil", missing, err)
	}
	if empty, err := teamStore.FindByID(context.Background(), "ws-team-a", ""); err != nil || empty != nil {
		t.Fatalf("empty team find = %+v err=%v, want nil", empty, err)
	}

	byIDs, err := teamStore.FindByIDs(context.Background(), "ws-team-a",
		[]string{"team-qa", otherTeam.ID, "team-eng", "team-eng", ""})
	if err != nil {
		t.Fatalf("find teams by ids: %v", err)
	}
	if len(byIDs) != 2 || byIDs[0].ID != "team-eng" || byIDs[1].ID != "team-qa" {
		t.Fatalf("find teams by ids = %+v", byIDs)
	}
	if none, err := teamStore.FindByIDs(context.Background(), "ws-team-a", nil); err != nil || len(none) != 0 {
		t.Fatalf("find teams by empty ids = %v err=%v", none, err)
	}

	taken, err := teamStore.IsIdentifierTaken(context.Background(), "ws-team-a", "ENG", "")
	if err != nil || !taken {
		t.Fatalf("identifier ENG taken = %v err=%v, want true", taken, err)
	}
	excluded, err := teamStore.IsIdentifierTaken(context.Background(), "ws-team-a", "ENG", "team-eng")
	if err != nil || excluded {
		t.Fatalf("identifier ENG excluding team-eng = %v err=%v, want false", excluded, err)
	}
	otherTaken, err := teamStore.IsIdentifierTaken(context.Background(), "ws-team-a", "OPS", "")
	if err != nil || otherTaken {
		t.Fatalf("identifier OPS taken = %v err=%v, want false", otherTaken, err)
	}
	if emptyTaken, err := teamStore.IsIdentifierTaken(context.Background(), "ws-team-a", "", ""); err != nil || emptyTaken {
		t.Fatalf("empty identifier taken = %v err=%v, want false", emptyTaken, err)
	}

	// SQL NULL description/avatar map to nil.
	if _, err := testDB.ExecContext(context.Background(),
		`UPDATE workspace_teams SET description = NULL, avatar = NULL WHERE id = 'team-eng'`); err != nil {
		t.Fatalf("null team columns: %v", err)
	}
	nulled, err := teamStore.FindByID(context.Background(), "ws-team-a", "team-eng")
	if err != nil || nulled == nil || nulled.Description != nil || nulled.Avatar != nil {
		t.Fatalf("null mapping = %+v err=%v", nulled, err)
	}

	pinned := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID:      ownerID,
		WorkspaceID: stringPointer("ws-team-a"),
		Clock:       fixedClock(t0),
	})
	if pinnedTeams, err := pinned.List(context.Background(), ""); err != nil || len(pinnedTeams) != 2 {
		t.Fatalf("pinned list with default workspace = %+v err=%v", pinnedTeams, err)
	}
	checkScope := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrScopeMismatch) {
			t.Fatalf("%s error = %v, want ErrScopeMismatch", name, err)
		}
	}
	_, err = pinned.List(context.Background(), "ws-team-b")
	checkScope("pinned list", err)
	_, err = pinned.FindByID(context.Background(), "ws-team-b", otherTeam.ID)
	checkScope("pinned find by id", err)
	_, err = pinned.FindByIDs(context.Background(), "ws-team-b", []string{otherTeam.ID})
	checkScope("pinned find by ids", err)
	_, err = pinned.IsIdentifierTaken(context.Background(), "ws-team-b", "ENG", "")
	checkScope("pinned identifier check", err)
	_, err = pinned.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-b", Name: "Nope", Identifier: "NOPE",
	})
	checkScope("pinned create", err)
	_, err = pinned.Update(context.Background(), "ws-team-b", otherTeam.ID, store.WorkspaceTeamUpdate{})
	checkScope("pinned update", err)
	_, err = pinned.Delete(context.Background(), "ws-team-b", otherTeam.ID)
	checkScope("pinned delete", err)
	_, err = pinned.ListMembers(context.Background(), "ws-team-b", otherTeam.ID)
	checkScope("pinned list members", err)
	_, err = pinned.GetMember(context.Background(), "ws-team-b", otherTeam.ID, otherOwnerID)
	checkScope("pinned get member", err)
	_, err = pinned.AddMembers(context.Background(), "ws-team-b", otherTeam.ID, []string{otherOwnerID})
	checkScope("pinned add members", err)
	_, err = pinned.RemoveMember(context.Background(), "ws-team-b", otherTeam.ID, otherOwnerID)
	checkScope("pinned remove member", err)
	_, err = pinned.UpdateMemberRole(context.Background(), "ws-team-b", otherTeam.ID, otherOwnerID, "admin")
	checkScope("pinned update member role", err)
}

func TestWorkspaceTeamStoreUpdateDeleteCleanupAndConstraints(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID      = "team-u-owner"
		adminID      = "team-u-admin"
		memberID     = "team-u-member"
		otherOwnerID = "team-u-other"
		creatorID    = "team-u-creator"
	)
	for _, id := range []string{ownerID, adminID, memberID, otherOwnerID, creatorID} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-team-update-a", ownerID, "Update A", "update-a", t0)
	seedWorkspace(t, "ws-team-update-b", otherOwnerID, "Update B", "update-b", t0)
	seedMember(t, "ws-team-update-a", adminID, "admin", t0)
	seedMember(t, "ws-team-update-a", memberID, "member", t0)

	now := t0
	clock := func() time.Time { return now }
	teamStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: ownerID,
		Clock:  clock,
	})
	description := "Initial"
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID:            "team-update-eng",
		WorkspaceID:   "ws-team-update-a",
		Name:          "Engineering",
		Identifier:    "ENG",
		Description:   &description,
		MemberUserIDs: []string{ownerID, memberID},
	}); err != nil {
		t.Fatalf("create eng team: %v", err)
	}
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID:          "team-update-qa",
		WorkspaceID: "ws-team-update-a",
		Name:        "QA",
		Identifier:  "QA",
	}); err != nil {
		t.Fatalf("create qa team: %v", err)
	}
	otherStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: otherOwnerID,
		Clock:  clock,
	})
	otherTeam, err := otherStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID:          "team-update-b",
		WorkspaceID: "ws-team-update-b",
		Name:        "B",
		Identifier:  "ENG",
	})
	if err != nil {
		t.Fatalf("create other workspace team: %v", err)
	}

	now = t0.Add(time.Hour)
	newDescription := "Updated"
	newAvatar := "🚀"
	updated, err := teamStore.Update(context.Background(), "ws-team-update-a", "team-update-eng",
		store.WorkspaceTeamUpdate{
			Avatar:      store.SetOptional(&newAvatar),
			Description: store.SetOptional(&newDescription),
			Identifier:  store.SetOptional("PLAT"),
			Name:        store.SetOptional("Platform"),
		})
	if err != nil {
		t.Fatalf("update team: %v", err)
	}
	if updated.Name != "Platform" || updated.Identifier != "PLAT" ||
		updated.Description == nil || *updated.Description != newDescription ||
		updated.Avatar == nil || *updated.Avatar != newAvatar {
		t.Fatalf("updated team = %+v", updated)
	}
	if !updated.CreatedAt.Equal(t0) || !updated.UpdatedAt.Equal(now) {
		t.Fatalf("updated timestamps = %v/%v, want %v/%v",
			updated.CreatedAt, updated.UpdatedAt, t0, now)
	}

	now = t0.Add(2 * time.Hour)
	cleared, err := teamStore.Update(context.Background(), "ws-team-update-a", "team-update-eng",
		store.WorkspaceTeamUpdate{
			Avatar:      store.ClearOptional[*string](),
			Description: store.ClearOptional[*string](),
		})
	if err != nil {
		t.Fatalf("clear team fields: %v", err)
	}
	if cleared.Description != nil || cleared.Avatar != nil {
		t.Fatalf("cleared team fields = %+v", cleared)
	}
	if cleared.Name != "Platform" || cleared.Identifier != "PLAT" {
		t.Fatalf("cleared update changed omitted fields = %+v", cleared)
	}

	now = t0.Add(3 * time.Hour)
	touched, err := teamStore.Update(context.Background(), "ws-team-update-a", "team-update-eng",
		store.WorkspaceTeamUpdate{})
	if err != nil || touched == nil || !touched.UpdatedAt.Equal(now) {
		t.Fatalf("empty patch = %+v err=%v, want updated_at bumped to %v", touched, err, now)
	}

	if missing, err := teamStore.Update(context.Background(), "ws-team-update-a", "missing",
		store.WorkspaceTeamUpdate{Name: store.SetOptional("X")}); err != nil || missing != nil {
		t.Fatalf("update missing team = %+v err=%v", missing, err)
	}
	if foreign, err := teamStore.Update(context.Background(), "ws-team-update-a", otherTeam.ID,
		store.WorkspaceTeamUpdate{Name: store.SetOptional("Hijacked")}); err != nil || foreign != nil {
		t.Fatalf("update foreign team = %+v err=%v", foreign, err)
	}
	if _, err := teamStore.Update(context.Background(), "ws-team-update-a", "team-update-eng",
		store.WorkspaceTeamUpdate{Name: store.SetOptional("  ")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update blank name error = %v, want ErrInvalidInput", err)
	}
	if _, err := teamStore.Update(context.Background(), "ws-team-update-a", "team-update-eng",
		store.WorkspaceTeamUpdate{Identifier: store.SetOptional("")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update blank identifier error = %v, want ErrInvalidInput", err)
	}

	if _, err := teamStore.Update(context.Background(), "ws-team-update-a", "team-update-qa",
		store.WorkspaceTeamUpdate{Identifier: store.SetOptional("PLAT")}); !errors.Is(err, store.ErrTeamIdentifierConflict) ||
		!errors.Is(err, store.ErrConflict) {
		t.Fatalf("update identifier conflict error = %v, want ErrTeamIdentifierConflict/ErrConflict", err)
	}

	// Constraint errors on create.
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-update-a", Name: "Dup Identifier", Identifier: "PLAT",
	}); !errors.Is(err, store.ErrTeamIdentifierConflict) {
		t.Fatalf("duplicate identifier error = %v, want ErrTeamIdentifierConflict", err)
	}
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID: "team-update-eng", WorkspaceID: "ws-team-update-a", Name: "Dup ID", Identifier: "DUP",
	}); !errors.Is(err, store.ErrTeamIDConflict) {
		t.Fatalf("duplicate team id error = %v, want ErrTeamIDConflict", err)
	}
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-update-a", Name: "Long Identifier",
		Identifier: strings.Repeat("A", 17),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("overlong identifier error = %v, want ErrInvalidInput", err)
	}
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-update-a", Name: strings.Repeat("n", 256), Identifier: "LONG",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("overlong name error = %v, want ErrInvalidInput", err)
	}
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-update-a", Name: "Ghost", Identifier: "GHOST", CreatedBy: "ghost-user",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing creator error = %v, want ErrReferenceViolation", err)
	}
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-update-a", Name: "", Identifier: "EMPTY",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank name error = %v, want ErrInvalidInput", err)
	}
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-update-a", Name: "Empty", Identifier: " ",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank identifier error = %v, want ErrInvalidInput", err)
	}

	// Delete returns the row and cascades its team memberships.
	deleted, err := teamStore.Delete(context.Background(), "ws-team-update-a", "team-update-eng")
	if err != nil || deleted == nil || deleted.ID != "team-update-eng" {
		t.Fatalf("delete team = %+v err=%v", deleted, err)
	}
	if got := countRows(t, "workspace_team_members", "team_id = $1", "team-update-eng"); got != 0 {
		t.Fatalf("team members after delete = %d, want 0", got)
	}
	if again, err := teamStore.Delete(context.Background(), "ws-team-update-a", "team-update-eng"); err != nil || again != nil {
		t.Fatalf("delete team again = %+v err=%v", again, err)
	}
	if foreign, err := teamStore.Delete(context.Background(), "ws-team-update-a", otherTeam.ID); err != nil || foreign != nil {
		t.Fatalf("delete foreign team = %+v err=%v", foreign, err)
	}

	// Deleting the creator user nulls created_by but keeps the team.
	if _, err := teamStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID: "team-update-creator", WorkspaceID: "ws-team-update-a", Name: "Creator",
		Identifier: "CRT", CreatedBy: creatorID,
	}); err != nil {
		t.Fatalf("create creator team: %v", err)
	}
	if _, err := testDB.ExecContext(context.Background(),
		`DELETE FROM users WHERE id = $1`, creatorID); err != nil {
		t.Fatalf("delete creator user: %v", err)
	}
	afterDelete, err := teamStore.FindByID(context.Background(), "ws-team-update-a", "team-update-creator")
	if err != nil || afterDelete == nil || afterDelete.CreatedBy != nil {
		t.Fatalf("team created_by after user delete = %+v err=%v", afterDelete, err)
	}

	// Deleting the workspace cascades teams and team members only for it.
	if _, err := teamStore.AddMembers(context.Background(), "ws-team-update-a", "team-update-qa",
		[]string{adminID, memberID}); err != nil {
		t.Fatalf("seed qa team members: %v", err)
	}
	if _, err := testDB.ExecContext(context.Background(),
		`DELETE FROM workspaces WHERE id = 'ws-team-update-a'`); err != nil {
		t.Fatalf("delete workspace: %v", err)
	}
	if got := countRows(t, "workspace_teams", "workspace_id = $1", "ws-team-update-a"); got != 0 {
		t.Fatalf("teams after workspace delete = %d, want 0", got)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = $1", "ws-team-update-a"); got != 0 {
		t.Fatalf("team members after workspace delete = %d, want 0", got)
	}
	if got := countRows(t, "workspace_teams", "workspace_id = $1", "ws-team-update-b"); got != 1 {
		t.Fatalf("other workspace teams = %d, want 1", got)
	}
}

func TestWorkspaceTeamStoreMembersPermissionsAndCleanup(t *testing.T) {
	resetWorkspaceTables(t)

	const (
		ownerID      = "team-p-owner"
		adminID      = "team-p-admin"
		memberID     = "team-p-member"
		viewerID     = "team-p-viewer"
		outsiderID   = "team-p-outsider"
		otherOwnerID = "team-p-other"
	)
	for _, id := range []string{ownerID, adminID, memberID, viewerID, outsiderID, otherOwnerID} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-team-perm-a", ownerID, "Perm A", "perm-a", t0)
	seedWorkspace(t, "ws-team-perm-b", otherOwnerID, "Perm B", "perm-b", t0)
	seedMember(t, "ws-team-perm-a", adminID, "admin", t0)
	seedMember(t, "ws-team-perm-a", memberID, "member", t0)
	seedMember(t, "ws-team-perm-a", viewerID, "viewer", t0)

	ownerStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: ownerID,
		Clock:  fixedClock(t0),
	})
	if _, err := ownerStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID: "team-perm-eng", WorkspaceID: "ws-team-perm-a", Name: "Engineering",
		Identifier: "ENG", MemberUserIDs: []string{ownerID, memberID},
	}); err != nil {
		t.Fatalf("create eng team: %v", err)
	}
	if _, err := ownerStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID: "team-perm-ops", WorkspaceID: "ws-team-perm-a", Name: "Ops",
		Identifier: "OPS", MemberUserIDs: []string{memberID},
	}); err != nil {
		t.Fatalf("create ops team: %v", err)
	}
	otherStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: otherOwnerID, Clock: fixedClock(t0),
	})
	if _, err := otherStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID: "team-perm-b", WorkspaceID: "ws-team-perm-b", Name: "Other", Identifier: "OTH",
	}); err != nil {
		t.Fatalf("create other team: %v", err)
	}

	memberStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: memberID, Clock: fixedClock(t0),
	})
	if _, err := memberStore.List(context.Background(), "ws-team-perm-a"); err != nil {
		t.Fatalf("member list teams: %v", err)
	}
	if _, err := memberStore.FindByID(context.Background(), "ws-team-perm-a", "team-perm-eng"); err != nil {
		t.Fatalf("member find team: %v", err)
	}
	if _, err := memberStore.FindByIDs(context.Background(), "ws-team-perm-a", []string{"team-perm-eng"}); err != nil {
		t.Fatalf("member find teams: %v", err)
	}
	if _, err := memberStore.IsIdentifierTaken(context.Background(), "ws-team-perm-a", "ENG", ""); err != nil {
		t.Fatalf("member identifier check: %v", err)
	}
	if _, err := memberStore.ListMembers(context.Background(), "ws-team-perm-a", "team-perm-eng"); err != nil {
		t.Fatalf("member list team members: %v", err)
	}
	if _, err := memberStore.ListMemberUserIDs(context.Background(), "ws-team-perm-a", "team-perm-eng"); err != nil {
		t.Fatalf("member list team member ids: %v", err)
	}
	if _, err := memberStore.GetMember(context.Background(), "ws-team-perm-a", "team-perm-eng", memberID); err != nil {
		t.Fatalf("member get team member: %v", err)
	}

	_, err := memberStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-perm-a", Name: "Denied", Identifier: "DENY",
	})
	if !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member create team error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberStore.Update(context.Background(), "ws-team-perm-a", "team-perm-eng",
		store.WorkspaceTeamUpdate{Name: store.SetOptional("Denied")}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member update team error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberStore.Delete(context.Background(), "ws-team-perm-a", "team-perm-eng"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member delete team error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberStore.AddMembers(context.Background(), "ws-team-perm-a", "team-perm-eng",
		[]string{viewerID}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member add team members error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberStore.RemoveMember(context.Background(), "ws-team-perm-a", "team-perm-eng",
		memberID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member remove team member error = %v, want ErrPermissionDenied", err)
	}
	if _, err := memberStore.UpdateMemberRole(context.Background(), "ws-team-perm-a", "team-perm-eng",
		memberID, "admin"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member update team role error = %v, want ErrPermissionDenied", err)
	}

	viewerStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: viewerID, Clock: fixedClock(t0),
	})
	if _, err := viewerStore.List(context.Background(), "ws-team-perm-a"); err != nil {
		t.Fatalf("viewer list teams: %v", err)
	}
	if _, err := viewerStore.Update(context.Background(), "ws-team-perm-a", "team-perm-eng",
		store.WorkspaceTeamUpdate{}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update team error = %v, want ErrPermissionDenied", err)
	}

	outsiderStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: outsiderID, Clock: fixedClock(t0),
	})
	if _, err := outsiderStore.List(context.Background(), "ws-team-perm-a"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider list teams error = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsiderStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-perm-a", Name: "Denied", Identifier: "DENY",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("outsider create team error = %v, want ErrPermissionDenied", err)
	}

	adminStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: adminID, Clock: fixedClock(t0),
	})
	added, err := adminStore.AddMembers(context.Background(), "ws-team-perm-a", "team-perm-eng",
		[]string{memberID, viewerID, outsiderID, adminID})
	if err != nil {
		t.Fatalf("admin add members: %v", err)
	}
	if !reflect.DeepEqual(added, []string{viewerID, adminID}) {
		t.Fatalf("newly added team members = %v, want [%s %s]", added, viewerID, adminID)
	}
	again, err := adminStore.AddMembers(context.Background(), "ws-team-perm-a", "team-perm-eng",
		[]string{viewerID, adminID})
	if err != nil || len(again) != 0 {
		t.Fatalf("idempotent add members = %v err=%v, want empty", again, err)
	}
	if foreignAdded, err := adminStore.AddMembers(context.Background(), "ws-team-perm-a", "team-perm-b",
		[]string{adminID}); err != nil || len(foreignAdded) != 0 {
		t.Fatalf("foreign team add members = %v err=%v, want empty", foreignAdded, err)
	}
	if missingAdded, err := adminStore.AddMembers(context.Background(), "ws-team-perm-a", "missing",
		[]string{adminID}); err != nil || len(missingAdded) != 0 {
		t.Fatalf("missing team add members = %v err=%v, want empty", missingAdded, err)
	}
	if emptyAdded, err := adminStore.AddMembers(context.Background(), "ws-team-perm-a", "team-perm-eng",
		nil); err != nil || len(emptyAdded) != 0 {
		t.Fatalf("empty add members = %v err=%v, want empty", emptyAdded, err)
	}
	if got, err := adminStore.GetMember(context.Background(), "ws-team-perm-a", "team-perm-eng",
		viewerID); err != nil || got == nil || got.Role != "member" {
		t.Fatalf("added viewer team member = %+v err=%v", got, err)
	}

	affected, err := adminStore.UpdateMemberRole(context.Background(), "ws-team-perm-a", "team-perm-eng",
		viewerID, "admin")
	if err != nil || affected != 1 {
		t.Fatalf("update team member role = %d err=%v, want 1", affected, err)
	}
	if got, err := adminStore.GetMember(context.Background(), "ws-team-perm-a", "team-perm-eng",
		viewerID); err != nil || got == nil || got.Role != "admin" {
		t.Fatalf("updated team member = %+v err=%v", got, err)
	}
	if _, err := adminStore.UpdateMemberRole(context.Background(), "ws-team-perm-a", "team-perm-eng",
		viewerID, "owner"); !errors.Is(err, store.ErrInvalidRole) {
		t.Fatalf("team owner role error = %v, want ErrInvalidRole", err)
	}
	if unknownAffected, err := adminStore.UpdateMemberRole(context.Background(), "ws-team-perm-a",
		"team-perm-eng", outsiderID, "member"); err != nil || unknownAffected != 0 {
		t.Fatalf("unknown team member role update = %d err=%v, want 0", unknownAffected, err)
	}
	if foreignAffected, err := adminStore.UpdateMemberRole(context.Background(), "ws-team-perm-a",
		"team-perm-b", otherOwnerID, "member"); err != nil || foreignAffected != 0 {
		t.Fatalf("foreign team role update = %d err=%v, want 0", foreignAffected, err)
	}

	removed, err := adminStore.RemoveMember(context.Background(), "ws-team-perm-a", "team-perm-eng",
		viewerID)
	if err != nil || !removed {
		t.Fatalf("remove team member = %v err=%v, want true", removed, err)
	}
	if removedAgain, err := adminStore.RemoveMember(context.Background(), "ws-team-perm-a",
		"team-perm-eng", viewerID); err != nil || removedAgain {
		t.Fatalf("remove team member again = %v err=%v, want false", removedAgain, err)
	}
	if removedForeign, err := adminStore.RemoveMember(context.Background(), "ws-team-perm-a",
		"team-perm-b", otherOwnerID); err != nil || removedForeign {
		t.Fatalf("remove foreign team member = %v err=%v, want false", removedForeign, err)
	}
	if _, err := adminStore.RemoveMember(context.Background(), "ws-team-perm-a", "team-perm-eng",
		""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("remove blank team member error = %v, want ErrInvalidInput", err)
	}

	// Removing a workspace member soft-deletes the membership and drops the
	// member's team rows across this workspace in the same transaction.
	if _, err := ownerStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID: "team-perm-extra", WorkspaceID: "ws-team-perm-a", Name: "Extra",
		Identifier: "EXTRA", MemberUserIDs: []string{memberID},
	}); err != nil {
		t.Fatalf("create extra team: %v", err)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = $1 AND user_id = $2",
		"ws-team-perm-a", memberID); got != 3 {
		t.Fatalf("member team memberships before removal = %d, want 3", got)
	}
	memberManager := store.NewWorkspaceMemberStore(testDB, store.WorkspaceMemberStoreOptions{
		UserID: ownerID, Clock: fixedClock(t0),
	})
	result, err := memberManager.RemoveMember(context.Background(), "ws-team-perm-a", memberID)
	if err != nil || !result.Removed || result.TeamMembershipsRemoved != 3 {
		t.Fatalf("workspace member removal = %+v err=%v, want removed with 3 team rows", result, err)
	}
	if got := countRows(t, "workspace_team_members", "workspace_id = $1 AND user_id = $2",
		"ws-team-perm-a", memberID); got != 0 {
		t.Fatalf("member team memberships after removal = %d, want 0", got)
	}
	if reassign, err := adminStore.AddMembers(context.Background(), "ws-team-perm-a", "team-perm-eng",
		[]string{memberID}); err != nil || len(reassign) != 0 {
		t.Fatalf("add removed workspace member to team = %v err=%v, want empty", reassign, err)
	}
	engMembers, err := ownerStore.ListMemberUserIDs(context.Background(), "ws-team-perm-a", "team-perm-eng")
	if err != nil {
		t.Fatalf("list eng members: %v", err)
	}
	sort.Strings(engMembers)
	if !reflect.DeepEqual(engMembers, []string{adminID, ownerID}) {
		t.Fatalf("eng members after removal = %v, want [%s %s]", engMembers, adminID, ownerID)
	}
}

func TestWorkspaceTeamStoreNilDBAndCanceledContext(t *testing.T) {
	ctx := context.Background()
	nilStores := []*store.WorkspaceTeamStore{
		nil,
		store.NewWorkspaceTeamStore(nil, store.WorkspaceTeamStoreOptions{UserID: "u"}),
	}
	checkNil := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, store.ErrNilDB) {
			t.Fatalf("%s error = %v, want ErrNilDB", name, err)
		}
	}
	for i, nilStore := range nilStores {
		_, err := nilStore.List(ctx, "ws")
		checkNil("list", err)
		_, err = nilStore.FindByID(ctx, "ws", "team")
		checkNil("find by id", err)
		_, err = nilStore.FindByIDs(ctx, "ws", []string{"team"})
		checkNil("find by ids", err)
		_, err = nilStore.IsIdentifierTaken(ctx, "ws", "ENG", "")
		checkNil("identifier taken", err)
		_, err = nilStore.Create(ctx, store.CreateWorkspaceTeamInput{
			WorkspaceID: "ws", Name: "Team", Identifier: "T",
		})
		checkNil("create", err)
		_, err = nilStore.Update(ctx, "ws", "team", store.WorkspaceTeamUpdate{})
		checkNil("update", err)
		_, err = nilStore.Delete(ctx, "ws", "team")
		checkNil("delete", err)
		_, err = nilStore.ListMembers(ctx, "ws", "team")
		checkNil("list members", err)
		_, err = nilStore.ListMemberUserIDs(ctx, "ws", "team")
		checkNil("list member ids", err)
		_, err = nilStore.GetMember(ctx, "ws", "team", "u")
		checkNil("get member", err)
		_, err = nilStore.AddMembers(ctx, "ws", "team", []string{"u"})
		checkNil("add members", err)
		_, err = nilStore.RemoveMember(ctx, "ws", "team", "u")
		checkNil("remove member", err)
		_, err = nilStore.UpdateMemberRole(ctx, "ws", "team", "u", "admin")
		checkNil("update member role", err)
		if i == 0 {
			// errors.Is works through the nil receiver for every exported method.
			continue
		}
	}

	resetWorkspaceTables(t)
	const (
		ownerID  = "team-c-owner"
		memberID = "team-c-member"
	)
	mustInsertUser(t, ownerID)
	mustInsertUser(t, memberID)
	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-team-cancel", ownerID, "Cancel", "cancel", now)
	seedMember(t, "ws-team-cancel", memberID, "member", now)

	liveStore := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{
		UserID: ownerID, Clock: fixedClock(now),
	})
	if _, err := liveStore.Create(context.Background(), store.CreateWorkspaceTeamInput{
		ID: "team-cancel", WorkspaceID: "ws-team-cancel", Name: "Cancel",
		Identifier: "CAN", MemberUserIDs: []string{ownerID},
	}); err != nil {
		t.Fatalf("seed team: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	checkCanceled := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%s error = %v, want context.Canceled", name, err)
		}
	}
	_, err := liveStore.List(canceledCtx, "ws-team-cancel")
	checkCanceled("list", err)
	_, err = liveStore.FindByID(canceledCtx, "ws-team-cancel", "team-cancel")
	checkCanceled("find by id", err)
	_, err = liveStore.FindByIDs(canceledCtx, "ws-team-cancel", []string{"team-cancel"})
	checkCanceled("find by ids", err)
	_, err = liveStore.IsIdentifierTaken(canceledCtx, "ws-team-cancel", "CAN", "")
	checkCanceled("identifier taken", err)
	_, err = liveStore.Create(canceledCtx, store.CreateWorkspaceTeamInput{
		WorkspaceID: "ws-team-cancel", Name: "Nope", Identifier: "NOPE",
	})
	checkCanceled("create", err)
	_, err = liveStore.Update(canceledCtx, "ws-team-cancel", "team-cancel", store.WorkspaceTeamUpdate{})
	checkCanceled("update", err)
	_, err = liveStore.Delete(canceledCtx, "ws-team-cancel", "team-cancel")
	checkCanceled("delete", err)
	_, err = liveStore.ListMembers(canceledCtx, "ws-team-cancel", "team-cancel")
	checkCanceled("list members", err)
	_, err = liveStore.ListMemberUserIDs(canceledCtx, "ws-team-cancel", "team-cancel")
	checkCanceled("list member ids", err)
	_, err = liveStore.GetMember(canceledCtx, "ws-team-cancel", "team-cancel", ownerID)
	checkCanceled("get member", err)
	_, err = liveStore.AddMembers(canceledCtx, "ws-team-cancel", "team-cancel", []string{memberID})
	checkCanceled("add members", err)
	_, err = liveStore.RemoveMember(canceledCtx, "ws-team-cancel", "team-cancel", memberID)
	checkCanceled("remove member", err)
	_, err = liveStore.UpdateMemberRole(canceledCtx, "ws-team-cancel", "team-cancel", ownerID, "admin")
	checkCanceled("update member role", err)

	unpinned := store.NewWorkspaceTeamStore(testDB, store.WorkspaceTeamStoreOptions{UserID: ownerID})
	if _, err := unpinned.List(context.Background(), ""); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unscoped empty workspace list error = %v, want ErrInvalidInput", err)
	}
	if _, err := unpinned.Create(context.Background(), store.CreateWorkspaceTeamInput{
		Name: "X", Identifier: "X",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unscoped empty workspace create error = %v, want ErrInvalidInput", err)
	}
}

func stringPointer(value string) *string {
	return &value
}
