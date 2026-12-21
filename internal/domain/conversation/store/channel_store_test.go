package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func newChannelStoreFor(userID string, workspaceID *string) *store.ChannelStore {
	return store.NewChannelStore(testDB, store.ChannelStoreOptions{
		UserID:      userID,
		WorkspaceID: workspaceID,
	})
}

func requireChannelError(t *testing.T, err error, sentinel error) {
	t.Helper()
	if !errors.Is(err, sentinel) {
		t.Fatalf("error = %v, want %v", err, sentinel)
	}
}

func mustCreateChannel(t *testing.T, s *store.ChannelStore, title string) *store.ChannelRecord {
	t.Helper()
	rec, err := s.Create(testContext(t), store.CreateChannelInput{Title: title})
	if err != nil {
		t.Fatalf("Create channel: %v", err)
	}
	return rec
}

func TestChannelStoreChannelCRUDScopeAndConflicts(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "alice")
	insertChannelTestWorkspaceMember(t, "ws1", "alice", "owner")
	insertChannelTestWorkspaceMember(t, "ws1", "bob", "member")
	insertChannelTestWorkspaceMember(t, "ws2", "alice", "owner")
	insertAgent(t, "agt_personal", "alice", nil, "private")
	insertAgent(t, "agt_personal2", "alice", nil, "private")
	insertProject(t, "prj_personal", "alice", nil)

	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	ctx := testContext(t)

	ch, err := alice.Create(ctx, store.CreateChannelInput{
		ID:         "chn_explicit",
		ProjectID:  strRef("prj_personal"),
		Title:      "  General  ",
		Visibility: strRef("public"),
		Metadata:   map[string]any{"topic": "ops"},
		Config:     map[string]any{"wake": map[string]any{"mode": "auto"}},
		Avatar:     strRef("https://example.test/avatar.png"),
	})
	if err != nil {
		t.Fatalf("Create channel: %v", err)
	}
	if ch.ID != "chn_explicit" || ch.Title != "General" || ch.Status != "active" ||
		ch.Visibility != "public" || ch.Sequence != 0 || ch.Version != 0 ||
		ch.UserID == nil || *ch.UserID != "alice" || ch.WorkspaceID != nil ||
		ch.ProjectID == nil || *ch.ProjectID != "prj_personal" || ch.DeletedAt != nil || ch.IsDeleted != nil {
		t.Fatalf("unexpected created channel: %#v", ch)
	}
	if ch.Metadata["topic"] != "ops" || ch.Config == nil || ch.Avatar == nil {
		t.Fatalf("metadata/config/avatar not persisted: %#v", ch)
	}
	members, err := alice.QueryMembers(ctx, store.QueryChannelMembersParams{ChannelID: ch.ID})
	if err != nil {
		t.Fatalf("QueryMembers owner: %v", err)
	}
	if members.Total != 1 || len(members.Items) != 1 {
		t.Fatalf("owner member count = %d/%d", members.Total, len(members.Items))
	}
	owner := members.Items[0]
	if owner.ActorType != "user" || owner.UserID == nil || *owner.UserID != "alice" ||
		owner.Role == nil || *owner.Role != "owner" || owner.Status != "active" {
		t.Fatalf("unexpected owner member: %#v", owner)
	}

	// Name generation + defaults.
	generated, err := alice.Create(ctx, store.CreateChannelInput{Title: "Generated"})
	if err != nil {
		t.Fatalf("Create generated channel: %v", err)
	}
	if !strings.HasPrefix(generated.ID, "chn_") || generated.Visibility != "private" || generated.Status != "active" {
		t.Fatalf("unexpected generated channel: %#v", generated)
	}
	if _, err := alice.Create(ctx, store.CreateChannelInput{Title: ""}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("empty title error = %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateChannelInput{Title: "x", Visibility: strRef("secret")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility error = %v", err)
	}
	if _, err := alice.Create(ctx, store.CreateChannelInput{Title: "x", Status: strRef("deleted")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid status error = %v", err)
	}

	// Direct channels must be private and reference an in-scope agent.
	if _, err := alice.Create(ctx, store.CreateChannelInput{
		Title: "direct-public", AgentID: strRef("agt_personal"), Visibility: strRef("public"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("public direct channel error = %v", err)
	}
	direct, err := alice.Create(ctx, store.CreateChannelInput{
		Title: "Direct", AgentID: strRef("agt_personal"), Visibility: strRef("private"), PeerUserID: strRef("bob"),
	})
	if err != nil {
		t.Fatalf("Create direct channel: %v", err)
	}
	if direct.AgentID == nil || *direct.AgentID != "agt_personal" || direct.PeerUserID == nil || *direct.PeerUserID != "bob" {
		t.Fatalf("direct channel fields: %#v", direct)
	}
	_, err = alice.Create(ctx, store.CreateChannelInput{Title: "Direct dup", AgentID: strRef("agt_personal")})
	requireChannelError(t, err, store.ErrChannelDirectConflict)
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("direct conflict should wrap ErrConflict: %v", err)
	}
	_, err = alice.Create(ctx, store.CreateChannelInput{Title: "dup id", ID: ch.ID})
	requireChannelError(t, err, store.ErrChannelIDConflict)

	pair1, err := alice.Create(ctx, store.CreateChannelInput{Title: "Pair", AgentPairKey: strRef("agt_a:agt_b")})
	if err != nil {
		t.Fatalf("Create pair channel: %v", err)
	}
	if pair1.AgentPairKey == nil || *pair1.AgentPairKey != "agt_a:agt_b" {
		t.Fatalf("pair key: %#v", pair1)
	}
	_, err = alice.Create(ctx, store.CreateChannelInput{Title: "Pair dup", AgentPairKey: strRef("agt_a:agt_b")})
	requireChannelError(t, err, store.ErrChannelAgentPairConflict)

	_, err = alice.Create(ctx, store.CreateChannelInput{Title: "missing agent", AgentID: strRef("agt_missing")})
	requireChannelError(t, err, store.ErrReferenceViolation)
	_, err = alice.Create(ctx, store.CreateChannelInput{Title: "missing project", ProjectID: strRef("prj_missing")})
	requireChannelError(t, err, store.ErrReferenceViolation)
	_, err = alice.Create(ctx, store.CreateChannelInput{Title: "missing peer", PeerUserID: strRef("nobody")})
	requireChannelError(t, err, store.ErrReferenceViolation)

	// Non-member isolation.
	if found, err := bob.FindByID(ctx, ch.ID); err != nil || found != nil {
		t.Fatalf("bob FindByID = %#v, %v", found, err)
	}
	if updated, err := bob.Update(ctx, ch.ID, store.ChannelUpdate{Title: store.SetOptional("hacked")}); err != nil || updated != nil {
		t.Fatalf("bob Update = %#v, %v", updated, err)
	}
	if deleted, err := bob.SoftDelete(ctx, ch.ID); err != nil || deleted != 0 {
		t.Fatalf("bob SoftDelete = %d, %v", deleted, err)
	}
	_, err = bob.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("carol"), Role: strRef("member"),
	})
	requireChannelError(t, err, store.ErrChannelNotFound)

	// Add bob as member; duplicate active membership conflicts.
	bobMember, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("bob"), Role: strRef("member"),
		Description: "co-owner",
	})
	if err != nil {
		t.Fatalf("AddMember bob: %v", err)
	}
	if bobMember.ID == "" || bobMember.Status != "active" || bobMember.Role == nil || *bobMember.Role != "member" || bobMember.Version <= 0 {
		t.Fatalf("unexpected bob member: %#v", bobMember)
	}
	_, err = alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("bob"), Role: strRef("admin"),
	})
	requireChannelError(t, err, store.ErrChannelMemberUserConflict)
	if found, err := bob.FindByID(ctx, ch.ID); err != nil || found == nil {
		t.Fatalf("bob FindByID after add = %#v, %v", found, err)
	}
	if found, err := bob.FindMember(ctx, ch.ID, bobMember.ID); err != nil || found == nil {
		t.Fatalf("bob FindMember = %#v, %v", found, err)
	}
	if found, err := bob.FindMember(ctx, ch.ID, "not-a-uuid"); err != nil || found != nil {
		t.Fatalf("FindMember junk = %#v, %v", found, err)
	}

	// Member cannot update channel or grant roles, but may edit personal fields.
	_, err = bob.Update(ctx, ch.ID, store.ChannelUpdate{Title: store.SetOptional("Hacked")})
	requireChannelError(t, err, store.ErrChannelForbidden)
	updatedBob, err := bob.UpdateMember(ctx, ch.ID, bobMember.ID, store.ChannelMemberUpdate{
		Nickname:         store.SetOptional(strRef("Bobby")),
		Remark:           store.SetOptional(strRef("Ops")),
		Pinned:           store.SetOptional(true),
		Hidden:           store.SetOptional(true),
		LastReadSequence: store.SetOptional(intRef(3)),
		Metadata:         store.SetOptional(map[string]any{"notificationsMuted": true}),
	})
	if err != nil {
		t.Fatalf("bob UpdateMember self: %v", err)
	}
	if updatedBob.Nickname == nil || *updatedBob.Nickname != "Bobby" || updatedBob.Remark == nil ||
		!updatedBob.Pinned || !updatedBob.Hidden || updatedBob.LastReadSequence == nil ||
		*updatedBob.LastReadSequence != 3 || updatedBob.Metadata["notificationsMuted"] != true {
		t.Fatalf("unexpected self-updated member: %#v", updatedBob)
	}
	_, err = bob.UpdateMember(ctx, ch.ID, bobMember.ID, store.ChannelMemberUpdate{
		Role: store.SetOptional(strRef("admin")),
	})
	requireChannelError(t, err, store.ErrChannelForbidden)

	// Owner promotes bob to admin; admin can update channel and add members,
	// but cannot grant owner.
	adminBob, err := alice.UpdateMember(ctx, ch.ID, bobMember.ID, store.ChannelMemberUpdate{
		Role: store.SetOptional(strRef("admin")),
	})
	if err != nil || adminBob.Role == nil || *adminBob.Role != "admin" {
		t.Fatalf("promote bob: %#v, %v", adminBob, err)
	}
	renamed, err := bob.Update(ctx, ch.ID, store.ChannelUpdate{
		Title:    store.SetOptional("Renamed"),
		Avatar:   store.ClearOptional[*string](),
		Metadata: store.ClearOptional[map[string]any](),
	})
	if err != nil {
		t.Fatalf("admin update channel: %v", err)
	}
	if renamed.Title != "Renamed" || renamed.Avatar != nil || renamed.Metadata != nil || renamed.Version <= ch.Version {
		t.Fatalf("unexpected renamed channel: %#v", renamed)
	}
	if _, err := bob.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("carol"), Role: strRef("member"),
	}); err != nil {
		t.Fatalf("admin add carol: %v", err)
	}
	_, err = bob.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("carol"), Role: strRef("owner"),
	})
	requireChannelError(t, err, store.ErrChannelForbidden)

	// Re-add reactivates a non-active member in place.
	removed, err := bob.RemoveMember(ctx, ch.ID, "does-not-exist")
	if err != nil || removed != 0 {
		t.Fatalf("remove missing member = %d, %v", removed, err)
	}
	carolMembers, err := alice.QueryMembers(ctx, store.QueryChannelMembersParams{
		ChannelID: ch.ID, ActorType: strRef("user"), Role: strRef("member"), Status: strRef("active"),
	})
	if err != nil || carolMembers.Total != 1 {
		t.Fatalf("filter members: %#v, %v", carolMembers, err)
	}
	carolID := carolMembers.Items[0].ID
	if n, err := bob.RemoveMember(ctx, ch.ID, carolID); err != nil || n != 1 {
		t.Fatalf("remove carol = %d, %v", n, err)
	}
	if found, err := bob.FindMember(ctx, ch.ID, carolID); err != nil || found == nil || found.Status != "removed" {
		t.Fatalf("carol after removal = %#v, %v", found, err)
	}
	if n, err := bob.RemoveMember(ctx, ch.ID, carolID); err != nil || n != 0 {
		t.Fatalf("remove carol twice = %d, %v", n, err)
	}
	reactivated, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("carol"), Role: strRef("member"),
	})
	if err != nil {
		t.Fatalf("reactivate carol: %v", err)
	}
	if reactivated.ID != carolID || reactivated.Status != "active" {
		t.Fatalf("reactivated member = %#v", reactivated)
	}

	// Query filters and pagination.
	all, err := alice.Query(ctx, store.QueryChannelsParams{})
	if err != nil {
		t.Fatalf("Query channels: %v", err)
	}
	if all.Total < 4 {
		t.Fatalf("Query total = %d", all.Total)
	}
	public, err := alice.Query(ctx, store.QueryChannelsParams{Visibility: strRef("public")})
	if err != nil || public.Total != 1 || public.Items[0].ID != ch.ID {
		t.Fatalf("Query visibility = %#v, %v", public, err)
	}
	withProject, err := alice.Query(ctx, store.QueryChannelsParams{ProjectID: strRef("prj_personal")})
	if err != nil || withProject.Total != 1 {
		t.Fatalf("Query project = %#v, %v", withProject, err)
	}
	directOnly, err := alice.Query(ctx, store.QueryChannelsParams{AgentID: strRef("agt_personal")})
	if err != nil || directOnly.Total != 1 || directOnly.Items[0].ID != direct.ID {
		t.Fatalf("Query agent = %#v, %v", directOnly, err)
	}
	owned, err := alice.Query(ctx, store.QueryChannelsParams{MemberRole: strRef("owner")})
	if err != nil || owned.Total != all.Total {
		t.Fatalf("Query owner role = %#v, %v", owned, err)
	}
	page, err := alice.Query(ctx, store.QueryChannelsParams{Current: 1, PageSize: 2})
	if err != nil || len(page.Items) != 2 || page.Total != all.Total {
		t.Fatalf("Query page = %#v, %v", page, err)
	}
	if _, err := alice.Query(ctx, store.QueryChannelsParams{Current: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative current error = %v", err)
	}

	// Direct constraint is validated on update too.
	if _, err := alice.Update(ctx, generated.ID, store.ChannelUpdate{
		Visibility: store.SetOptional("public"),
	}); err != nil {
		t.Fatalf("make generated public: %v", err)
	}
	if _, err := alice.Update(ctx, generated.ID, store.ChannelUpdate{
		AgentID: store.SetOptional(strRef("agt_personal2")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("update direct public error = %v", err)
	}
	if _, err := alice.Update(ctx, generated.ID, store.ChannelUpdate{
		AgentID:    store.SetOptional(strRef("agt_personal2")),
		Visibility: store.SetOptional("private"),
	}); err != nil {
		t.Fatalf("update direct private: %v", err)
	}

	// Soft delete / restore / owner guard.
	if _, err := bob.SoftDelete(ctx, ch.ID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("admin soft delete error = %v", err)
	}
	if n, err := alice.SoftDelete(ctx, ch.ID); err != nil || n != 1 {
		t.Fatalf("owner soft delete = %d, %v", n, err)
	}
	if found, err := alice.FindByID(ctx, ch.ID); err != nil || found != nil {
		t.Fatalf("soft-deleted FindByID = %#v, %v", found, err)
	}
	if n, err := alice.SoftDelete(ctx, ch.ID); err != nil || n != 0 {
		t.Fatalf("soft delete twice = %d, %v", n, err)
	}
	if _, err := bob.Restore(ctx, ch.ID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("admin restore error = %v", err)
	}
	restored, err := alice.Restore(ctx, ch.ID)
	if err != nil || restored == nil || restored.SoftDeleted() || restored.DeletedAt != nil {
		t.Fatalf("restore = %#v, %v", restored, err)
	}
	liveAgain, err := alice.Restore(ctx, ch.ID)
	if err != nil || liveAgain == nil || liveAgain.Version != restored.Version {
		t.Fatalf("restore live no-op = %#v, %v", liveAgain, err)
	}

	// Workspace boundary isolation.
	wsAlice := newChannelStoreFor("alice", strRef("ws1"))
	wsBob := newChannelStoreFor("bob", strRef("ws1"))
	wsAlice2 := newChannelStoreFor("alice", strRef("ws2"))
	wsChannel := mustCreateChannel(t, wsAlice, "Workspace")
	if wsChannel.WorkspaceID == nil || *wsChannel.WorkspaceID != "ws1" {
		t.Fatalf("workspace channel: %#v", wsChannel)
	}
	if found, err := alice.FindByID(ctx, wsChannel.ID); err != nil || found != nil {
		t.Fatalf("personal store reads ws channel: %#v, %v", found, err)
	}
	if found, err := wsAlice2.FindByID(ctx, wsChannel.ID); err != nil || found != nil {
		t.Fatalf("other ws store reads ws channel: %#v, %v", found, err)
	}
	if found, err := wsBob.FindByID(ctx, wsChannel.ID); err != nil || found != nil {
		t.Fatalf("non-member ws user reads ws channel: %#v, %v", found, err)
	}
	if _, err := wsAlice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: wsChannel.ID, ActorType: "user", UserID: strRef("bob"), Role: strRef("member"),
	}); err != nil {
		t.Fatalf("ws add bob: %v", err)
	}
	if found, err := wsBob.FindByID(ctx, wsChannel.ID); err != nil || found == nil {
		t.Fatalf("ws bob read = %#v, %v", found, err)
	}
	if found, err := bob.FindByID(ctx, wsChannel.ID); err != nil || found != nil {
		t.Fatalf("personal bob reads ws channel: %#v, %v", found, err)
	}
	wsList, err := wsAlice.Query(ctx, store.QueryChannelsParams{})
	if err != nil || wsList.Total != 1 || wsList.Items[0].ID != wsChannel.ID {
		t.Fatalf("ws query = %#v, %v", wsList, err)
	}
}

func TestChannelStoreMemberGuardsAndAgentMembers(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertAgent(t, "agt_team", "carol", nil, "private")

	alice := newChannelStoreFor("alice", nil)
	bob := newChannelStoreFor("bob", nil)
	ctx := testContext(t)
	ch := mustCreateChannel(t, alice, "Guards")
	ownerMember, err := alice.QueryMembers(ctx, store.QueryChannelMembersParams{ChannelID: ch.ID})
	if err != nil || len(ownerMember.Items) != 1 {
		t.Fatalf("owner query = %#v, %v", ownerMember, err)
	}
	ownerID := ownerMember.Items[0].ID

	// Last active owner cannot leave or be demoted/removed.
	if _, err := alice.RemoveMember(ctx, ch.ID, ownerID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("last owner remove error = %v", err)
	}
	if _, err := alice.UpdateMember(ctx, ch.ID, ownerID, store.ChannelMemberUpdate{
		Status: store.SetOptional("left"),
	}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("last owner status error = %v", err)
	}
	if _, err := alice.UpdateMember(ctx, ch.ID, ownerID, store.ChannelMemberUpdate{
		Role: store.SetOptional[*string](nil),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("user clear role error = %v", err)
	}

	bobMember, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("bob"), Role: strRef("admin"),
	})
	if err != nil {
		t.Fatalf("add bob admin: %v", err)
	}
	if _, err := bob.RemoveMember(ctx, ch.ID, ownerID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("admin remove owner error = %v", err)
	}
	if _, err := bob.UpdateMember(ctx, ch.ID, ownerID, store.ChannelMemberUpdate{
		Nickname: store.SetOptional(strRef("boss")),
	}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("admin touch owner error = %v", err)
	}
	if _, err := bob.UpdateMember(ctx, ch.ID, ownerID, store.ChannelMemberUpdate{
		Role: store.SetOptional(strRef("member")),
	}); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("admin demote owner error = %v", err)
	}

	// Promote carol to owner; then owner alice may leave.
	carolOwner, err := alice.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("carol"), Role: strRef("owner"),
	})
	if err != nil || carolOwner.Role == nil || *carolOwner.Role != "owner" {
		t.Fatalf("add carol owner = %#v, %v", carolOwner, err)
	}
	// Admin (bob) cannot remove another admin? Promote carol? Already owner.
	// Admin cannot remove owner carol either.
	if _, err := bob.RemoveMember(ctx, ch.ID, carolOwner.ID); !errors.Is(err, store.ErrChannelForbidden) {
		t.Fatalf("admin remove owner2 error = %v", err)
	}
	if n, err := alice.RemoveMember(ctx, ch.ID, ownerID); err != nil || n != 1 {
		t.Fatalf("owner alice leave = %d, %v", n, err)
	}
	if found, err := alice.FindByID(ctx, ch.ID); err != nil || found != nil {
		t.Fatalf("left owner still reads channel: %#v, %v", found, err)
	}
	if found, err := bob.FindByID(ctx, ch.ID); err != nil || found == nil {
		t.Fatalf("bob still member: %#v, %v", found, err)
	}

	// Re-add alice as member, then remove bob as admin (carol remains owner).
	carolStore := newChannelStoreFor("carol", nil)
	if _, err := carolStore.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("alice"), Role: strRef("member"),
	}); err != nil {
		t.Fatalf("carol re-add alice: %v", err)
	}
	if n, err := bob.RemoveMember(ctx, ch.ID, bobMember.ID); err != nil || n != 1 {
		t.Fatalf("admin bob self leave = %d, %v", n, err)
	}
	if found, err := bob.FindByID(ctx, ch.ID); err != nil || found != nil {
		t.Fatalf("left admin still reads: %#v, %v", found, err)
	}

	// Agent member validation and lifecycle.
	if _, err := carolStore.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "agent", AgentID: strRef("agt_team"), Role: strRef("member"),
		Name: strRef("Bot"), Config: map[string]any{"muted": true},
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("agent with role error = %v", err)
	}
	if _, err := carolStore.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "agent", AgentID: strRef("agt_team"), Name: strRef("Bot"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("agent without config error = %v", err)
	}
	agentMember, err := carolStore.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "agent", AgentID: strRef("agt_team"), Name: strRef("Bot"),
		Description: "helper", Config: map[string]any{"deviceId": "dev1"},
	})
	if err != nil {
		t.Fatalf("add agent member: %v", err)
	}
	if agentMember.ActorType != "agent" || agentMember.AgentID == nil || *agentMember.AgentID != "agt_team" ||
		agentMember.Role != nil || agentMember.UserID != nil || agentMember.Config["deviceId"] != "dev1" {
		t.Fatalf("unexpected agent member: %#v", agentMember)
	}
	_, err = carolStore.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "agent", AgentID: strRef("agt_team"), Name: strRef("Bot"),
		Config: map[string]any{},
	})
	requireChannelError(t, err, store.ErrChannelMemberUserConflict)
	updatedAgent, err := carolStore.UpdateMember(ctx, ch.ID, agentMember.ID, store.ChannelMemberUpdate{
		Name:     store.SetOptional(strRef("Bot2")),
		Config:   store.SetOptional(map[string]any{"deviceId": "dev2"}),
		Nickname: store.SetOptional(strRef("ignored-for-agent")),
		Pinned:   store.SetOptional(true),
	})
	if err != nil {
		t.Fatalf("update agent member: %v", err)
	}
	if updatedAgent.Name == nil || *updatedAgent.Name != "Bot2" || updatedAgent.Config["deviceId"] != "dev2" {
		t.Fatalf("updated agent member: %#v", updatedAgent)
	}
	if _, err := carolStore.UpdateMember(ctx, ch.ID, agentMember.ID, store.ChannelMemberUpdate{
		Config: store.ClearOptional[map[string]any](),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("clear agent config error = %v", err)
	}
	if _, err := carolStore.UpdateMember(ctx, ch.ID, agentMember.ID, store.ChannelMemberUpdate{
		Role: store.SetOptional(strRef("member")),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("agent role error = %v", err)
	}

	// Description cannot be cleared through the store update type; metadata can.
	updated, err := carolStore.UpdateMember(ctx, ch.ID, agentMember.ID, store.ChannelMemberUpdate{
		Description:      store.SetOptional(""),
		Metadata:         store.SetOptional(map[string]any{"x": float64(1)}),
		SectionSort:      store.SetOptional(intRef(2)),
		PinnedAt:         store.SetOptional(timeRef()),
		LastReadSequence: store.ClearOptional[*int](),
	})
	if err != nil {
		t.Fatalf("update member misc: %v", err)
	}
	if updated.Description != "" || updated.Metadata["x"] != float64(1) || updated.SectionSort == nil ||
		*updated.SectionSort != 2 || updated.PinnedAt == nil || updated.LastReadSequence != nil {
		t.Fatalf("unexpected misc updated member: %#v", updated)
	}

	// Cross-scope target user must exist.
	if _, err := carolStore.AddMember(ctx, store.AddChannelMemberInput{
		ChannelID: ch.ID, ActorType: "user", UserID: strRef("nobody"), Role: strRef("member"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing user error = %v", err)
	}
}

func strRef(v string) *string { return &v }
func intRef(v int) *int       { return &v }
func timeRef() *time.Time {
	v := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return &v
}
