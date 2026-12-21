package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func insertAgentViaStore(
	t *testing.T,
	s *store.AgentStore,
	input store.CreateAgentInput,
) *store.AgentRecord {
	t.Helper()
	rec, err := s.Create(context.Background(), input)
	if err != nil {
		t.Fatalf("Create %s: %v", input.ID, err)
	}
	return rec
}

func TestAgentStoreRankAgents(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")

	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	bob := newWorkspaceAgentStore("bob", wsOne, &clock)
	ctx := context.Background()

	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_a1", Slug: strPtr("a1"), Title: strPtr("A1"), Visibility: "public",
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_a2", Slug: strPtr("a2"), Title: strPtr("A2"), Visibility: "public",
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_priv", Slug: strPtr("priv"), Title: strPtr("Private"), Visibility: "private",
	})
	insertAgentViaStore(t, bob, store.CreateAgentInput{
		ID: "agt_bobpub", Slug: strPtr("bobpub"), Title: strPtr("BobPublic"), Visibility: "public",
	})
	insertAgentViaStore(t, bob, store.CreateAgentInput{
		ID: "agt_virtual", Slug: strPtr("virtual"), Title: strPtr("Virtual"), Virtual: true,
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_inbox", Slug: strPtr("inbox"), Title: nil, Virtual: true,
	})

	insertTopic(t, "t_a1_1", "alice", strPtr(wsOne), strPtr("agt_a1"), strPtr("public"))
	insertTopic(t, "t_a1_2", "alice", strPtr(wsOne), strPtr("agt_a1"), strPtr("public"))
	insertTopic(t, "t_a1_3", "alice", strPtr(wsOne), strPtr("agt_a1"), strPtr("public"))
	execSQL(t, `INSERT INTO topics (id, user_id, agent_id, workspace_id, visibility)
		VALUES ('t_a1_visitor', 'alice', 'agt_a1', $1, 'public')`, wsOne)
	execSQL(t, `INSERT INTO topics (id, user_id, agent_id, workspace_id, visibility, is_deleted)
		VALUES ('t_a1_trashed', 'alice', 'agt_a1', $1, 'public', true)`, wsOne)
	insertTopic(t, "t_a2_1", "alice", strPtr(wsOne), strPtr("agt_a2"), strPtr("public"))
	insertTopic(t, "t_priv_1", "alice", strPtr(wsOne), strPtr("agt_priv"), strPtr("private"))
	insertTopic(t, "t_priv_2", "alice", strPtr(wsOne), strPtr("agt_priv"), strPtr("private"))
	insertTopic(t, "t_bob_1", "bob", strPtr(wsOne), strPtr("agt_bobpub"), strPtr("public"))
	insertTopic(t, "t_bob_2", "bob", strPtr(wsOne), strPtr("agt_bobpub"), strPtr("public"))
	insertTopic(t, "t_virtual", "bob", strPtr(wsOne), strPtr("agt_virtual"), strPtr("public"))
	insertTopic(t, "t_inbox", "alice", strPtr(wsOne), strPtr("agt_inbox"), strPtr("public"))

	// Strict exclusion of the visitor topic is asserted by giving the visitor
	// topic a non-null sender on a separate agent; the main counts stay intact.
	execSQL(t, `UPDATE topics SET sender_id = 'bob' WHERE id = 't_a1_visitor'`)

	bobRank, err := bob.RankAgents(ctx, 10)
	if err != nil {
		t.Fatalf("bob RankAgents: %v", err)
	}
	wantBob := []struct {
		id    string
		count int
	}{
		{"agt_a1", 3},
		{"agt_bobpub", 2},
		{"agt_a2", 1},
		{"agt_inbox", 1},
	}
	if len(bobRank) != len(wantBob) {
		t.Fatalf("bob rank = %#v, want %#v", bobRank, wantBob)
	}
	for index, want := range wantBob {
		if bobRank[index].ID != want.id || bobRank[index].Count != want.count {
			t.Fatalf("bob rank[%d] = %#v, want %s/%d", index, bobRank[index], want.id, want.count)
		}
	}

	aliceRank, err := alice.RankAgents(ctx, 10)
	if err != nil {
		t.Fatalf("alice RankAgents: %v", err)
	}
	aliceByID := map[string]int{}
	for _, item := range aliceRank {
		aliceByID[item.ID] = item.Count
	}
	if aliceByID["agt_a1"] != 3 || aliceByID["agt_priv"] != 2 ||
		aliceByID["agt_bobpub"] != 2 || aliceByID["agt_a2"] != 1 ||
		aliceByID["agt_inbox"] != 1 {
		t.Fatalf("alice rank = %#v", aliceByID)
	}
	if _, exists := aliceByID["agt_virtual"]; exists {
		t.Fatal("virtual agent ranked")
	}
	for _, item := range bobRank {
		if item.ID == "agt_priv" {
			t.Fatal("bob's ranking surfaced alice's private agent")
		}
	}

	limited, err := alice.RankAgents(ctx, 1)
	if err != nil || len(limited) != 1 || limited[0].ID != "agt_a1" {
		t.Fatalf("limited rank = %#v, %v", limited, err)
	}
	empty, err := alice.RankAgents(ctx, 0)
	if err != nil || len(empty) != 0 {
		t.Fatalf("zero limit rank = %#v, %v", empty, err)
	}
	if _, err := alice.RankAgents(ctx, -1); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative limit error = %v", err)
	}
}

func TestAgentStoreDeleteImpact(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	ctx := context.Background()
	insertRawAgent(t, "agt_impact", "alice", strPtr(wsOne), "public", "impact", false)

	// Foreign topic triggers both count and hasForeignContent.
	execSQL(t, `INSERT INTO topics (id, user_id, agent_id, workspace_id, title, visibility)
		VALUES ('t_foreign', 'bob', 'agt_impact', $1, 'Foreign topic', 'public')`, wsOne)
	// A trashed foreign topic does not count.
	execSQL(t, `INSERT INTO topics (id, user_id, agent_id, workspace_id, title, visibility, is_deleted)
		VALUES ('t_foreign_trash', 'bob', 'agt_impact', $1, 'Trash', 'public', true)`, wsOne)

	impact, err := alice.GetDeleteImpact(ctx, "agt_impact", "alice")
	if err != nil {
		t.Fatalf("GetDeleteImpact: %v", err)
	}
	if impact.ForeignTopicCount != 1 || !impact.HasForeignContent {
		t.Fatalf("impact = %#v", impact)
	}

	// Own-only content reports no impact.
	insertRawAgent(t, "agt_own", "alice", strPtr(wsOne), "public", "own", false)
	insertRawTopicForImpact(t, "t_own", "alice", "agt_own", wsOne)
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, workspace_id, topic_id)
		VALUES ('m_own', 'user', 'hi', 'alice', $1, 't_own')`, wsOne)
	impact, err = alice.GetDeleteImpact(ctx, "agt_own", "alice")
	if err != nil || impact.ForeignTopicCount != 0 || impact.HasForeignContent {
		t.Fatalf("own impact = %#v, %v", impact, err)
	}

	// A foreign comment inside the caller's own topic counts as foreign content.
	execSQL(t, `INSERT INTO topic_comments (id, topic_id, author_user_id, workspace_id, content, client_id)
		VALUES ('c_foreign', 't_own', 'bob', $1, 'comment', 'client-1')`, wsOne)
	impact, err = alice.GetDeleteImpact(ctx, "agt_own", "alice")
	if err != nil || impact.ForeignTopicCount != 0 || !impact.HasForeignContent {
		t.Fatalf("comment impact = %#v, %v", impact, err)
	}
	execSQL(t, `DELETE FROM topic_comments WHERE id = 'c_foreign'`)

	// A foreign message inside the caller's topic counts.
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, workspace_id, topic_id)
		VALUES ('m_foreign_topic', 'user', 'hi', 'bob', $1, 't_own')`, wsOne)
	impact, err = alice.GetDeleteImpact(ctx, "agt_own", "alice")
	if err != nil || !impact.HasForeignContent {
		t.Fatalf("topic message impact = %#v, %v", impact, err)
	}
	execSQL(t, `DELETE FROM messages WHERE id = 'm_foreign_topic'`)

	// A foreign topicless message counts; a trashed one does not.
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, workspace_id, agent_id, is_deleted)
		VALUES ('m_topicless_trash', 'user', 'hi', 'bob', $1, 'agt_own', true)`, wsOne)
	impact, err = alice.GetDeleteImpact(ctx, "agt_own", "alice")
	if err != nil || impact.HasForeignContent {
		t.Fatalf("trashed topicless impact = %#v, %v", impact, err)
	}
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, workspace_id, agent_id)
		VALUES ('m_topicless', 'user', 'hi', 'bob', $1, 'agt_own')`, wsOne)
	impact, err = alice.GetDeleteImpact(ctx, "agt_own", "alice")
	if err != nil || !impact.HasForeignContent {
		t.Fatalf("topicless impact = %#v, %v", impact, err)
	}
}

func insertRawTopicForImpact(t *testing.T, id, userID, agentID, workspaceID string) {
	t.Helper()
	execSQL(t, `INSERT INTO topics (id, user_id, agent_id, workspace_id, title, visibility)
		VALUES ($1, $2, $3, $4, $5, 'public')`, id, userID, agentID, workspaceID, "Topic "+id)
}

func TestAgentStoreGroupMembershipImpact(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertWorkspaceMember(t, wsOne, "bob", "member")

	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	bob := newWorkspaceAgentStore("bob", wsOne, &clock)
	ctx := context.Background()

	insertRawAgent(t, "agt_v1", "alice", strPtr(wsOne), "public", "v1", false)
	insertRawAgent(t, "agt_v2", "alice", strPtr(wsOne), "public", "v2", false)
	insertRawAgent(t, "agt_priv", "alice", strPtr(wsOne), "private", "priv", false)
	insertRawAgent(t, "agt_other_ws", "alice", strPtr(wsTwo), "public", "other", false)

	insertGroup(t, "grp_public", "alice", strPtr(wsOne), "public")
	insertGroup(t, "grp_owned", "alice", strPtr(wsOne), "private")
	insertGroup(t, "grp_hidden", "bob", strPtr(wsOne), "private")
	insertGroup(t, "grp_other_ws", "alice", strPtr(wsTwo), "public")
	insertGroup(t, "grp_deleted", "alice", strPtr(wsOne), "public")
	execSQL(t, `UPDATE chat_groups SET is_deleted = true WHERE id = 'grp_deleted'`)

	insertGroupMember := func(groupID, agentID string, role string) {
		t.Helper()
		execSQL(t, `INSERT INTO chat_groups_agents
			(chat_group_id, agent_id, user_id, enabled, "order", role, workspace_id)
			VALUES ($1, $2, 'alice', true, 0, $3, $4)`, groupID, agentID, role, wsOne)
	}
	insertGroupMember("grp_public", "agt_v1", "participant")
	insertGroupMember("grp_owned", "agt_v1", "supervisor")
	insertGroupMember("grp_hidden", "agt_v2", "assistant")
	insertGroupMember("grp_deleted", "agt_v2", "participant")
	insertGroupMember("grp_public", "agt_priv", "participant")
	insertGroupMember("grp_other_ws", "agt_other_ws", "participant")

	bobImpact, err := bob.GetGroupMembershipImpact(ctx, []string{
		"agt_v1", "agt_v2", "agt_priv", "agt_other_ws", "missing",
	})
	if err != nil {
		t.Fatalf("bob GetGroupMembershipImpact: %v", err)
	}
	if len(bobImpact.Blocked) != 1 || bobImpact.Blocked[0].AgentID != "agt_v1" ||
		bobImpact.Blocked[0].GroupVisible || bobImpact.Blocked[0].GroupID != nil ||
		bobImpact.Blocked[0].GroupTitle != nil {
		t.Fatalf("bob blocked = %#v", bobImpact.Blocked)
	}
	if len(bobImpact.Leaving) != 3 {
		t.Fatalf("bob leaving = %#v", bobImpact.Leaving)
	}
	// Leaving entries, ordered by agent_id then group_id:
	// agt_v1/grp_public (visible), agt_v2/grp_deleted (hidden),
	// agt_v2/grp_hidden (visible to bob).
	if bobImpact.Leaving[0].AgentID != "agt_v1" || bobImpact.Leaving[0].GroupID == nil ||
		*bobImpact.Leaving[0].GroupID != "grp_public" || !bobImpact.Leaving[0].GroupVisible {
		t.Fatalf("leaving[0] = %#v", bobImpact.Leaving[0])
	}
	if bobImpact.Leaving[1].AgentID != "agt_v2" || bobImpact.Leaving[1].GroupVisible ||
		bobImpact.Leaving[1].GroupID != nil {
		t.Fatalf("leaving[1] (deleted group) = %#v", bobImpact.Leaving[1])
	}
	if bobImpact.Leaving[2].AgentID != "agt_v2" || !bobImpact.Leaving[2].GroupVisible ||
		bobImpact.Leaving[2].GroupID == nil || *bobImpact.Leaving[2].GroupID != "grp_hidden" {
		t.Fatalf("leaving[2] = %#v", bobImpact.Leaving[2])
	}

	aliceImpact, err := alice.GetGroupMembershipImpact(ctx, []string{"agt_v1", "agt_v2", "agt_priv"})
	if err != nil {
		t.Fatalf("alice GetGroupMembershipImpact: %v", err)
	}
	if len(aliceImpact.Blocked) != 1 || aliceImpact.Blocked[0].GroupID == nil ||
		*aliceImpact.Blocked[0].GroupID != "grp_owned" || !aliceImpact.Blocked[0].GroupVisible {
		t.Fatalf("alice blocked = %#v", aliceImpact.Blocked)
	}
	// alice sees agt_priv (private owner) and its grp_public membership.
	foundPrivate := false
	for _, ref := range aliceImpact.Leaving {
		if ref.AgentID == "agt_priv" {
			foundPrivate = true
		}
	}
	if !foundPrivate {
		t.Fatalf("alice leaving missing own private agent: %#v", aliceImpact.Leaving)
	}
}

func TestAgentStoreUpdatePinned(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	bob := newWorkspaceAgentStore("bob", wsOne, &clock)
	ctx := context.Background()

	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_pub", Slug: strPtr("pub"), Title: strPtr("Pub"), Visibility: "public",
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_priv", Slug: strPtr("priv"), Title: strPtr("Priv"), Visibility: "private",
	})

	updated, err := bob.Update(ctx, "agt_pub", store.AgentUpdate{
		Pinned: store.SetOptional(boolPtr(true)),
	})
	if err != nil || updated.Pinned == nil || !*updated.Pinned {
		t.Fatalf("bob pin public = %#v, %v", updated, err)
	}
	if _, err := bob.Update(ctx, "agt_priv", store.AgentUpdate{
		Pinned: store.SetOptional(boolPtr(true)),
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob pin private err = %v, want ErrNotFound", err)
	}
	unpinned, err := alice.Update(ctx, "agt_priv", store.AgentUpdate{
		Pinned: store.SetOptional(boolPtr(false)),
	})
	if err != nil || unpinned.Pinned == nil || *unpinned.Pinned {
		t.Fatalf("alice unpin private = %#v, %v", unpinned, err)
	}
}

func TestAgentStoreQueryAgentsBoundToDevice(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	bob := newWorkspaceAgentStore("bob", wsOne, &clock)
	ctx := context.Background()

	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_device", Slug: strPtr("device"), Title: strPtr("Device"), Visibility: "public",
		AgencyConfig: map[string]any{"boundDeviceId": "dev-1", "executionTarget": "device"},
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_local", Slug: strPtr("local"), Title: strPtr("Local"), Visibility: "public",
		AgencyConfig: map[string]any{"boundDeviceId": "dev-1", "executionTarget": "local"},
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_sandbox", Slug: strPtr("sandbox"), Title: strPtr("Sandbox"), Visibility: "public",
		AgencyConfig: map[string]any{"boundDeviceId": "dev-1", "executionTarget": "sandbox"},
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_other_device", Slug: strPtr("other"), Title: strPtr("Other"), Visibility: "public",
		AgencyConfig: map[string]any{"boundDeviceId": "dev-2", "executionTarget": "device"},
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_priv", Slug: strPtr("priv"), Title: strPtr("Priv"), Visibility: "private",
		AgencyConfig: map[string]any{"boundDeviceId": "dev-1", "executionTarget": "device"},
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_virtual", Slug: strPtr("virtual"), Title: strPtr("Virtual"), Virtual: true,
		AgencyConfig: map[string]any{"boundDeviceId": "dev-1", "executionTarget": "device"},
	})
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_inbox", Slug: strPtr("inbox"), Virtual: true,
		AgencyConfig: map[string]any{"boundDeviceId": "dev-1", "executionTarget": "device"},
	})
	execSQL(t, `UPDATE agents SET updated_at = case id
		when 'agt_device' then now() - interval '3 minutes'
		when 'agt_local' then now() - interval '2 minutes'
		when 'agt_inbox' then now() - interval '1 minute'
		when 'agt_other_device' then now() - interval '4 minutes'
		else now() - interval '5 minutes' end`)

	bobItems, err := bob.QueryAgentsBoundToDevice(ctx, "dev-1", nil)
	if err != nil {
		t.Fatalf("bob QueryAgentsBoundToDevice: %v", err)
	}
	gotIDs := make([]string, 0, len(bobItems))
	for _, item := range bobItems {
		gotIDs = append(gotIDs, item.ID)
	}
	wantIDs := []string{"agt_inbox", "agt_local", "agt_device"}
	if len(gotIDs) != len(wantIDs) {
		t.Fatalf("bob bound ids = %#v, want %#v", gotIDs, wantIDs)
	}
	for index := range wantIDs {
		if gotIDs[index] != wantIDs[index] {
			t.Fatalf("bob bound order = %#v, want %#v", gotIDs, wantIDs)
		}
	}

	withExtra, err := bob.QueryAgentsBoundToDevice(
		ctx, "dev-1", []string{"agt_other_device", "agt_device", "missing"},
	)
	if err != nil {
		t.Fatalf("bob QueryAgentsBoundToDevice extra: %v", err)
	}
	foundExtra := false
	for _, item := range withExtra {
		if item.ID == "agt_other_device" {
			foundExtra = true
		}
		if item.ID == "agt_priv" || item.ID == "agt_virtual" {
			t.Fatalf("unexpected agent %s in bound query", item.ID)
		}
	}
	if !foundExtra || len(withExtra) != 4 {
		t.Fatalf("withExtra = %#v", withExtra)
	}
	aliceItems, err := alice.QueryAgentsBoundToDevice(ctx, "dev-1", nil)
	if err != nil {
		t.Fatalf("alice QueryAgentsBoundToDevice: %v", err)
	}
	aliceFoundPrivate := false
	for _, item := range aliceItems {
		if item.ID == "agt_priv" {
			aliceFoundPrivate = true
		}
	}
	if !aliceFoundPrivate {
		t.Fatal("owner's private bound agent missing")
	}
	if _, err := bob.QueryAgentsBoundToDevice(ctx, " ", nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank device err = %v", err)
	}
}

func TestAgentStoreCreateAgentOnly(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "member")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	alice := newWorkspaceAgentStore("alice", wsOne, &clock)
	ctx := context.Background()
	insertGroup(t, "grp_public", "alice", strPtr(wsOne), "public")
	insertGroup(t, "grp_private", "alice", strPtr(wsOne), "private")
	insertGroup(t, "grp_bob_private", "bob", strPtr(wsOne), "private")

	created, err := alice.CreateAgentOnly(ctx, store.CreateAgentInput{
		ID: "agt_group_pub", Slug: strPtr("group-pub"), Title: strPtr("Group Pub"),
	}, "grp_public")
	if err != nil {
		t.Fatalf("CreateAgentOnly public: %v", err)
	}
	if created.ID != "agt_group_pub" || created.Visibility != "public" {
		t.Fatalf("created = %#v", created)
	}
	if got := countRows(t, `SELECT count(*) FROM chat_groups_agents
		WHERE chat_group_id = 'grp_public' AND agent_id = 'agt_group_pub'
			AND role = 'assistant' AND "order" = 0 AND enabled = true AND workspace_id = $1`, wsOne); got != 1 {
		t.Fatalf("group membership rows = %d", got)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = 'agt_group_pub'
			AND workspace_id = $1 AND user_id IS NULL AND access_level = 'edit'
			AND created_by = 'alice'`, wsOne); got != 1 {
		t.Fatalf("permission rows = %d", got)
	}

	if _, err := alice.CreateAgentOnly(ctx, store.CreateAgentInput{
		ID: "agt_group_priv", Slug: strPtr("group-priv"), Title: strPtr("Group Priv"),
		Visibility: "private",
	}, "grp_private"); err != nil {
		t.Fatalf("CreateAgentOnly private: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM resource_permissions
		WHERE resource_type = 'agent' AND resource_id = 'agt_group_priv'`); got != 0 {
		t.Fatalf("private agent permission rows = %d", got)
	}

	if _, err := alice.CreateAgentOnly(ctx, store.CreateAgentInput{
		ID: "agt_orphan", Slug: strPtr("orphan"), Title: strPtr("Orphan"),
	}, "grp_missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing group err = %v, want ErrNotFound", err)
	}
	if got := countRows(t, `SELECT count(*) FROM agents WHERE id = 'agt_orphan'`); got != 0 {
		t.Fatalf("orphan agent created = %d", got)
	}
	if _, err := alice.CreateAgentOnly(ctx, store.CreateAgentInput{
		ID: "agt_invisible_group", Slug: strPtr("invisible-group"), Title: strPtr("Invisible"),
	}, "grp_bob_private"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other private group err = %v, want ErrNotFound", err)
	}

	insertUser(t, "carol")
	personal := newPersonalAgentStore("carol", &clock)
	insertGroup(t, "grp_personal", "carol", nil, "public")
	if _, err := personal.CreateAgentOnly(ctx, store.CreateAgentInput{
		ID: "agt_personal_group", Slug: strPtr("personal-group"), Title: strPtr("Personal"),
	}, "grp_personal"); err != nil {
		t.Fatalf("personal CreateAgentOnly: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM chat_groups_agents
		WHERE chat_group_id = 'grp_personal' AND agent_id = 'agt_personal_group'
			AND workspace_id IS NULL`); got != 1 {
		t.Fatalf("personal group membership rows = %d", got)
	}
}

func TestAgentStoreCreateIfAbsentAndLegacyInbox(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	alice := newPersonalAgentStore("alice", &clock)
	ctx := context.Background()

	input := store.CreateAgentInput{
		ID: "agt_verify", Slug: strPtr("verify-agent"), Virtual: true,
		Model: strPtr("deepseek-flash"), Provider: strPtr("lobebase"),
	}
	created, wasCreated, err := alice.CreateIfAbsent(ctx, input)
	if err != nil || !wasCreated || created.ID != "agt_verify" {
		t.Fatalf("first CreateIfAbsent = %#v, %v, %v", created, wasCreated, err)
	}
	existing, wasCreated, err := alice.CreateIfAbsent(ctx, store.CreateAgentInput{
		ID: "agt_verify_2", Slug: strPtr("verify-agent"), Virtual: true,
	})
	if err != nil || wasCreated || existing.ID != "agt_verify" {
		t.Fatalf("second CreateIfAbsent = %#v, %v, %v", existing, wasCreated, err)
	}

	// Legacy session-backed inbox migrates its agent row onto slug='inbox'.
	insertSession(t, "ssn_inbox", "alice", nil)
	execSQL(t, `UPDATE sessions SET slug = 'inbox' WHERE id = 'ssn_inbox'`)
	insertAgentViaStore(t, alice, store.CreateAgentInput{
		ID: "agt_legacy_inbox", Slug: strPtr("legacy-inbox"), Title: strPtr("Legacy Inbox"),
	})
	execSQL(t, `INSERT INTO agents_to_sessions (agent_id, session_id, user_id)
		VALUES ('agt_legacy_inbox', 'ssn_inbox', 'alice')`)
	migrated, err := alice.MigrateLegacyInboxAgent(ctx)
	if err != nil {
		t.Fatalf("MigrateLegacyInboxAgent: %v", err)
	}
	if migrated.ID != "agt_legacy_inbox" || migrated.Slug == nil || *migrated.Slug != "inbox" ||
		!migrated.Virtual {
		t.Fatalf("migrated inbox = %#v", migrated)
	}
}

func TestAgentStoreOwnershipTransferRequestAndHandover(t *testing.T) {
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "dave"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "member")
	insertWorkspaceMember(t, wsOne, "dave", "viewer")
	execSQL(t, `UPDATE workspaces SET primary_owner_id = 'alice' WHERE id = $1`, wsOne)

	clock := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	current := clock
	clockFn := func() time.Time { return current }
	alice := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: clockFn,
	})
	bob := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: clockFn,
	})
	carol := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{
		UserID: "carol", WorkspaceID: strPtr(wsOne), Clock: clockFn,
	})
	dave := store.NewAgentStore(pgtest.DB, store.AgentStoreOptions{
		UserID: "dave", WorkspaceID: strPtr(wsOne), Clock: clockFn,
	})
	ctx := context.Background()

	insertDevice(t, "11111111-1111-1111-1111-111111111111", "alice", strPtr(wsOne), "private")
	insertDevice(t, "22222222-2222-2222-2222-222222222222", "alice", strPtr(wsOne), "public")
	// Fixture records the human device_id; update it to the values used in config.
	execSQL(t, `UPDATE devices SET device_id = 'dev_priv' WHERE id = '11111111-1111-1111-1111-111111111111'`)
	execSQL(t, `UPDATE devices SET device_id = 'dev_pub' WHERE id = '22222222-2222-2222-2222-222222222222'`)

	insertRawAgent(t, "agt_handover", "alice", strPtr(wsOne), "public", "handover", false)
	execSQL(t, `UPDATE agents SET client_id = 'client-alice',
		agency_config = '{"boundDeviceId":"dev_priv","executionTarget":"device","executionTargetSelectionPolicy":"fixed","workingDirByDevice":{"dev_pub":"/pub","dev_priv":"/priv"}}'::jsonb
		WHERE id = 'agt_handover'`)
	execSQL(t, `INSERT INTO agent_cron_jobs (id, agent_id, user_id, cron_pattern, content, enabled)
		VALUES ('cron_1', 'agt_handover', 'alice', '0 * * * *', 'run', true)`)
	execSQL(t, `INSERT INTO agent_bot_providers (agent_id, user_id, platform, application_id, enabled)
		VALUES ('agt_handover', 'alice', 'discord', 'app-1', true)`)

	req, err := alice.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_handover", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("CreateOwnershipTransferRequest: %v", err)
	}
	if req.Status != "pending" || req.ResourceID != "agt_handover" ||
		!req.ExpiresAt.Equal(current.Add(7*24*time.Hour)) {
		t.Fatalf("request = %#v", req)
	}
	if _, err := alice.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_handover", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	}); !errors.Is(err, store.ErrTransferRequestPending) {
		t.Fatalf("duplicate request err = %v", err)
	}
	if _, err := carol.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: req.ID, RecipientID: "carol",
	}); !errors.Is(err, store.ErrTransferRequestNotFound) {
		t.Fatalf("non-recipient accept err = %v", err)
	}

	result, err := bob.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: req.ID, RecipientID: "bob",
	})
	if err != nil {
		t.Fatalf("AcceptOwnershipTransfer: %v", err)
	}
	if result.Agent.UserID != "bob" || result.Agent.ClientID != nil {
		t.Fatalf("handed-over agent = %#v", result.Agent)
	}
	agency := result.Agent.AgencyConfig.(map[string]any)
	if _, hasBound := agency["boundDeviceId"]; hasBound {
		t.Fatalf("private device binding survived: %#v", agency)
	}
	if agency["executionTargetSelectionPolicy"] != "member" {
		t.Fatalf("fixed policy not downgraded: %#v", agency)
	}
	working, _ := agency["workingDirByDevice"].(map[string]any)
	if working["dev_pub"] != "/pub" || working["dev_priv"] != nil {
		t.Fatalf("workingDirByDevice = %#v", working)
	}
	if result.Request.Status != "accepted" {
		t.Fatalf("accepted request = %#v", result.Request)
	}
	if got := queryString(t, `SELECT user_id FROM agent_cron_jobs WHERE id = 'cron_1'`); got != "bob" {
		t.Fatalf("cron owner = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_cron_jobs WHERE id = 'cron_1' AND enabled = false`); got != 1 {
		t.Fatal("cron job was not disabled on handover")
	}
	if got := queryString(t, `SELECT user_id FROM agent_bot_providers WHERE agent_id = 'agt_handover'`); got != "bob" {
		t.Fatalf("bot owner = %q", got)
	}
	if got := countRows(t, `SELECT count(*) FROM agent_bot_providers WHERE agent_id = 'agt_handover' AND enabled = false`); got != 1 {
		t.Fatal("bot provider was not disabled on handover")
	}
	if got := queryString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, req.ID); got != "accepted" {
		t.Fatalf("request status = %q", got)
	}
	if _, err := bob.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: req.ID, RecipientID: "bob",
	}); !errors.Is(err, store.ErrTransferRequestNotPending) {
		t.Fatalf("repeat accept err = %v", err)
	}

	// Private agent handover detaches other owners' group/project links and
	// unassigns tasks created by other users.
	insertRawAgent(t, "agt_private_move", "alice", strPtr(wsOne), "private", "private-move", false)
	insertGroup(t, "grp_alice", "alice", strPtr(wsOne), "private")
	insertGroup(t, "grp_bob", "bob", strPtr(wsOne), "private")
	execSQL(t, `INSERT INTO chat_groups_agents (chat_group_id, agent_id, user_id, role, workspace_id)
		VALUES ('grp_alice', 'agt_private_move', 'alice', 'participant', $1),
		       ('grp_bob', 'agt_private_move', 'bob', 'participant', $1)`, wsOne)
	execSQL(t, `INSERT INTO projects (id, name, user_id, workspace_id)
		VALUES ('proj_alice', 'Alice Project', 'alice', $1),
		       ('proj_bob', 'Bob Project', 'bob', $1)`, wsOne)
	execSQL(t, `INSERT INTO project_agents (project_id, agent_id, workspace_id)
		VALUES ('proj_alice', 'agt_private_move', $1),
		       ('proj_bob', 'agt_private_move', $1)`, wsOne)
	execSQL(t, `INSERT INTO tasks (id, identifier, seq, created_by_user_id, assignee_agent_id, instruction, workspace_id)
		VALUES ('task_alice', 'T-1', 1, 'alice', 'agt_private_move', 'run', $1),
		       ('task_bob', 'T-2', 2, 'bob', 'agt_private_move', 'run', $1)`, wsOne)
	privReq, err := alice.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_private_move", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("private request: %v", err)
	}
	if _, err := bob.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: privReq.ID, RecipientID: "bob",
	}); err != nil {
		t.Fatalf("private accept: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM chat_groups_agents
		WHERE agent_id = 'agt_private_move' AND chat_group_id = 'grp_alice'`); got != 0 {
		t.Fatal("private handover kept another owner's group link")
	}
	if got := countRows(t, `SELECT count(*) FROM chat_groups_agents
		WHERE agent_id = 'agt_private_move' AND chat_group_id = 'grp_bob'`); got != 1 {
		t.Fatal("private handover dropped recipient's own group link")
	}
	if got := countRows(t, `SELECT count(*) FROM project_agents
		WHERE agent_id = 'agt_private_move' AND project_id = 'proj_alice'`); got != 0 {
		t.Fatal("private handover kept another owner's project link")
	}
	if got := countRows(t, `SELECT count(*) FROM project_agents
		WHERE agent_id = 'agt_private_move' AND project_id = 'proj_bob'`); got != 1 {
		t.Fatal("private handover dropped recipient's project link")
	}
	if got := queryString(t, `SELECT COALESCE(assignee_agent_id, '') FROM tasks WHERE id = 'task_alice'`); got != "" {
		t.Fatalf("foreign task still assigned to %q", got)
	}
	if got := queryString(t, `SELECT COALESCE(assignee_agent_id, '') FROM tasks WHERE id = 'task_bob'`); got != "agt_private_move" {
		t.Fatalf("recipient's task assignee = %q", got)
	}

	// Stale owner: the agent changes between request and accept.
	insertRawAgent(t, "agt_stale", "alice", strPtr(wsOne), "public", "stale", false)
	staleReq, err := alice.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_stale", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("stale request: %v", err)
	}
	execSQL(t, `UPDATE agents SET user_id = 'carol' WHERE id = 'agt_stale'`)
	if _, err := bob.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: staleReq.ID, RecipientID: "bob",
	}); !errors.Is(err, store.ErrTransferRequestStale) {
		t.Fatalf("stale accept err = %v", err)
	}
	if got := queryString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, staleReq.ID); got != "cancelled" {
		t.Fatalf("stale request status = %q", got)
	}

	// Expired request: advancing the clock past the TTL makes accept expire it.
	insertRawAgent(t, "agt_expire", "alice", strPtr(wsOne), "public", "expire", false)
	expireReq, err := alice.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_expire", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("expire request: %v", err)
	}
	current = current.Add(8 * 24 * time.Hour)
	if _, err := bob.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: expireReq.ID, RecipientID: "bob",
	}); !errors.Is(err, store.ErrTransferRequestExpired) {
		t.Fatalf("expired accept err = %v", err)
	}
	if got := queryString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, expireReq.ID); got != "expired" {
		t.Fatalf("expired request status = %q", got)
	}

	// Viewer recipient and guards.
	insertRawAgent(t, "agt_viewer", "alice", strPtr(wsOne), "public", "viewer", false)
	viewerReq, err := alice.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_viewer", InitiatorID: "alice", RecipientID: "dave", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("viewer request: %v", err)
	}
	if _, err := dave.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: viewerReq.ID, RecipientID: "dave",
	}); !errors.Is(err, store.ErrTransferRecipientViewer) {
		t.Fatalf("viewer accept err = %v", err)
	}

	insertRawAgent(t, "agt_shared", "alice", strPtr(wsOne), "public", "shared", false)
	execSQL(t, `INSERT INTO agent_shares (agent_id, visibility) VALUES ('agt_shared', 'link')`)
	sharedReq, err := alice.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_shared", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("shared request: %v", err)
	}
	if _, err := bob.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: sharedReq.ID, RecipientID: "bob",
	}); !errors.Is(err, store.ErrAgentSharedTransfer) {
		t.Fatalf("shared accept err = %v", err)
	}
	if got := queryString(t, `SELECT status FROM resource_transfer_requests WHERE id = $1`, sharedReq.ID); got != "pending" {
		t.Fatalf("guarded request status = %q, want pending", got)
	}

	insertRawAgent(t, "agt_job", "alice", strPtr(wsOne), "public", "job", false)
	execSQL(t, `INSERT INTO agent_history_jobs
		(id, status, type, agent_ids, session_ids, source_user_id, target_user_id, total_topics)
		VALUES ('job_pending', 'pending', 'transfer', '["agt_job"]', '[]', 'alice', 'bob', 0)`)
	execSQL(t, `INSERT INTO agent_history_job_agents (job_id, agent_id) VALUES ('job_pending', 'agt_job')`)
	jobReq, err := alice.CreateOwnershipTransferRequest(ctx, store.OwnershipTransferInput{
		AgentID: "agt_job", InitiatorID: "alice", RecipientID: "bob", PreviousOwnerID: "alice",
	})
	if err != nil {
		t.Fatalf("job request: %v", err)
	}
	if _, err := bob.AcceptOwnershipTransfer(ctx, store.OwnershipTransferAcceptInput{
		RequestID: jobReq.ID, RecipientID: "bob",
	}); !errors.Is(err, store.ErrAgentTransferInProgress) {
		t.Fatalf("pending job accept err = %v", err)
	}
}
