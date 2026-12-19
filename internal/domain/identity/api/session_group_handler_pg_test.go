package api_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
)

func insertChatGroupFixture(t *testing.T, id, userID, workspaceID, groupID, visibility string) {
	t.Helper()
	var workspaceArg, groupArg any
	if workspaceID != "" {
		workspaceArg = workspaceID
	}
	if groupID != "" {
		groupArg = groupID
	}
	execSQL(t, `INSERT INTO chat_groups (id, user_id, workspace_id, group_id, visibility)
		VALUES ($1, $2, $3, $4, $5)`, id, userID, workspaceArg, groupArg, visibility)
}

func TestSessionHandlerPGSessionGroupPersonalScope(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "u1")
	insertUser(t, "u2")
	ctx := sessionTestContext(t)
	server1 := startSessionServer(t, testDB, testActor(t, "u1", ""))
	server2 := startSessionServer(t, testDB, testActor(t, "u2", ""))

	// Default create: public visibility, NULL sort, personal workspace.
	g1Resp, err := server1.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name: "G1",
	}))
	if err != nil {
		t.Fatalf("CreateSessionGroup g1: %v", err)
	}
	g1 := g1Resp.Msg.GetGroup()
	if !strings.HasPrefix(g1.GetId(), "sg_") || g1.GetName() != "G1" ||
		g1.GetSort() != 0 || g1.Sort != nil ||
		g1.GetVisibility() != identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PUBLIC ||
		g1.GetUserId() != "u1" || g1.GetWorkspaceId() != "" {
		t.Fatalf("g1 = %+v", g1)
	}

	privateVisibility := identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE
	g2Resp, err := server1.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name:       "G2",
		Sort:       i32ptr(10),
		Visibility: &privateVisibility,
	}))
	if err != nil {
		t.Fatalf("CreateSessionGroup g2: %v", err)
	}
	g2 := g2Resp.Msg.GetGroup()
	if g2.GetSort() != 10 || g2.GetVisibility() != identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE {
		t.Fatalf("g2 = %+v", g2)
	}
	g3Resp, err := server1.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name: "G3",
		Sort: i32ptr(5),
	}))
	if err != nil {
		t.Fatalf("CreateSessionGroup g3: %v", err)
	}
	g4Resp, err := server1.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name: "G4",
		Sort: i32ptr(1),
	}))
	if err != nil {
		t.Fatalf("CreateSessionGroup g4: %v", err)
	}
	g3ID, g4ID := g3Resp.Msg.GetGroup().GetId(), g4Resp.Msg.GetGroup().GetId()

	// List ordering: sort ASC NULLS LAST, then created_at DESC.
	listResp, err := server1.client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
	if err != nil {
		t.Fatalf("GetSessionGroup: %v", err)
	}
	groups := listResp.Msg.GetGroups()
	if len(groups) != 4 {
		t.Fatalf("GetSessionGroup returned %d groups, want 4", len(groups))
	}
	wantOrder := []string{g4ID, g3ID, g2.GetId(), g1.GetId()}
	for i, want := range wantOrder {
		if groups[i].GetId() != want {
			t.Fatalf("group order[%d] = %s, want %s", i, groups[i].GetId(), want)
		}
	}

	// Find, missing and cross-user isolation.
	found, err := server1.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: g2.GetId()}))
	if err != nil || found.Msg.GetGroup().GetName() != "G2" || found.Msg.GetGroup().GetSort() != 10 {
		t.Fatalf("FindSessionGroup g2 = %+v err=%v", found, err)
	}
	requireCode(t, func() error {
		_, err := server1.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: "missing"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server2.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: g2.GetId()}))
		return err
	}(), connect.CodeNotFound)
	otherList, err := server2.client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
	if err != nil || len(otherList.Msg.GetGroups()) != 0 {
		t.Fatalf("cross-user group list = %+v err=%v", otherList, err)
	}

	// Update rename + sort, then clear sort to NULL.
	rename := "G1 renamed"
	updateResp, err := server1.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
		Id: g1.GetId(),
		Value: &identityv1.UpdateSessionGroupValue{
			Name: &rename,
			Sort: &identityv1.NullableInt32{Value: i32ptr(2)},
		},
	}))
	if err != nil || updateResp.Msg.GetUpdated() != 1 {
		t.Fatalf("UpdateSessionGroup g1 = %+v err=%v", updateResp, err)
	}
	found, err = server1.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: g1.GetId()}))
	if err != nil || found.Msg.GetGroup().GetName() != "G1 renamed" ||
		found.Msg.GetGroup().Sort == nil || found.Msg.GetGroup().GetSort() != 2 {
		t.Fatalf("updated g1 = %+v err=%v", found, err)
	}
	clearResp, err := server1.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
		Id:    g1.GetId(),
		Value: &identityv1.UpdateSessionGroupValue{Sort: &identityv1.NullableInt32{}},
	}))
	if err != nil || clearResp.Msg.GetUpdated() != 1 {
		t.Fatalf("clear sort = %+v err=%v", clearResp, err)
	}
	found, err = server1.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: g1.GetId()}))
	if err != nil || found.Msg.GetGroup().Sort != nil {
		t.Fatalf("cleared sort = %+v err=%v", found, err)
	}
	requireCode(t, func() error {
		_, err := server1.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
			Id:    "missing",
			Value: &identityv1.UpdateSessionGroupValue{Name: &rename},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server2.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
			Id:    g2.GetId(),
			Value: &identityv1.UpdateSessionGroupValue{Name: &rename},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server2.client.RemoveSessionGroup(ctx, connect.NewRequest(&identityv1.RemoveSessionGroupRequest{Id: g2.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server2.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: g2.GetId()}))
		return err
	}(), connect.CodeNotFound)

	// UpdateOrder applies owned rows and silently ignores foreign ids.
	otherGroupResp, err := server2.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name: "Other",
		Sort: i32ptr(99),
	}))
	if err != nil {
		t.Fatalf("create other group: %v", err)
	}
	otherGroupID := otherGroupResp.Msg.GetGroup().GetId()
	orderResp, err := server1.client.UpdateSessionGroupOrder(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupOrderRequest{
		SortMap: []*identityv1.SessionGroupSortItem{
			{Id: g3ID, Sort: 1},
			{Id: g4ID, Sort: 2},
			{Id: g2.GetId(), Sort: 0},
			{Id: otherGroupID, Sort: 5},
		},
	}))
	if err != nil || orderResp == nil {
		t.Fatalf("UpdateSessionGroupOrder: %v", err)
	}
	ordered, err := server1.client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
	if err != nil || len(ordered.Msg.GetGroups()) != 4 {
		t.Fatalf("ordered list = %+v err=%v", ordered, err)
	}
	wantOrder = []string{g2.GetId(), g3ID, g4ID, g1.GetId()}
	for i, want := range wantOrder {
		if ordered.Msg.GetGroups()[i].GetId() != want {
			t.Fatalf("reordered[%d] = %s, want %s", i, ordered.Msg.GetGroups()[i].GetId(), want)
		}
	}
	otherFound, err := server2.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: otherGroupID}))
	if err != nil || otherFound.Msg.GetGroup().GetSort() != 99 {
		t.Fatalf("foreign group sort changed: %+v err=%v", otherFound, err)
	}

	// Soft-deleted rows are hidden and preserved by DeleteAll.
	execSQL(t, `INSERT INTO session_groups (id, name, user_id, is_deleted, deleted_at)
		VALUES ('sg_soft', 'Soft', 'u1', true, now())`)
	requireCode(t, func() error {
		_, err := server1.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: "sg_soft"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server1.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
			Id:    "sg_soft",
			Value: &identityv1.UpdateSessionGroupValue{Name: &rename},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server1.client.RemoveSessionGroup(ctx, connect.NewRequest(&identityv1.RemoveSessionGroupRequest{Id: "sg_soft"}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := server1.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: "sg_soft"}))
		return err
	}(), connect.CodeNotFound)

	removeResp, err := server1.client.RemoveSessionGroup(ctx, connect.NewRequest(&identityv1.RemoveSessionGroupRequest{Id: g4ID}))
	if err != nil || removeResp.Msg.GetDeleted() != 1 {
		t.Fatalf("RemoveSessionGroup g4 = %+v err=%v", removeResp, err)
	}
	requireCode(t, func() error {
		_, err := server1.client.RemoveSessionGroup(ctx, connect.NewRequest(&identityv1.RemoveSessionGroupRequest{Id: g4ID}))
		return err
	}(), connect.CodeNotFound)

	deleteAllResp, err := server1.client.DeleteAllSessionGroups(ctx, connect.NewRequest(&identityv1.DeleteAllSessionGroupsRequest{}))
	if err != nil || deleteAllResp.Msg.GetDeleted() != 3 {
		t.Fatalf("DeleteAllSessionGroups u1 = %+v err=%v", deleteAllResp, err)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM session_groups WHERE id = 'sg_soft'`); got != 1 {
		t.Fatalf("soft-deleted group must survive DeleteAll")
	}
	if got := countSessionRows(t, `SELECT count(*) FROM session_groups WHERE id = $1`, otherGroupID); got != 1 {
		t.Fatalf("other user's group survived DeleteAll wrong count: %d", got)
	}
	u2Delete, err := server2.client.DeleteAllSessionGroups(ctx, connect.NewRequest(&identityv1.DeleteAllSessionGroupsRequest{}))
	if err != nil || u2Delete.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteAllSessionGroups u2 = %+v err=%v", u2Delete, err)
	}
}

func TestSessionHandlerPGSessionGroupWorkspacePublishAndCleanup(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"owner", "member", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "owner")
	insertWorkspace(t, "ws2", "outsider")
	insertWorkspaceMember(t, "ws1", "owner", "owner", false)
	insertWorkspaceMember(t, "ws1", "member", "member", false)

	ctx := sessionTestContext(t)
	ownerWS := startSessionServer(t, testDB, testActor(t, "owner", "ws1"))
	memberWS := startSessionServer(t, testDB, testActor(t, "member", "ws1"))
	outsiderWS := startSessionServer(t, testDB, testActor(t, "outsider", "ws2"))
	ownerPersonal := startSessionServer(t, testDB, testActor(t, "owner", ""))

	// Shared public folder, owner-private folder and a legacy owner-visibility
	// row inserted directly.
	publicResp, err := ownerWS.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name: "Public",
		Sort: i32ptr(5),
	}))
	if err != nil {
		t.Fatalf("create public group: %v", err)
	}
	publicGroup := publicResp.Msg.GetGroup()
	if publicGroup.GetWorkspaceId() != "ws1" || publicGroup.GetUserId() != "owner" ||
		publicGroup.GetVisibility() != identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PUBLIC {
		t.Fatalf("public group = %+v", publicGroup)
	}
	privateVisibility := identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE
	privateResp, err := ownerWS.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name:       "Private",
		Sort:       i32ptr(10),
		Visibility: &privateVisibility,
	}))
	if err != nil {
		t.Fatalf("create private group: %v", err)
	}
	privateGroup := privateResp.Msg.GetGroup()
	if privateGroup.GetVisibility() != identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE {
		t.Fatalf("private group = %+v", privateGroup)
	}
	execSQL(t, `INSERT INTO session_groups (id, name, sort, user_id, workspace_id, visibility)
		VALUES ('sg_legacy_owner', 'Legacy', 20, 'owner', 'ws1', 'owner')`)

	memberList, err := memberWS.client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
	if err != nil || len(memberList.Msg.GetGroups()) != 1 ||
		memberList.Msg.GetGroups()[0].GetId() != publicGroup.GetId() {
		t.Fatalf("member group list = %+v err=%v", memberList, err)
	}
	ownerList, err := ownerWS.client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
	if err != nil || len(ownerList.Msg.GetGroups()) != 3 {
		t.Fatalf("owner group list = %+v err=%v", ownerList, err)
	}
	var legacyOwnerFound bool
	for _, group := range ownerList.Msg.GetGroups() {
		if group.GetId() == "sg_legacy_owner" {
			legacyOwnerFound = group.GetVisibility() == identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_OWNER
		}
	}
	if !legacyOwnerFound {
		t.Fatalf("legacy owner visibility not mapped: %+v", ownerList.Msg.GetGroups())
	}

	requireCode(t, func() error {
		_, err := memberWS.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: privateGroup.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := memberWS.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
			Id:    privateGroup.GetId(),
			Value: &identityv1.UpdateSessionGroupValue{Name: sptr("hijack")},
		}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := memberWS.client.RemoveSessionGroup(ctx, connect.NewRequest(&identityv1.RemoveSessionGroupRequest{Id: privateGroup.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := memberWS.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: privateGroup.GetId()}))
		return err
	}(), connect.CodeNotFound)
	// Members can rename/reorder shared public folders.
	memberRename := "Public renamed"
	sharedUpdate, err := memberWS.client.UpdateSessionGroup(ctx, connect.NewRequest(&identityv1.UpdateSessionGroupRequest{
		Id:    publicGroup.GetId(),
		Value: &identityv1.UpdateSessionGroupValue{Name: &memberRename},
	}))
	if err != nil || sharedUpdate.Msg.GetUpdated() != 1 {
		t.Fatalf("member update public = %+v err=%v", sharedUpdate, err)
	}

	// Cross-workspace isolation for groups and personal scope isolation.
	outsiderList, err := outsiderWS.client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
	if err != nil || len(outsiderList.Msg.GetGroups()) != 0 {
		t.Fatalf("cross-workspace group list = %+v err=%v", outsiderList, err)
	}
	requireCode(t, func() error {
		_, err := outsiderWS.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: publicGroup.GetId()}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := outsiderWS.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: privateGroup.GetId()}))
		return err
	}(), connect.CodeNotFound)
	if _, err := ownerPersonal.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{Name: "Personal"})); err != nil {
		t.Fatalf("create personal group: %v", err)
	}
	personalList, err := ownerPersonal.client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
	if err != nil || len(personalList.Msg.GetGroups()) != 1 {
		t.Fatalf("personal group list = %+v err=%v", personalList, err)
	}
	ownerWSListAfter, err := ownerWS.client.GetSessionGroup(ctx, connect.NewRequest(&identityv1.GetSessionGroupRequest{}))
	if err != nil || len(ownerWSListAfter.Msg.GetGroups()) != 3 {
		t.Fatalf("workspace group list should not include personal: %+v err=%v", ownerWSListAfter, err)
	}

	// Publish is one-way and refuses folders holding private children.
	guardedResp, err := ownerWS.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{
		Name:       "Guarded",
		Visibility: &privateVisibility,
	}))
	if err != nil {
		t.Fatalf("create guarded group: %v", err)
	}
	guardedID := guardedResp.Msg.GetGroup().GetId()
	execSQL(t, `INSERT INTO agents (id, user_id, workspace_id, visibility, slug, virtual, is_deleted, session_group_id)
		VALUES ('agt_priv_child', 'owner', 'ws1', 'private', NULL, false, NULL, $1)`, guardedID)
	requireCode(t, func() error {
		_, err := ownerWS.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: guardedID}))
		return err
	}(), connect.CodeFailedPrecondition)
	if found, err := ownerWS.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: guardedID})); err != nil ||
		found.Msg.GetGroup().GetVisibility() != identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PRIVATE {
		t.Fatalf("guarded group changed after refused publish: %+v err=%v", found, err)
	}
	execSQL(t, `DELETE FROM agents WHERE id = 'agt_priv_child'`)
	insertChatGroupFixture(t, "cg_priv_child", "owner", "ws1", guardedID, "private")
	requireCode(t, func() error {
		_, err := ownerWS.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: guardedID}))
		return err
	}(), connect.CodeFailedPrecondition)
	execSQL(t, `DELETE FROM chat_groups WHERE id = 'cg_priv_child'`)
	publishResp, err := ownerWS.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: guardedID}))
	if err != nil || publishResp.Msg.GetUpdated() != 1 {
		t.Fatalf("publish guarded = %+v err=%v", publishResp, err)
	}
	publishedGroup, err := ownerWS.client.FindSessionGroup(ctx, connect.NewRequest(&identityv1.FindSessionGroupRequest{Id: guardedID}))
	if err != nil || publishedGroup.Msg.GetGroup().GetVisibility() != identityv1.SessionGroupVisibility_SESSION_GROUP_VISIBILITY_PUBLIC {
		t.Fatalf("published group = %+v err=%v", publishedGroup, err)
	}
	republish, err := ownerWS.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: guardedID}))
	if err != nil || republish.Msg.GetUpdated() != 0 {
		t.Fatalf("republish = %+v err=%v", republish, err)
	}
	requireCode(t, func() error {
		_, err := ownerWS.client.PublishSessionGroupToWorkspace(ctx, connect.NewRequest(&identityv1.PublishSessionGroupToWorkspaceRequest{Id: "missing"}))
		return err
	}(), connect.CodeNotFound)

	// Deleting a group clears session/agent/chat-group references via FK
	// ON DELETE SET NULL.
	cleanupResp, err := ownerWS.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{Name: "Cleanup"}))
	if err != nil {
		t.Fatalf("create cleanup group: %v", err)
	}
	cleanupID := cleanupResp.Msg.GetGroup().GetId()
	if _, err := ownerWS.client.CreateSession(ctx, connect.NewRequest(&identityv1.CreateSessionRequest{
		Id:      sptr("ssn_cleanup"),
		Slug:    sptr("cleanup"),
		Type:    identityv1.SessionType_SESSION_TYPE_AGENT,
		Session: &identityv1.SessionCreateFields{GroupId: &cleanupID},
	})); err != nil {
		t.Fatalf("create linked session: %v", err)
	}
	execSQL(t, `UPDATE agents SET session_group_id = $1
		WHERE id = (SELECT agent_id FROM agents_to_sessions WHERE session_id = 'ssn_cleanup')`, cleanupID)
	insertChatGroupFixture(t, "cg_cleanup", "owner", "ws1", cleanupID, "public")
	removeCleanup, err := ownerWS.client.RemoveSessionGroup(ctx, connect.NewRequest(&identityv1.RemoveSessionGroupRequest{Id: cleanupID}))
	if err != nil || removeCleanup.Msg.GetDeleted() != 1 {
		t.Fatalf("RemoveSessionGroup cleanup = %+v err=%v", removeCleanup, err)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM sessions WHERE id = 'ssn_cleanup' AND group_id IS NULL`); got != 1 {
		t.Fatalf("sessions.group_id not cleared by FK")
	}
	if got := countSessionRows(t, `SELECT count(*) FROM agents WHERE session_group_id IS NULL AND id IN (SELECT agent_id FROM agents_to_sessions WHERE session_id = 'ssn_cleanup')`); got != 1 {
		t.Fatalf("agents.session_group_id not cleared by FK")
	}
	if got := countSessionRows(t, `SELECT count(*) FROM chat_groups WHERE id = 'cg_cleanup' AND group_id IS NULL`); got != 1 {
		t.Fatalf("chat_groups.group_id not cleared by FK")
	}

	// DeleteAll is scoped, preserves soft-deleted rows and leaves other
	// workspace/personal rows intact.
	execSQL(t, `INSERT INTO session_groups (id, name, user_id, workspace_id, is_deleted, deleted_at)
		VALUES ('sg_ws_soft', 'Soft', 'owner', 'ws1', true, now())`)
	outsiderGroup, err := outsiderWS.client.CreateSessionGroup(ctx, connect.NewRequest(&identityv1.CreateSessionGroupRequest{Name: "Other WS"}))
	if err != nil {
		t.Fatalf("create outsider group: %v", err)
	}
	beforeDeleteAll := countSessionRows(t, `SELECT count(*) FROM session_groups WHERE workspace_id = 'ws1' AND is_deleted IS NOT TRUE`)
	deleteAllResp, err := ownerWS.client.DeleteAllSessionGroups(ctx, connect.NewRequest(&identityv1.DeleteAllSessionGroupsRequest{}))
	if err != nil || int(deleteAllResp.Msg.GetDeleted()) != beforeDeleteAll {
		t.Fatalf("DeleteAllSessionGroups = %+v want %d err=%v", deleteAllResp, beforeDeleteAll, err)
	}
	if got := countSessionRows(t, `SELECT count(*) FROM session_groups WHERE id = 'sg_ws_soft'`); got != 1 {
		t.Fatalf("soft-deleted workspace group must survive DeleteAll")
	}
	if got := countSessionRows(t, `SELECT count(*) FROM session_groups WHERE id = $1`, outsiderGroup.Msg.GetGroup().GetId()); got != 1 {
		t.Fatalf("other workspace group must survive DeleteAll")
	}
	if got := countSessionRows(t, `SELECT count(*) FROM session_groups WHERE workspace_id IS NULL AND user_id = 'owner'`); got != 1 {
		t.Fatalf("personal group must survive workspace DeleteAll")
	}
}
