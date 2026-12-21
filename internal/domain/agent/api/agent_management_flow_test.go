package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentHandlerCreateAgentOnly(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "dave", "outsider"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	ctx := testContext(t)
	alicePersonal := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""))
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne))
	dave := startAgentServer(t, pgtest.DB, testActor(t, "dave", wsOne))
	outsider := startAgentServer(t, pgtest.DB, testActor(t, "outsider", wsOne))

	// Personal scope: creates the row and group link; reserved slugs are stripped.
	insertGroup(t, "grp_personal", "alice", nil, "public")
	personalCreated, err := alicePersonal.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_personal",
		Config: &agentv1.CreateAgentRequest{
			Slug: strPtr("inbox"), Title: strPtr("Only Personal"),
		},
	}))
	if err != nil {
		t.Fatalf("personal CreateAgentOnly: %v", err)
	}
	personalAgent := personalCreated.Msg.GetAgent()
	if personalAgent.GetSlug() == "" || personalAgent.GetSlug() == "inbox" ||
		personalAgent.GetWorkspaceId() != "" {
		t.Fatalf("personal created agent = %#v", personalAgent)
	}
	if got := countRows(t, `SELECT count(*) FROM chat_groups_agents
		WHERE chat_group_id = 'grp_personal' AND agent_id = $1
			AND role = 'assistant' AND "order" = 0 AND workspace_id IS NULL`, personalAgent.GetId()); got != 1 {
		t.Fatalf("personal group link = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agents_to_sessions WHERE agent_id = $1`, personalAgent.GetId()); got != 0 {
		t.Fatalf("CreateAgentOnly created a session link: %d", got)
	}
	beforeAgents := countRows(t, `SELECT count(*) FROM agents`)
	_, err = alicePersonal.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_missing",
		Config:  &agentv1.CreateAgentRequest{Title: strPtr("Orphan")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	if after := countRows(t, `SELECT count(*) FROM agents`); after != beforeAgents {
		t.Fatalf("missing group left an orphan agent: before=%d after=%d", beforeAgents, after)
	}

	// Workspace scope: public creation writes the default agent permission.
	insertGroup(t, "grp_public", "alice", strPtr(wsOne), "public")
	insertGroup(t, "grp_private", "alice", strPtr(wsOne), "private")
	insertGroup(t, "grp_other_ws", "alice", strPtr(wsTwo), "public")
	wsCreated, err := alice.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_public",
		Config: &agentv1.CreateAgentRequest{
			Title:      strPtr("Workspace Only"),
			Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
		},
	}))
	if err != nil {
		t.Fatalf("workspace CreateAgentOnly: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND workspace_id = $2
			AND user_id IS NULL AND access_level = 'edit' AND created_by = 'alice'`,
		wsCreated.Msg.GetAgentId(), wsOne); got != 1 {
		t.Fatalf("workspace permission rows = %d", got)
	}
	// A member may add to a public group under the default edit access.
	bobCreated, err := bob.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_public",
		Config:  &agentv1.CreateAgentRequest{Title: strPtr("Bob Group Agent")},
	}))
	if err != nil {
		t.Fatalf("bob CreateAgentOnly: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND user_id IS NULL`, bobCreated.Msg.GetAgentId()); got != 1 {
		t.Fatalf("bob agent permission rows = %d", got)
	}
	// Private agents receive no workspace-wide permission row.
	_, err = bob.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_public",
		Config: &agentv1.CreateAgentRequest{
			Title:      strPtr("Bob Private"),
			Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
		},
	}))
	if err != nil {
		t.Fatalf("bob private CreateAgentOnly: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id IN (
			SELECT agent_id FROM chat_groups_agents
			WHERE chat_group_id = 'grp_public'
		) AND user_id IS NULL
		AND resource_id <> $1 AND resource_id <> $2`, wsCreated.Msg.GetAgentId(), bobCreated.Msg.GetAgentId()); got != 0 {
		t.Fatalf("private group agent got a permission row: %d", got)
	}

	// Permission and scope failures.
	_, err = dave.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_public",
		Config:  &agentv1.CreateAgentRequest{Title: strPtr("Viewer")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = outsider.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_public",
		Config:  &agentv1.CreateAgentRequest{Title: strPtr("Outsider")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = bob.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_private",
		Config:  &agentv1.CreateAgentRequest{Title: strPtr("Hidden Group")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = alice.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_other_ws",
		Config:  &agentv1.CreateAgentRequest{Title: strPtr("Other Workspace")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.CreateAgentOnly(ctx, connect.NewRequest(&agentv1.CreateAgentOnlyRequest{
		GroupId: "grp_missing",
		Config:  &agentv1.CreateAgentRequest{Title: strPtr("Missing")},
	}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestAgentHandlerRankDeleteAndGroupImpact(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "erin", "dave", "outsider"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "erin", "admin")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	execSQL(t, `UPDATE workspaces SET primary_owner_id = 'alice' WHERE id = $1`, wsOne)
	ctx := testContext(t)
	alicePersonal := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""))
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne))
	erin := startAgentServer(t, pgtest.DB, testActor(t, "erin", wsOne))
	dave := startAgentServer(t, pgtest.DB, testActor(t, "dave", wsOne))
	outsider := startAgentServer(t, pgtest.DB, testActor(t, "outsider", wsOne))
	aliceOther := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsTwo))

	// Rank: counts non-visitor live topics; inbox gets default identity.
	insertRawAgent(t, "agt_a1", "alice", strPtr(wsOne), "public", "a1", false)
	insertRawAgent(t, "agt_a2", "bob", strPtr(wsOne), "public", "a2", false)
	insertRawAgent(t, "agt_priv", "alice", strPtr(wsOne), "private", "priv", false)
	insertRawAgent(t, "agt_virtual", "alice", strPtr(wsOne), "public", "virtual", true)
	insertRawAgent(t, "agt_inbox", "alice", strPtr(wsOne), "public", "inbox", true)
	execSQL(t, `UPDATE agents SET title = NULL, avatar = NULL WHERE id = 'agt_inbox'`)
	insertTopic(t, "rank_a1_1", "alice", strPtr(wsOne), strPtr("agt_a1"), strPtr("public"))
	insertTopic(t, "rank_a1_2", "alice", strPtr(wsOne), strPtr("agt_a1"), strPtr("public"))
	execSQL(t, `INSERT INTO topics (id, user_id, agent_id, workspace_id, visibility, sender_id)
		VALUES ('rank_a1_visitor', 'alice', 'agt_a1', $1, 'public', 'bob')`, wsOne)
	insertTopic(t, "rank_a2_1", "bob", strPtr(wsOne), strPtr("agt_a2"), strPtr("public"))
	insertTopic(t, "rank_priv_1", "alice", strPtr(wsOne), strPtr("agt_priv"), strPtr("private"))
	insertTopic(t, "rank_inbox_1", "alice", strPtr(wsOne), strPtr("agt_inbox"), strPtr("public"))
	insertTopic(t, "rank_virtual_1", "alice", strPtr(wsOne), strPtr("agt_virtual"), strPtr("public"))

	ranked, err := bob.client.RankAgents(ctx, connect.NewRequest(&agentv1.RankAgentsRequest{}))
	if err != nil {
		t.Fatalf("RankAgents: %v", err)
	}
	if len(ranked.Msg.GetItems()) != 3 {
		t.Fatalf("ranked items = %#v", ranked.Msg.GetItems())
	}
	if ranked.Msg.GetItems()[0].GetId() != "agt_a1" || ranked.Msg.GetItems()[0].GetCount() != 2 {
		t.Fatalf("ranked[0] = %#v", ranked.Msg.GetItems()[0])
	}
	foundInbox := false
	for _, item := range ranked.Msg.GetItems() {
		if item.GetId() == "agt_priv" || item.GetId() == "agt_virtual" {
			t.Fatalf("rank leaked hidden/virtual agent %s", item.GetId())
		}
		if item.GetId() == "agt_inbox" {
			foundInbox = true
			if item.GetTitle() != "Lobe AI" || item.GetAvatar() != "/avatars/lobe-ai.png" {
				t.Fatalf("inbox ranking identity = %#v", item)
			}
		}
	}
	if !foundInbox {
		t.Fatal("inbox missing from ranking")
	}
	zero, err := bob.client.RankAgents(ctx, connect.NewRequest(&agentv1.RankAgentsRequest{Limit: int32Ptr(0)}))
	if err != nil || len(zero.Msg.GetItems()) != 0 {
		t.Fatalf("zero-limit rank = %v, %v", zero, err)
	}
	_, err = bob.client.RankAgents(ctx, connect.NewRequest(&agentv1.RankAgentsRequest{Limit: int32Ptr(51)}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = bob.client.RankAgents(ctx, connect.NewRequest(&agentv1.RankAgentsRequest{Limit: int32Ptr(-1)}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Personal deletion impact always reports zero foreign content.
	personalImpact, err := alicePersonal.client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
		AgentId: "any-id",
	}))
	if err != nil || personalImpact.Msg.GetCreatedByOther() ||
		personalImpact.Msg.GetForeignTopicCount() != 0 || personalImpact.Msg.GetHasForeignContent() {
		t.Fatalf("personal delete impact = %v, %v", personalImpact, err)
	}

	// Workspace delete impact: creator sees the foreign content count; the
	// owner sees another member's agent with creator metadata; admin override
	// works; plain members and viewers are denied.
	execSQL(t, `INSERT INTO topics (id, user_id, agent_id, workspace_id, title, visibility)
		VALUES ('impact_foreign', 'bob', 'agt_a1', $1, 'Foreign', 'public')`, wsOne)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, workspace_id, topic_id)
		VALUES ('impact_msg', 'user', 'hello', 'bob', $1, 'impact_foreign')`, wsOne)
	aliceImpact, err := alice.client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
		AgentId: "agt_a1",
	}))
	if err != nil {
		t.Fatalf("alice delete impact: %v", err)
	}
	if aliceImpact.Msg.GetCreatedByOther() || aliceImpact.Msg.GetCreatorName() != "" ||
		aliceImpact.Msg.GetForeignTopicCount() != 1 || !aliceImpact.Msg.GetHasForeignContent() {
		t.Fatalf("alice impact = %v", aliceImpact.Msg)
	}
	ownerImpact, err := alice.client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
		AgentId: "agt_a2",
	}))
	if err != nil {
		t.Fatalf("owner impact: %v", err)
	}
	if !ownerImpact.Msg.GetCreatedByOther() || ownerImpact.Msg.GetCreatorName() != "Full bob" {
		t.Fatalf("owner impact creator = %v", ownerImpact.Msg)
	}
	adminImpact, err := erin.client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
		AgentId: "agt_a1",
	}))
	if err != nil || !adminImpact.Msg.GetCreatedByOther() || adminImpact.Msg.GetCreatorName() != "Full alice" {
		t.Fatalf("admin impact = %v, %v", adminImpact, err)
	}
	_, err = bob.client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
		AgentId: "agt_a1",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = dave.client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
		AgentId: "agt_a1",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceOther.client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
		AgentId: "agt_a1",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsider.client.GetAgentDeleteImpact(ctx, connect.NewRequest(&agentv1.GetAgentDeleteImpactRequest{
		AgentId: "agt_a1",
	}))
	requireCode(t, err, connect.CodePermissionDenied)

	// Group membership impact mirrors the transfer guard.
	insertGroup(t, "impact_public", "alice", strPtr(wsOne), "public")
	insertGroup(t, "impact_owned", "alice", strPtr(wsOne), "private")
	insertGroup(t, "impact_hidden", "bob", strPtr(wsOne), "private")
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, role, workspace_id)
		VALUES ('impact_public', 'agt_a1', 'alice', 'participant', $1),
		       ('impact_owned', 'agt_a1', 'alice', 'supervisor', $1),
		       ('impact_hidden', 'agt_a2', 'bob', 'assistant', $1)`, wsOne)
	impact, err := bob.client.GetGroupMembershipImpact(ctx, connect.NewRequest(&agentv1.GetGroupMembershipImpactRequest{
		AgentIds: []string{"agt_a1", "agt_a2", "agt_priv", "missing"},
	}))
	if err != nil {
		t.Fatalf("GetGroupMembershipImpact: %v", err)
	}
	if len(impact.Msg.GetBlocked()) != 1 ||
		impact.Msg.GetBlocked()[0].GetAgentId() != "agt_a1" ||
		impact.Msg.GetBlocked()[0].GetGroupVisible() {
		t.Fatalf("blocked = %#v", impact.Msg.GetBlocked())
	}
	if len(impact.Msg.GetLeaving()) != 2 {
		t.Fatalf("leaving = %#v", impact.Msg.GetLeaving())
	}
	_, err = bob.client.GetGroupMembershipImpact(ctx, connect.NewRequest(&agentv1.GetGroupMembershipImpactRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	tooMany := make([]string, 101)
	for index := range tooMany {
		tooMany[index] = "agt"
	}
	_, err = bob.client.GetGroupMembershipImpact(ctx, connect.NewRequest(&agentv1.GetGroupMembershipImpactRequest{
		AgentIds: tooMany,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.client.GetGroupMembershipImpact(ctx, connect.NewRequest(&agentv1.GetGroupMembershipImpactRequest{
		AgentIds: []string{"agt_a1"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
}

func TestAgentHandlerQueryAgentsBoundToDevice(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "outsider")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	ctx := testContext(t)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne))
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne))
	outsider := startAgentServer(t, pgtest.DB, testActor(t, "outsider", wsOne))
	alicePersonal := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""))

	insertRawAgent(t, "agt_dev1", "alice", strPtr(wsOne), "public", "dev1", false)
	execSQL(t, `UPDATE agents SET agency_config = '{"boundDeviceId":"dev-1","executionTarget":"device"}'::jsonb WHERE id = 'agt_dev1'`)
	insertRawAgent(t, "agt_dev2", "alice", strPtr(wsOne), "public", "dev2", false)
	execSQL(t, `UPDATE agents SET agency_config = '{"boundDeviceId":"dev-2","executionTarget":"device"}'::jsonb WHERE id = 'agt_dev2'`)
	insertRawAgent(t, "agt_priv", "alice", strPtr(wsOne), "private", "priv", false)
	execSQL(t, `UPDATE agents SET agency_config = '{"boundDeviceId":"dev-1","executionTarget":"device"}'::jsonb WHERE id = 'agt_priv'`)
	insertRawAgent(t, "agt_inbox", "alice", strPtr(wsOne), "public", "inbox", true)
	execSQL(t, `UPDATE agents SET agency_config = '{"boundDeviceId":"dev-1","executionTarget":"device"}'::jsonb WHERE id = 'agt_inbox'`)
	insertRawAgent(t, "agt_personal", "alice", nil, "public", "personal-dev", false)
	execSQL(t, `UPDATE agents SET agency_config = '{"boundDeviceId":"dev-1","executionTarget":"device"}'::jsonb WHERE id = 'agt_personal'`)

	bound, err := bob.client.QueryAgentsBoundToDevice(ctx, connect.NewRequest(&agentv1.QueryAgentsBoundToDeviceRequest{
		DeviceId: "dev-1",
	}))
	if err != nil {
		t.Fatalf("QueryAgentsBoundToDevice: %v", err)
	}
	ids := map[string]bool{}
	for _, item := range bound.Msg.GetItems() {
		ids[item.GetId()] = true
		if item.GetId() == "agt_priv" || item.GetId() == "agt_personal" {
			t.Fatalf("unexpected bound agent %s", item.GetId())
		}
	}
	if len(ids) != 2 || !ids["agt_dev1"] || !ids["agt_inbox"] {
		t.Fatalf("bound ids = %#v", ids)
	}
	extra, err := bob.client.QueryAgentsBoundToDevice(ctx, connect.NewRequest(&agentv1.QueryAgentsBoundToDeviceRequest{
		DeviceId:      "dev-1",
		ExtraAgentIds: []string{"agt_dev2"},
	}))
	if err != nil || len(extra.Msg.GetItems()) != 3 {
		t.Fatalf("extra bound = %v, %v", extra, err)
	}
	ownPersonal, err := alicePersonal.client.QueryAgentsBoundToDevice(ctx, connect.NewRequest(&agentv1.QueryAgentsBoundToDeviceRequest{
		DeviceId: "dev-1",
	}))
	if err != nil || len(ownPersonal.Msg.GetItems()) != 1 ||
		ownPersonal.Msg.GetItems()[0].GetId() != "agt_personal" {
		t.Fatalf("personal bound = %v, %v", ownPersonal, err)
	}
	ownerWorkspace, err := alice.client.QueryAgentsBoundToDevice(ctx, connect.NewRequest(&agentv1.QueryAgentsBoundToDeviceRequest{
		DeviceId: "dev-1",
	}))
	if err != nil || len(ownerWorkspace.Msg.GetItems()) != 3 {
		t.Fatalf("alice workspace bound = %v, %v", ownerWorkspace, err)
	}
	_, err = bob.client.QueryAgentsBoundToDevice(ctx, connect.NewRequest(&agentv1.QueryAgentsBoundToDeviceRequest{}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = outsider.client.QueryAgentsBoundToDevice(ctx, connect.NewRequest(&agentv1.QueryAgentsBoundToDeviceRequest{
		DeviceId: "dev-1",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
}

func TestAgentHandlerVisibilitySyncsResourcePermissions(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	ctx := testContext(t)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne))

	created, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title:      strPtr("Visibility"),
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	}))
	if err != nil {
		t.Fatalf("create private: %v", err)
	}
	agentID := created.Msg.GetAgent().GetId()
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND workspace_id = $2`, agentID, wsOne); got != 0 {
		t.Fatalf("private agent permission rows = %d", got)
	}
	if _, err := alice.client.SetAgentVisibility(ctx, connect.NewRequest(&agentv1.SetAgentVisibilityRequest{
		AgentId:    agentID,
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
	})); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND workspace_id = $2
			AND user_id IS NULL AND access_level = 'edit'`, agentID, wsOne); got != 1 {
		t.Fatalf("published agent permission rows = %d", got)
	}
	if _, err := alice.client.SetAgentVisibility(ctx, connect.NewRequest(&agentv1.SetAgentVisibilityRequest{
		AgentId:    agentID,
		Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PRIVATE,
	})); err != nil {
		t.Fatalf("privatize: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND workspace_id = $2`, agentID, wsOne); got != 0 {
		t.Fatalf("privatized agent permission rows = %d", got)
	}
}

func TestAgentHandlerOwnershipTransferFlow(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave", "outsider"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	execSQL(t, `UPDATE workspaces SET primary_owner_id = 'alice' WHERE id = $1`, wsOne)

	current := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)
	clockFn := func() time.Time { return current }
	ctx := testContext(t)
	alice := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsOne), api.WithClock(clockFn))
	bob := startAgentServer(t, pgtest.DB, testActor(t, "bob", wsOne), api.WithClock(clockFn))
	carol := startAgentServer(t, pgtest.DB, testActor(t, "carol", wsOne), api.WithClock(clockFn))
	alicePersonal := startAgentServer(t, pgtest.DB, testActor(t, "alice", ""), api.WithClock(clockFn))
	aliceOther := startAgentServer(t, pgtest.DB, testActor(t, "alice", wsTwo), api.WithClock(clockFn))

	created, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Handover"), Visibility: agentv1.AgentVisibility_AGENT_VISIBILITY_PUBLIC,
		ClientId: strPtr("client-alice"),
	}))
	if err != nil {
		t.Fatalf("create handover agent: %v", err)
	}
	agentID := created.Msg.GetAgent().GetId()

	// Initiation validation.
	_, err = bob.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("carol"),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr(""),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("bob"), TargetWorkspaceId: wsTwo,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("alice"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("dave"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("outsider"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alicePersonal.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("bob"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	insertRawAgent(t, "agt_virtual", "alice", strPtr(wsOne), "public", "virtual", true)
	_, err = alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: "agt_virtual", TargetMemberId: strPtr("bob"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	insertRawAgent(t, "agt_private", "alice", strPtr(wsOne), "private", "private", false)
	_, err = bob.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: "agt_private", TargetMemberId: strPtr("carol"),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceOther.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("bob"),
	}))
	requireCode(t, err, connect.CodeNotFound)

	pending, err := alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("bob"),
	}))
	if err != nil {
		t.Fatalf("initiate handover: %v", err)
	}
	requestID := pending.Msg.GetRequestId()
	if requestID == "" || pending.Msg.GetRequestStatus() != "pending" || pending.Msg.GetAgent() != nil {
		t.Fatalf("pending transfer response = %#v", pending.Msg)
	}
	if got := queryString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, requestID); got != "pending" {
		t.Fatalf("request status = %q", got)
	}
	if got := queryString(t, `SELECT previous_owner_id FROM resource_transfer_requests WHERE id = $1`, requestID); got != "alice" {
		t.Fatalf("previous owner = %q", got)
	}
	_, err = alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: agentID, TargetMemberId: strPtr("bob"),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)

	// Only the recipient may accept; the handover keeps workspace permissions.
	_, err = carol.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: requestID,
	}))
	requireCode(t, err, connect.CodeNotFound)
	accepted, err := bob.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: requestID,
	}))
	if err != nil {
		t.Fatalf("accept handover: %v", err)
	}
	if accepted.Msg.GetAgent().GetUserId() != "bob" || accepted.Msg.GetAgent().ClientId != nil {
		t.Fatalf("accepted agent = %#v", accepted.Msg.GetAgent())
	}
	if accepted.Msg.GetRequestId() != requestID {
		t.Fatalf("accepted request id = %q", accepted.Msg.GetRequestId())
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = $1 AND workspace_id = $2`, agentID, wsOne); got != 1 {
		t.Fatalf("permission rows after same-workspace handover = %d", got)
	}
	_, err = bob.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: requestID,
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = bob.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: "not-a-uuid",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Stale owner cancels the pending request.
	staleAgent, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Stale"),
	}))
	if err != nil {
		t.Fatalf("create stale agent: %v", err)
	}
	staleReq, err := alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: staleAgent.Msg.GetAgent().GetId(), TargetMemberId: strPtr("bob"),
	}))
	if err != nil {
		t.Fatalf("stale request: %v", err)
	}
	execSQL(t, `UPDATE agents SET user_id = 'carol' WHERE id = $1`, staleAgent.Msg.GetAgent().GetId())
	_, err = bob.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: staleReq.Msg.GetRequestId(),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if got := queryString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, staleReq.Msg.GetRequestId()); got != "cancelled" {
		t.Fatalf("stale request status = %q", got)
	}

	// Expired requests fail and are stamped expired.
	expireAgent, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Expire"),
	}))
	if err != nil {
		t.Fatalf("create expire agent: %v", err)
	}
	expireReq, err := alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: expireAgent.Msg.GetAgent().GetId(), TargetMemberId: strPtr("bob"),
	}))
	if err != nil {
		t.Fatalf("expire request: %v", err)
	}
	current = current.Add(8 * 24 * time.Hour)
	_, err = bob.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: expireReq.Msg.GetRequestId(),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if got := queryString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, expireReq.Msg.GetRequestId()); got != "expired" {
		t.Fatalf("expired request status = %q", got)
	}

	// Share guard blocks acceptance without resolving the request.
	shareAgent, err := alice.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Shared"),
	}))
	if err != nil {
		t.Fatalf("create shared agent: %v", err)
	}
	execSQL(t, `INSERT INTO agent_shares (agent_id, visibility) VALUES ($1, 'link')`, shareAgent.Msg.GetAgent().GetId())
	shareReq, err := alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: shareAgent.Msg.GetAgent().GetId(), TargetMemberId: strPtr("bob"),
	}))
	if err != nil {
		t.Fatalf("share request: %v", err)
	}
	_, err = bob.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: shareReq.Msg.GetRequestId(),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if got := queryString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, shareReq.Msg.GetRequestId()); got != "pending" {
		t.Fatalf("guarded request status = %q", got)
	}

	// Primary owner reassignment is re-checked at accept time.
	bobAgent, err := bob.client.CreateAgent(ctx, connect.NewRequest(&agentv1.CreateAgentRequest{
		Title: strPtr("Bob Public"),
	}))
	if err != nil {
		t.Fatalf("create bob agent: %v", err)
	}
	reassignReq, err := alice.client.TransferAgent(ctx, connect.NewRequest(&agentv1.TransferAgentRequest{
		AgentId: bobAgent.Msg.GetAgent().GetId(), TargetMemberId: strPtr("carol"),
	}))
	if err != nil {
		t.Fatalf("primary owner reassignment request: %v", err)
	}
	execSQL(t, `UPDATE workspaces SET primary_owner_id = 'bob' WHERE id = $1`, wsOne)
	_, err = carol.client.TransferAgentOwnership(ctx, connect.NewRequest(&agentv1.TransferAgentOwnershipRequest{
		RequestId: reassignReq.Msg.GetRequestId(),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	if got := queryString(t, `SELECT user_id FROM agents WHERE id = $1`, bobAgent.Msg.GetAgent().GetId()); got != "bob" {
		t.Fatalf("reassignment moved ownership despite stale authority: %q", got)
	}
}
