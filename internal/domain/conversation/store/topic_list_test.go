package store_test

import (
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func requireOrderedIDs(t *testing.T, label string, got []string, want ...string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
}

func requireIDSet(t *testing.T, label string, got []string, want ...string) {
	t.Helper()
	sortedGot := append([]string(nil), got...)
	sort.Strings(sortedGot)
	sortedWant := append([]string(nil), want...)
	sort.Strings(sortedWant)
	if len(sortedGot) == 0 && len(sortedWant) == 0 {
		return
	}
	if !reflect.DeepEqual(sortedGot, sortedWant) {
		t.Fatalf("%s = %v, want set %v", label, got, want)
	}
}

func seedTopicListFixture(t *testing.T) (store.QueryTopicsParams, time.Time) {
	t.Helper()
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertSession(t, "ses_1", "alice", nil)
	insertSession(t, "ses_legacy", "alice", nil)
	insertAgent(t, "agt_1", "alice", nil, "public")
	insertAgent(t, "agt_2", "alice", nil, "public")
	insertChatGroup(t, "grp_1", "alice", nil, "public")

	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return base.Add(time.Duration(minutes) * time.Minute) }
	ws1 := ptr("ws1")

	rows := []topicFixture{
		{ID: "a_fav_old", UserID: "alice", Title: ptr("fav old"), Favorite: boolPtr(true), Status: ptr("waitingForHuman"), CreatedAt: at(0), UpdatedAt: at(1)},
		{ID: "b_fav_new", UserID: "alice", Title: ptr("fav new"), Favorite: boolPtr(true), Status: ptr("failed"), Trigger: ptr("chat"), CreatedAt: at(0), UpdatedAt: at(3)},
		{ID: "c_plain_new", UserID: "alice", Title: ptr("plain new"), Favorite: boolPtr(false), Status: ptr("active"), CreatedAt: at(0), UpdatedAt: at(4)},
		{ID: "d_tie_a", UserID: "alice", Title: ptr("tie a"), Favorite: boolPtr(false), Status: nil, CreatedAt: at(0), UpdatedAt: at(2)},
		{ID: "e_tie_b", UserID: "alice", Title: ptr("tie b"), Favorite: boolPtr(false), Status: ptr("completed"), Trigger: ptr("cron"), CreatedAt: at(0), UpdatedAt: at(2)},
		{ID: "f_channel", UserID: "alice", Title: ptr("channel"), Favorite: boolPtr(true), Trigger: ptr("channel"), CreatedAt: at(0), UpdatedAt: at(5), Status: ptr("active")},
		{ID: "g_agent", UserID: "alice", Title: ptr("agent"), Favorite: boolPtr(true), AgentID: ptr("agt_1"), SessionID: ptr("ses_1"), CreatedAt: at(0), UpdatedAt: at(2)},
		{ID: "h_group", UserID: "alice", Title: ptr("group"), Favorite: boolPtr(false), GroupID: ptr("grp_1"), CreatedAt: at(0), UpdatedAt: at(2)},
		{ID: "i_session", UserID: "alice", Title: ptr("session"), Favorite: boolPtr(true), SessionID: ptr("ses_1"), CreatedAt: at(0), UpdatedAt: at(3)},
		{ID: "j_legacy", UserID: "alice", Title: ptr("legacy"), Favorite: boolPtr(false), SessionID: ptr("ses_legacy"), CreatedAt: at(0), UpdatedAt: at(2)},
		{
			ID: "k_edit", UserID: "alice", Title: ptr("edit target"), Favorite: boolPtr(false),
			AgentID: ptr("agt_1"), SessionID: ptr("ses_1"),
			Metadata:  map[string]any{"editingAgentId": "agt_2", "editingGroupId": "grp_edit"},
			CreatedAt: at(0), UpdatedAt: at(2),
		},
		{ID: "l_bob", UserID: "bob", Title: ptr("bob"), Favorite: boolPtr(false), CreatedAt: at(0), UpdatedAt: at(5)},
		{ID: "m_trashed", UserID: "alice", Title: ptr("trashed"), Favorite: boolPtr(false), IsDeleted: boolPtr(true), DeletedAt: timePtr(at(5)), CreatedAt: at(0), UpdatedAt: at(5)},
		{
			ID: "child_a", UserID: "alice", Title: ptr("child a"), Favorite: boolPtr(false),
			AgentID: ptr("agt_1"), SessionID: ptr("ses_1"),
			Metadata:  map[string]any{"openedBy": map[string]any{"topicId": "parent"}},
			CreatedAt: at(0), UpdatedAt: at(2),
		},
		{
			ID: "child_b", UserID: "alice", Title: ptr("child b"), Favorite: boolPtr(false),
			SessionID: ptr("ses_1"),
			Metadata:  map[string]any{"openedBy": map[string]any{"topicId": "parent"}},
			CreatedAt: at(0), UpdatedAt: at(2),
		},
		{
			ID: "child_detached", UserID: "alice", Title: ptr("child detached"), Favorite: boolPtr(false),
			AgentID: ptr("agt_1"), SessionID: ptr("ses_1"),
			Metadata: map[string]any{"openedBy": map[string]any{
				"topicId": "parent", "detachedAt": "2026-01-01T00:00:00Z",
			}},
			CreatedAt: at(0), UpdatedAt: at(2),
		},
		{
			ID: "child_other", UserID: "alice", Title: ptr("child other"), Favorite: boolPtr(false),
			SessionID: ptr("ses_1"),
			Metadata:  map[string]any{"openedBy": map[string]any{"topicId": "other"}},
			CreatedAt: at(0), UpdatedAt: at(2),
		},
		{ID: "n_ws_pub", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Title: ptr("ws pub"), Favorite: boolPtr(false), CreatedAt: at(0), UpdatedAt: at(6)},
	}
	for _, row := range rows {
		insertTopicRow(t, row)
	}
	return store.QueryTopicsParams{}, base
}

func TestTopicStoreQueryDefaultOrderingAndFilters(t *testing.T) {
	seedTopicListFixture(t)
	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})

	defaultResult, err := alice.Query(ctx, store.QueryTopicsParams{})
	if err != nil {
		t.Fatalf("default Query: %v", err)
	}
	requireOrderedIDs(t, "default Query",
		topicIDs(defaultResult.Items),
		"b_fav_new", "a_fav_old", "c_plain_new", "d_tie_a", "e_tie_b")
	if defaultResult.Total != 5 {
		t.Fatalf("default Total = %d, want 5", defaultResult.Total)
	}

	favoriteTrue := true
	favResult, err := alice.Query(ctx, store.QueryTopicsParams{Favorite: &favoriteTrue})
	if err != nil {
		t.Fatalf("favorite=true Query: %v", err)
	}
	requireOrderedIDs(t, "favorite=true", topicIDs(favResult.Items), "b_fav_new", "a_fav_old")
	if favResult.Total != 2 {
		t.Fatalf("favorite=true Total = %d, want 2", favResult.Total)
	}
	favoriteFalse := false
	nonFav, err := alice.Query(ctx, store.QueryTopicsParams{Favorite: &favoriteFalse})
	if err != nil {
		t.Fatalf("favorite=false Query: %v", err)
	}
	requireOrderedIDs(t, "favorite=false", topicIDs(nonFav.Items), "c_plain_new", "d_tie_a", "e_tie_b")

	// Container fallback: non-empty matches session_id OR group_id; nil/empty
	// matches session_id IS NULL AND group_id IS NULL.
	sessionContainer, err := alice.Query(ctx, store.QueryTopicsParams{ContainerID: ptr("ses_1")})
	if err != nil {
		t.Fatalf("container ses_1: %v", err)
	}
	requireIDSet(t, "container ses_1", topicIDs(sessionContainer.Items),
		"g_agent", "i_session", "k_edit", "child_a", "child_b",
		"child_detached", "child_other")
	groupContainer, err := alice.Query(ctx, store.QueryTopicsParams{ContainerID: ptr("grp_1")})
	if err != nil {
		t.Fatalf("container grp_1: %v", err)
	}
	requireOrderedIDs(t, "container grp_1", topicIDs(groupContainer.Items), "h_group")
	emptyContainer, err := alice.Query(ctx, store.QueryTopicsParams{ContainerID: ptr("")})
	if err != nil {
		t.Fatalf("container empty: %v", err)
	}
	requireOrderedIDs(t, "container empty", topicIDs(emptyContainer.Items),
		"b_fav_new", "a_fav_old", "c_plain_new", "d_tie_a", "e_tie_b")

	groupResult, err := alice.Query(ctx, store.QueryTopicsParams{GroupID: ptr("grp_1")})
	if err != nil {
		t.Fatalf("group Query: %v", err)
	}
	requireOrderedIDs(t, "group query", topicIDs(groupResult.Items), "h_group")

	agentResult, err := alice.Query(ctx, store.QueryTopicsParams{AgentID: ptr("agt_1")})
	if err != nil {
		t.Fatalf("agent Query: %v", err)
	}
	requireIDSet(t, "agent query", topicIDs(agentResult.Items),
		"g_agent", "k_edit", "child_a", "child_detached")
	legacyResult, err := alice.Query(ctx, store.QueryTopicsParams{
		AgentID:         ptr("agt_1"),
		LegacySessionID: ptr("ses_legacy"),
	})
	if err != nil {
		t.Fatalf("agent legacy Query: %v", err)
	}
	requireIDSet(t, "agent legacy", topicIDs(legacyResult.Items),
		"g_agent", "k_edit", "child_a", "child_detached", "j_legacy")
	inboxResult, err := alice.Query(ctx, store.QueryTopicsParams{
		AgentID: ptr("agt_1"),
		IsInbox: true,
	})
	if err != nil {
		t.Fatalf("agent inbox Query: %v", err)
	}
	requireIDSet(t, "agent inbox", topicIDs(inboxResult.Items),
		"g_agent", "k_edit", "child_a", "child_detached",
		"b_fav_new", "a_fav_old", "c_plain_new", "d_tie_a", "e_tie_b")
	editingResult, err := alice.Query(ctx, store.QueryTopicsParams{
		AgentID:        ptr("agt_1"),
		EditingAgentID: ptr("agt_2"),
		EditingGroupID: ptr("grp_edit"),
	})
	if err != nil {
		t.Fatalf("editing target Query: %v", err)
	}
	requireOrderedIDs(t, "editing target", topicIDs(editingResult.Items), "k_edit")

	includeChat, err := alice.Query(ctx, store.QueryTopicsParams{IncludeTriggers: []string{"chat"}})
	if err != nil {
		t.Fatalf("include triggers: %v", err)
	}
	requireOrderedIDs(t, "include chat", topicIDs(includeChat.Items), "b_fav_new")
	excludeChat, err := alice.Query(ctx, store.QueryTopicsParams{ExcludeTriggers: []string{"chat"}})
	if err != nil {
		t.Fatalf("exclude triggers: %v", err)
	}
	requireOrderedIDs(t, "exclude chat", topicIDs(excludeChat.Items),
		"a_fav_old", "c_plain_new", "d_tie_a", "e_tie_b")
	triggersCron, err := alice.Query(ctx, store.QueryTopicsParams{Triggers: []string{"cron"}})
	if err != nil {
		t.Fatalf("triggers cron: %v", err)
	}
	requireOrderedIDs(t, "triggers cron", topicIDs(triggersCron.Items), "e_tie_b")
	bothTriggerFilters, err := alice.Query(ctx, store.QueryTopicsParams{
		IncludeTriggers: []string{"chat"},
		ExcludeTriggers: []string{"chat"},
	})
	if err != nil {
		t.Fatalf("include+exclude triggers: %v", err)
	}
	requireOrderedIDs(t, "include wins over exclude", topicIDs(bothTriggerFilters.Items), "b_fav_new")

	statusResult, err := alice.Query(ctx, store.QueryTopicsParams{
		Statuses: []string{"failed", "waitingForHuman"},
	})
	if err != nil {
		t.Fatalf("statuses filter: %v", err)
	}
	requireOrderedIDs(t, "statuses filter", topicIDs(statusResult.Items), "b_fav_new", "a_fav_old")
	excludeStatusResult, err := alice.Query(ctx, store.QueryTopicsParams{
		ExcludeStatuses: []string{"completed"},
	})
	if err != nil {
		t.Fatalf("exclude statuses: %v", err)
	}
	requireOrderedIDs(t, "exclude completed", topicIDs(excludeStatusResult.Items),
		"b_fav_new", "a_fav_old", "c_plain_new", "d_tie_a")

	openedResult, err := alice.Query(ctx, store.QueryTopicsParams{
		OpenedByTopicID: ptr("parent"),
	})
	if err != nil {
		t.Fatalf("openedByTopicId: %v", err)
	}
	requireIDSet(t, "openedByTopicId", topicIDs(openedResult.Items), "child_a", "child_b")
	openedEmptyAgents, err := alice.Query(ctx, store.QueryTopicsParams{
		OpenedByTopicID:  ptr("parent"),
		OpenedByAgentIDs: []string{},
	})
	if err != nil {
		t.Fatalf("openedByAgentIds empty: %v", err)
	}
	requireOrderedIDs(t, "openedByAgentIds empty",
		topicIDs(openedEmptyAgents.Items), "child_b")
	openedAgents, err := alice.Query(ctx, store.QueryTopicsParams{
		OpenedByTopicID:  ptr("parent"),
		OpenedByAgentIDs: []string{"agt_1"},
	})
	if err != nil {
		t.Fatalf("openedByAgentIds agt_1: %v", err)
	}
	requireIDSet(t, "openedByAgentIds agt_1", topicIDs(openedAgents.Items), "child_a", "child_b")
	openedOtherAgents, err := alice.Query(ctx, store.QueryTopicsParams{
		OpenedByTopicID:  ptr("parent"),
		OpenedByAgentIDs: []string{"agt_2"},
	})
	if err != nil {
		t.Fatalf("openedByAgentIds agt_2: %v", err)
	}
	requireOrderedIDs(t, "openedByAgentIds agt_2",
		topicIDs(openedOtherAgents.Items), "child_b")
	openedNarrowAgent, err := alice.Query(ctx, store.QueryTopicsParams{
		OpenedByTopicID: ptr("parent"),
		AgentID:         ptr("agt_1"),
	})
	if err != nil {
		t.Fatalf("openedByTopicId agent narrow: %v", err)
	}
	requireOrderedIDs(t, "openedByTopicId agent narrow",
		topicIDs(openedNarrowAgent.Items), "child_a")
}

func TestTopicStoreQueryStatusSortAndPagination(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	base := time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return base.Add(time.Duration(minutes) * time.Minute) }
	statuses := []struct {
		id     string
		status *string
		at     time.Time
		fav    bool
	}{
		{"s_waiting", ptr("waitingForHuman"), at(0), false},
		{"s_failed", ptr("failed"), at(1), false},
		{"s_unread", ptr("unread"), at(2), false},
		{"s_running", ptr("running"), at(3), false},
		{"s_scheduled", ptr("scheduled"), at(4), false},
		{"s_null", nil, at(9), false},
		{"s_active", ptr("active"), at(5), false},
		{"s_unknown", ptr("unknown"), at(8), false},
		{"s_completed", ptr("completed"), at(6), false},
		{"s_archived", ptr("archived"), at(7), false},
		{"s_fav_archived", ptr("archived"), at(0), true},
	}
	for _, row := range statuses {
		insertTopicRow(t, topicFixture{
			ID:        row.id,
			UserID:    "alice",
			Favorite:  boolPtr(row.fav),
			Status:    row.status,
			CreatedAt: base,
			UpdatedAt: row.at,
		})
	}
	ctx := testContext(t)
	alice := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})

	sorted, err := alice.Query(ctx, store.QueryTopicsParams{SortBy: "status"})
	if err != nil {
		t.Fatalf("status sort: %v", err)
	}
	requireOrderedIDs(t, "status sort", topicIDs(sorted.Items),
		"s_fav_archived",
		"s_waiting", "s_failed", "s_unread", "s_running", "s_scheduled",
		"s_null", "s_unknown", "s_active",
		"s_completed", "s_archived",
	)
	if sorted.Total != int64(len(statuses)) {
		t.Fatalf("status total = %d, want %d", sorted.Total, len(statuses))
	}

	// Default ordering with explicit ties and pagination.
	resetDatabase(t)
	insertUser(t, "alice")
	for i, id := range []string{"p1", "p2", "p3", "p4", "p5"} {
		fav := i < 2
		updated := base.Add(time.Duration(-i) * time.Minute)
		if i >= 2 {
			updated = base.Add(time.Duration(i) * time.Minute)
		}
		insertTopicRow(t, topicFixture{
			ID: id, UserID: "alice", Title: ptr(id),
			Favorite: boolPtr(fav), CreatedAt: base, UpdatedAt: updated,
		})
	}
	page1, err := alice.Query(ctx, store.QueryTopicsParams{Current: 0, PageSize: 2})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	requireOrderedIDs(t, "page 1", topicIDs(page1.Items), "p1", "p2")
	if page1.Total != 5 {
		t.Fatalf("page 1 total = %d, want 5", page1.Total)
	}
	page2, err := alice.Query(ctx, store.QueryTopicsParams{Current: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	requireOrderedIDs(t, "page 2", topicIDs(page2.Items), "p5", "p4")
	if page2.Total != 5 {
		t.Fatalf("page 2 total = %d, want 5", page2.Total)
	}
	page3, err := alice.Query(ctx, store.QueryTopicsParams{Current: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("page 3: %v", err)
	}
	requireOrderedIDs(t, "page 3", topicIDs(page3.Items), "p3")
	if page3.Total != 5 {
		t.Fatalf("page 3 total = %d, want 5", page3.Total)
	}
	page4, err := alice.Query(ctx, store.QueryTopicsParams{Current: 3, PageSize: 2})
	if err != nil {
		t.Fatalf("page 4: %v", err)
	}
	requireOrderedIDs(t, "page 4 empty", topicIDs(page4.Items))
	if page4.Total != 5 {
		t.Fatalf("page 4 total = %d, want 5", page4.Total)
	}
	if _, err := alice.Query(ctx, store.QueryTopicsParams{Current: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative current error = %v, want ErrInvalidInput", err)
	}
	if _, err := alice.Query(ctx, store.QueryTopicsParams{PageSize: -1}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative page size error = %v, want ErrInvalidInput", err)
	}
	if _, err := alice.Query(ctx, store.QueryTopicsParams{SortBy: "createdAt"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unknown sort error = %v, want ErrInvalidInput", err)
	}
}

func TestTopicStoreQueryWorkspaceScopeAndOnlyMine(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	ws1 := ptr("ws1")
	ws2 := ptr("ws2")
	base := time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return base.Add(time.Duration(minutes) * time.Minute) }

	rows := []topicFixture{
		{ID: "alice_public", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(true), Status: ptr("active"), CreatedAt: base, UpdatedAt: at(1)},
		{ID: "bob_public", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("public"), Favorite: boolPtr(true), Status: ptr("active"), CreatedAt: base, UpdatedAt: at(2)},
		{ID: "alice_private", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("private"), Favorite: boolPtr(false), Status: ptr("active"), CreatedAt: base, UpdatedAt: at(3)},
		{ID: "bob_private", UserID: "bob", WorkspaceID: ws1, Visibility: ptr("private"), Favorite: boolPtr(false), Status: ptr("active"), CreatedAt: base, UpdatedAt: at(4)},
		{ID: "alice_channel", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), Trigger: ptr("channel"), Favorite: boolPtr(true), Status: ptr("active"), CreatedAt: base, UpdatedAt: at(5)},
		{ID: "alice_trashed", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), IsDeleted: boolPtr(true), DeletedAt: timePtr(at(5)), Favorite: boolPtr(true), CreatedAt: base, UpdatedAt: at(5)},
		{ID: "alice_visitor", UserID: "alice", WorkspaceID: ws1, Visibility: ptr("public"), SenderID: ptr("visitor"), Favorite: boolPtr(false), Status: ptr("active"), CreatedAt: base, UpdatedAt: at(6)},
		{ID: "alice_personal", UserID: "alice", Favorite: boolPtr(true), CreatedAt: base, UpdatedAt: at(7)},
		{ID: "carol_ws2", UserID: "carol", WorkspaceID: ws2, Visibility: ptr("public"), Favorite: boolPtr(true), CreatedAt: base, UpdatedAt: at(8)},
	}
	for _, row := range rows {
		insertTopicRow(t, row)
	}

	ctx := testContext(t)
	aliceWS := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice", WorkspaceID: ws1})
	bobWS := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "bob", WorkspaceID: ws1})
	aliceWSVisitor := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice", WorkspaceID: ws1, IncludeShareVisitor: true,
	})

	aliceResult, err := aliceWS.Query(ctx, store.QueryTopicsParams{})
	if err != nil {
		t.Fatalf("alice ws Query: %v", err)
	}
	requireOrderedIDs(t, "alice ws query", topicIDs(aliceResult.Items),
		"bob_public", "alice_public", "alice_private")
	bobResult, err := bobWS.Query(ctx, store.QueryTopicsParams{})
	if err != nil {
		t.Fatalf("bob ws Query: %v", err)
	}
	requireOrderedIDs(t, "bob ws query", topicIDs(bobResult.Items),
		"bob_public", "alice_public", "bob_private")
	onlyMine, err := aliceWS.Query(ctx, store.QueryTopicsParams{OnlyMine: true})
	if err != nil {
		t.Fatalf("alice ws onlyMine: %v", err)
	}
	requireOrderedIDs(t, "alice ws onlyMine", topicIDs(onlyMine.Items),
		"alice_public", "alice_private")
	visitorResult, err := aliceWSVisitor.Query(ctx, store.QueryTopicsParams{})
	if err != nil {
		t.Fatalf("alice ws visitor Query: %v", err)
	}
	requireIDSet(t, "alice ws visitor", topicIDs(visitorResult.Items),
		"bob_public", "alice_public", "alice_private", "alice_visitor")
}
