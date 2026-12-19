package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func messageTime(offset time.Duration) time.Time {
	return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Add(offset)
}

func TestMessageStoreQueryPaginationAndBefore(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	for i := 0; i < 5; i++ {
		insertMessageFixture(t, messageFixture{
			ID:        "m" + string(rune('0'+i)),
			UserID:    "alice",
			Role:      "user",
			CreatedAt: messageTime(time.Duration(i) * time.Minute),
		})
	}
	insertMessageFixture(t, messageFixture{
		ID: "m_bob", UserID: "bob", CreatedAt: messageTime(10 * time.Minute),
	})

	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	page, err := s.Query(ctx, store.QueryMessagesParams{Current: 0, PageSize: 2})
	if err != nil {
		t.Fatalf("Query page 0: %v", err)
	}
	if page.Total != 5 || len(page.Items) != 2 || page.Items[0].ID != "m3" || page.Items[1].ID != "m4" {
		t.Fatalf("page 0 = total %d ids %v", page.Total, messageIDs(page.Items))
	}
	page, err = s.Query(ctx, store.QueryMessagesParams{Current: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("Query page 1: %v", err)
	}
	if page.Total != 5 || len(page.Items) != 2 || page.Items[0].ID != "m1" || page.Items[1].ID != "m2" {
		t.Fatalf("page 1 = total %d ids %v", page.Total, messageIDs(page.Items))
	}
	page, err = s.Query(ctx, store.QueryMessagesParams{Current: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("Query page 2: %v", err)
	}
	if page.Total != 5 || len(page.Items) != 1 || page.Items[0].ID != "m0" {
		t.Fatalf("page 2 = total %d ids %v", page.Total, messageIDs(page.Items))
	}

	before, err := s.Query(ctx, store.QueryMessagesParams{
		Before: &store.MessageCursor{CreatedAt: messageTime(2 * time.Minute), ID: "m2"},
	})
	if err != nil {
		t.Fatalf("Query before: %v", err)
	}
	if before.Total != 2 || len(before.Items) != 2 || before.Items[0].ID != "m0" || before.Items[1].ID != "m1" {
		t.Fatalf("before = total %d ids %v", before.Total, messageIDs(before.Items))
	}
	defaultPage, err := s.Query(ctx, store.QueryMessagesParams{})
	if err != nil {
		t.Fatalf("Query default page: %v", err)
	}
	if defaultPage.Total != 5 || len(defaultPage.Items) != 5 || defaultPage.Items[0].ID != "m0" ||
		defaultPage.Items[4].ID != "m4" {
		t.Fatalf("default page = total %d ids %v", defaultPage.Total, messageIDs(defaultPage.Items))
	}

	if _, err := s.Query(ctx, store.QueryMessagesParams{Current: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative current err = %v", err)
	}
	if _, err := s.Query(ctx, store.QueryMessagesParams{PageSize: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative pageSize err = %v", err)
	}
	if _, err := s.Query(ctx, store.QueryMessagesParams{Current: 10, PageSize: 2}); err != nil {
		t.Fatalf("out-of-range page err = %v", err)
	}
}

func TestMessageStoreQueryTopicSessionGroupAndThread(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertSession(t, "ses_a", "alice", nil)
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice"})
	insertThreadFixture(t, "thd_cont", "tpc_a", "alice", nil, "continuation", ptr("t_main2"), false)
	insertThreadFixture(t, "thd_sa", "tpc_a", "alice", nil, "standalone", ptr("t_main1"), false)
	insertThreadFixture(t, "thd_iso", "tpc_a", "alice", nil, "isolation", ptr("t_main1"), false)
	insertThreadFixture(t, "thd_missing_source", "tpc_a", "alice", nil, "standalone", nil, false)
	insertMessageGroupFixture(t, "mg_a", "tpc_a", "alice", nil)

	insertMessageFixture(t, messageFixture{ID: "t_main0", UserID: "alice", Role: "user", TopicID: ptr("tpc_a"), CreatedAt: messageTime(0)})
	insertMessageFixture(t, messageFixture{ID: "t_main1", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_a"), CreatedAt: messageTime(time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "t_main2", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_a"), CreatedAt: messageTime(2 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "t_main3", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_a"), CreatedAt: messageTime(3 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "t_th", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_a"), ThreadID: ptr("thd_cont"), CreatedAt: messageTime(4 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "t_sa", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_a"), ThreadID: ptr("thd_sa"), CreatedAt: messageTime(5 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "t_iso", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_a"), ThreadID: ptr("thd_iso"), CreatedAt: messageTime(6 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "t_child", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_a"), ParentID: ptr("t_main1"), CreatedAt: messageTime(7 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "t_grouped", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_a"), MessageGroupID: ptr("mg_a"), CreatedAt: messageTime(8 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "s_msg1", UserID: "alice", Role: "user", SessionID: ptr("ses_a"), CreatedAt: messageTime(9 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "s_topic", UserID: "alice", Role: "system", SessionID: ptr("ses_a"), TopicID: ptr("tpc_a"), CreatedAt: messageTime(10 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "g_msg", UserID: "alice", Role: "assistant", GroupID: ptr("grp_a"), TopicID: ptr("tpc_a"), CreatedAt: messageTime(11 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "g_null", UserID: "alice", Role: "assistant", GroupID: ptr("grp_a"), CreatedAt: messageTime(12 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "c_null", UserID: "alice", Role: "user", CreatedAt: messageTime(13 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "t_bob", UserID: "bob", Role: "assistant", TopicID: ptr("tpc_a"), CreatedAt: messageTime(14 * time.Minute)})

	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	// Topic mainline: thread rows, grouped rows, thread messages and other users
	// are excluded.
	topicPage, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a")})
	if err != nil {
		t.Fatalf("Query topic: %v", err)
	}
	wantTopic := []string{"t_main0", "t_main1", "t_main2", "t_main3", "t_child", "s_topic"}
	if got := messageIDs(topicPage.Items); len(got) != len(wantTopic) || topicPage.Total != int64(len(wantTopic)) {
		t.Fatalf("topic query = total %d ids %v", topicPage.Total, got)
	}
	for i, want := range wantTopic {
		if topicPage.Items[i].ID != want {
			t.Fatalf("topic query order = %v", messageIDs(topicPage.Items))
		}
	}

	// Thread branch: continuation adds mainline parents up to the source;
	// standalone adds only the source; isolation adds none.
	cont, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a"), ThreadID: ptr("thd_cont")})
	if err != nil {
		t.Fatalf("Query continuation thread: %v", err)
	}
	if got := messageIDs(cont.Items); len(got) != 4 || got[0] != "t_main0" || got[1] != "t_main1" ||
		got[2] != "t_main2" || got[3] != "t_th" {
		t.Fatalf("continuation thread = %v", got)
	}
	standalone, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a"), ThreadID: ptr("thd_sa")})
	if err != nil {
		t.Fatalf("Query standalone thread: %v", err)
	}
	if got := messageIDs(standalone.Items); len(got) != 2 || got[0] != "t_main1" || got[1] != "t_sa" {
		t.Fatalf("standalone thread = %v", got)
	}
	iso, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a"), ThreadID: ptr("thd_iso")})
	if err != nil {
		t.Fatalf("Query isolation thread: %v", err)
	}
	if got := messageIDs(iso.Items); len(got) != 1 || got[0] != "t_iso" {
		t.Fatalf("isolation thread = %v", got)
	}
	noSource, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a"), ThreadID: ptr("thd_missing_source")})
	if err != nil {
		t.Fatalf("Query missing-source thread: %v", err)
	}
	if len(noSource.Items) != 0 {
		t.Fatalf("missing-source thread = %v", messageIDs(noSource.Items))
	}

	// Native filters while in topic scope.
	byRole, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a"), Role: ptr("user")})
	if err != nil || len(byRole.Items) != 1 || byRole.Items[0].ID != "t_main0" {
		t.Fatalf("role filter = %v, %v", byRole.Items, err)
	}
	byParent, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a"), ParentID: ptr("t_main1")})
	if err != nil || len(byParent.Items) != 1 || byParent.Items[0].ID != "t_child" {
		t.Fatalf("parent filter = %v, %v", byParent.Items, err)
	}
	byGrouped, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_a"), MessageGroupID: ptr("mg_a")})
	if err != nil || len(byGrouped.Items) != 1 || byGrouped.Items[0].ID != "t_grouped" {
		t.Fatalf("grouped filter = %v, %v", byGrouped.Items, err)
	}

	// Session branch.
	sessionPage, err := s.Query(ctx, store.QueryMessagesParams{SessionID: ptr("ses_a")})
	if err != nil || len(sessionPage.Items) != 1 || sessionPage.Items[0].ID != "s_msg1" {
		t.Fatalf("session query = %v, %v", messageIDs(sessionPage.Items), err)
	}
	inboxPage, err := s.Query(ctx, store.QueryMessagesParams{SessionID: ptr("inbox")})
	if err != nil || len(inboxPage.Items) != 1 || inboxPage.Items[0].ID != "c_null" {
		t.Fatalf("inbox query = %v, %v", messageIDs(inboxPage.Items), err)
	}
	bySession, err := s.QueryBySessionID(ctx, ptr("ses_a"))
	if err != nil || len(bySession) != 2 || bySession[0].ID != "s_msg1" || bySession[1].ID != "s_topic" {
		t.Fatalf("QueryBySessionID(ses_a) = %v, %v", messageIDs(bySession), err)
	}
	// QueryBySessionID only matches session_id (no topic/thread/group null
	// filters), so inbox/nil return every NULL-session row.
	byInbox, err := s.QueryBySessionID(ctx, ptr("inbox"))
	if err != nil || len(byInbox) != 12 || byInbox[0].ID != "t_main0" || byInbox[11].ID != "c_null" {
		t.Fatalf("QueryBySessionID(inbox) = %v, %v", messageIDs(byInbox), err)
	}
	byNilSession, err := s.QueryBySessionID(ctx, nil)
	if err != nil || len(byNilSession) != 12 || byNilSession[0].ID != "t_main0" || byNilSession[11].ID != "c_null" {
		t.Fatalf("QueryBySessionID(nil) = %v, %v", messageIDs(byNilSession), err)
	}

	// Group branch: group filter with topic match and null topic match.
	groupPage, err := s.Query(ctx, store.QueryMessagesParams{GroupID: ptr("grp_a"), TopicID: ptr("tpc_a")})
	if err != nil || len(groupPage.Items) != 1 || groupPage.Items[0].ID != "g_msg" {
		t.Fatalf("group topic query = %v, %v", messageIDs(groupPage.Items), err)
	}
	groupNull, err := s.Query(ctx, store.QueryMessagesParams{GroupID: ptr("grp_a")})
	if err != nil || len(groupNull.Items) != 1 || groupNull.Items[0].ID != "g_null" {
		t.Fatalf("group null-topic query = %v, %v", messageIDs(groupNull.Items), err)
	}
}

func TestMessageStoreQueryRoundAlignment(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertTopicRow(t, topicFixture{ID: "tpc_r", UserID: "alice"})
	insertMessageFixture(t, messageFixture{ID: "r0", UserID: "alice", Role: "user", TopicID: ptr("tpc_r"), CreatedAt: messageTime(0)})
	insertMessageFixture(t, messageFixture{ID: "r1", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_r"), CreatedAt: messageTime(time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "r2", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_r"), CreatedAt: messageTime(2 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "r3", UserID: "alice", Role: "user", TopicID: ptr("tpc_r"), CreatedAt: messageTime(3 * time.Minute)})

	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})
	page, err := s.Query(ctx, store.QueryMessagesParams{TopicID: ptr("tpc_r"), PageSize: 2})
	if err != nil {
		t.Fatalf("Query aligned: %v", err)
	}
	// Newest two rows are r2 (assistant) then r3 (user); the round-start trim
	// drops leading r2 so the page begins on r3.
	if page.Total != 4 || len(page.Items) != 1 || page.Items[0].ID != "r3" {
		t.Fatalf("aligned page = total %d ids %v", page.Total, messageIDs(page.Items))
	}
	before, err := s.Query(ctx, store.QueryMessagesParams{
		TopicID:  ptr("tpc_r"),
		Before:   &store.MessageCursor{CreatedAt: messageTime(2 * time.Minute), ID: "r2"},
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("Query aligned before: %v", err)
	}
	if before.Total != 2 || len(before.Items) != 2 || before.Items[0].ID != "r0" || before.Items[1].ID != "r1" {
		t.Fatalf("aligned before = total %d ids %v", before.Total, messageIDs(before.Items))
	}
}

func TestMessageStoreQueryAgentBranch(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertSession(t, "ses_legacy", "alice", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	execSQL(t, `INSERT INTO agents_to_sessions (agent_id, session_id, user_id) VALUES ($1, $2, $3)`,
		"agt_a", "ses_legacy", "alice")
	execSQL(t, `INSERT INTO agents (id, slug, title, user_id, visibility) VALUES ($1, 'inbox', 'Inbox', $2, 'public')`,
		"agt_inbox", "alice")
	insertTopicRow(t, topicFixture{ID: "tpc_agent", UserID: "alice"})

	insertMessageFixture(t, messageFixture{ID: "m_agent", UserID: "alice", AgentID: ptr("agt_a"), CreatedAt: messageTime(0)})
	insertMessageFixture(t, messageFixture{ID: "m_legacy", UserID: "alice", SessionID: ptr("ses_legacy"), CreatedAt: messageTime(time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "m_inbox", UserID: "alice", CreatedAt: messageTime(2 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "m_topic", UserID: "alice", AgentID: ptr("agt_a"), TopicID: ptr("tpc_agent"), CreatedAt: messageTime(3 * time.Minute)})

	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	byAgent, err := s.Query(ctx, store.QueryMessagesParams{AgentID: ptr("agt_a")})
	if err != nil {
		t.Fatalf("Query agent: %v", err)
	}
	// m_agent (direct), m_legacy (associated session); m_topic is excluded by
	// the standard branch's topic_id IS NULL.
	if got := messageIDs(byAgent.Items); len(got) != 2 || got[0] != "m_agent" || got[1] != "m_legacy" {
		t.Fatalf("agent query = %v", got)
	}
	byInbox, err := s.Query(ctx, store.QueryMessagesParams{AgentID: ptr("agt_inbox")})
	if err != nil {
		t.Fatalf("Query inbox agent: %v", err)
	}
	if got := messageIDs(byInbox.Items); len(got) != 1 || got[0] != "m_inbox" {
		t.Fatalf("inbox agent query = %v", got)
	}
	// Topic scope overrides agent selection.
	byTopic, err := s.Query(ctx, store.QueryMessagesParams{AgentID: ptr("agt_a"), TopicID: ptr("tpc_agent")})
	if err != nil || len(byTopic.Items) != 1 || byTopic.Items[0].ID != "m_topic" {
		t.Fatalf("agent+topic query = %v, %v", messageIDs(byTopic.Items), err)
	}
}

func TestMessageStoreQueryTreeChildrenAndDescendant(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertTopicRow(t, topicFixture{ID: "tpc_tree", UserID: "alice"})
	insertTopicRow(t, topicFixture{ID: "tpc_other", UserID: "alice"})
	insertThreadFixture(t, "thd_tree", "tpc_tree", "alice", nil, "continuation", ptr("root"), false)
	insertMessageGroupFixture(t, "mg_tree", "tpc_tree", "alice", nil)

	insertMessageFixture(t, messageFixture{ID: "root", UserID: "alice", Role: "user", TopicID: ptr("tpc_tree"), CreatedAt: messageTime(0)})
	insertMessageFixture(t, messageFixture{ID: "child", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_tree"), ParentID: ptr("root"), CreatedAt: messageTime(time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "grand", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_tree"), ParentID: ptr("child"), CreatedAt: messageTime(2 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "grouped", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_tree"), ParentID: ptr("root"), MessageGroupID: ptr("mg_tree"), CreatedAt: messageTime(3 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "thread_msg", UserID: "alice", Role: "assistant", TopicID: ptr("tpc_tree"), ThreadID: ptr("thd_tree"), ParentID: ptr("root"), CreatedAt: messageTime(4 * time.Minute)})
	insertMessageFixture(t, messageFixture{ID: "bob_child", UserID: "bob", Role: "assistant", TopicID: ptr("tpc_tree"), ParentID: ptr("root"), CreatedAt: messageTime(5 * time.Minute)})

	ctx := testContext(t)
	s := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice"})

	nodes, err := s.QueryTopicMessageTree(ctx, "tpc_tree", nil)
	if err != nil {
		t.Fatalf("QueryTopicMessageTree: %v", err)
	}
	if len(nodes) != 4 || nodes[0].ID != "root" || nodes[1].ID != "child" || nodes[2].ID != "grand" ||
		nodes[3].ID != "grouped" {
		t.Fatalf("tree nodes = %#v", nodes)
	}
	if nodes[1].ParentID == nil || *nodes[1].ParentID != "root" {
		t.Fatalf("child parent = %v", nodes[1].ParentID)
	}
	if nodes[3].MessageGroupID == nil || *nodes[3].MessageGroupID != "mg_tree" {
		t.Fatalf("grouped messageGroupId = %v", nodes[3].MessageGroupID)
	}
	threadNodes, err := s.QueryTopicMessageTree(ctx, "tpc_tree", ptr("thd_tree"))
	if err != nil || len(threadNodes) != 1 || threadNodes[0].ID != "thread_msg" {
		t.Fatalf("thread tree = %#v, %v", threadNodes, err)
	}
	emptyTree, err := s.QueryTopicMessageTree(ctx, "", nil)
	if err != nil || len(emptyTree) != 0 {
		t.Fatalf("empty tree = %#v, %v", emptyTree, err)
	}

	children, err := s.Children(ctx, "root")
	if err != nil {
		t.Fatalf("Children: %v", err)
	}
	if got := messageIDs(children); len(got) != 3 || got[0] != "child" || got[1] != "grouped" ||
		got[2] != "thread_msg" {
		t.Fatalf("Children(root) = %v", got)
	}
	grandChildren, err := s.Children(ctx, "child")
	if err != nil || len(grandChildren) != 1 || grandChildren[0].ID != "grand" {
		t.Fatalf("Children(child) = %v, %v", messageIDs(grandChildren), err)
	}
	if empty, err := s.Children(ctx, ""); err != nil || len(empty) != 0 {
		t.Fatalf("Children empty = %#v, %v", empty, err)
	}

	cases := []struct {
		name       string
		topic      string
		ancestor   string
		descendant string
		want       bool
	}{
		{"root-grand", "tpc_tree", "root", "grand", true},
		{"child-grand", "tpc_tree", "child", "grand", true},
		{"grand-root", "tpc_tree", "grand", "root", false},
		{"root-child", "tpc_tree", "root", "child", true},
		{"wrong-topic", "tpc_other", "root", "grand", false},
		{"bob-invisible", "tpc_tree", "root", "bob_child", false},
		{"missing-descendant", "tpc_tree", "root", "nope", false},
		{"same-node", "tpc_tree", "root", "root", true},
	}
	for _, tc := range cases {
		got, err := s.IsDescendantOf(ctx, tc.topic, tc.ancestor, tc.descendant)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}
}
