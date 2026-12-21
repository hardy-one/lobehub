package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestMessageStoreAnalyticsSearchAndPayloads(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertTopicRow(t, topicFixture{ID: "tpc_a", UserID: "alice", Title: ptr("Alpha Topic")})
	insertTopicRow(t, topicFixture{ID: "tpc_b", UserID: "bob"})
	ctx := testContext(t)
	fixed := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	alice := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "alice", Clock: fixedClock(fixed)})
	bob := store.NewMessageStore(testDB, store.MessageStoreOptions{UserID: "bob", Clock: fixedClock(fixed)})
	seedExtraMessages(t, alice, bob)
	count, err := alice.Count(ctx, store.MessageAnalyticsFilters{TopicID: ptr("tpc_a")})
	if err != nil || count != 4 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if bobCount, err := bob.Count(ctx, store.MessageAnalyticsFilters{TopicID: ptr("tpc_a")}); err != nil || bobCount != 0 {
		t.Fatalf("bob count = %d, %v", bobCount, err)
	}
	byTopic, err := alice.CountByTopic(ctx, store.MessageAnalyticsFilters{})
	if err != nil || len(byTopic) != 1 || byTopic[0].TopicID != "tpc_a" || byTopic[0].Count != 4 {
		t.Fatalf("countByTopic = %#v, %v", byTopic, err)
	}
	words, err := alice.CountWords(ctx, nil, nil, nil, nil)
	if err != nil || words <= 0 {
		t.Fatalf("countWords = %d, %v", words, err)
	}
	stats, err := alice.TopicStats(ctx, store.MessageAnalyticsFilters{})
	if err != nil || stats.Topics != 1 || stats.TotalMessages != 4 {
		t.Fatalf("topicStats = %#v, %v", stats, err)
	}
	ranks, err := alice.RankModels(ctx, 10)
	if err != nil || len(ranks) != 2 || ranks[0].ID != "gpt" || ranks[0].Count != 2 {
		t.Fatalf("rankModels = %#v, %v", ranks, err)
	}
	heatmaps, err := alice.GetHeatmaps(ctx)
	if err != nil || len(heatmaps) == 0 {
		t.Fatalf("heatmaps = %d, %v", len(heatmaps), err)
	}
	tokens, err := alice.GetTokenHeatmaps(ctx)
	if err != nil || len(tokens) != len(heatmaps) {
		t.Fatalf("token heatmaps = %d, %v", len(tokens), err)
	}
	foundTokenDay := false
	for _, point := range tokens {
		if point.Date == "2026-05-01" && point.Count == 10 && point.Level == 4 {
			foundTokenDay = true
		}
	}
	if !foundTokenDay {
		t.Fatalf("token heatmap missing day: %#v", tokens)
	}
	all, err := alice.ListAll(ctx, store.MessageAnalyticsListParams{PageSize: 2})
	if err != nil || all.Total != 4 || len(all.Items) != 2 || all.Items[0].ID != "m4" {
		t.Fatalf("listAll = %#v, %v", all, err)
	}
	matches, err := alice.SearchInTopic(ctx, "tpc_a", "needle", 0)
	if err != nil || len(matches) != 3 || matches[0].ID != "m1" || matches[0].Snippet == "" {
		t.Fatalf("searchInTopic = %#v, %v", matches, err)
	}
	found, err := alice.SearchMessages(ctx, "needle")
	if err != nil || len(found) != 3 {
		t.Fatalf("searchMessages = %d, %v", len(found), err)
	}
	if bobFound, err := bob.SearchMessages(ctx, "needle"); err != nil || len(bobFound) != 0 {
		t.Fatalf("bob search = %d, %v", len(bobFound), err)
	}
	keyword, err := alice.SearchByKeyword(ctx, store.MessageKeywordSearchParams{Keyword: "needle", Limit: 2})
	if err != nil || len(keyword.Items) != 2 || !keyword.HasMore || keyword.Items[0].Snippet == "" || keyword.Items[0].TopicTitle == nil {
		t.Fatalf("searchByKeyword = %#v, %v", keyword, err)
	}
	exact, err := alice.SearchByKeyword(ctx, store.MessageKeywordSearchParams{Keyword: "NEEDLE", Exact: true})
	if err != nil || len(exact.Items) != 1 || exact.Items[0].ID != "m2" {
		t.Fatalf("exact search = %#v, %v", exact, err)
	}
	execSQL(t, `INSERT INTO messages (id, role, content, user_id, topic_id, parent_id, created_at, updated_at, accessed_at) VALUES ('m8', 'tool', 'tool payload', 'alice', 'tpc_a', 'm2', '2026-05-01 10:01:30+00', '2026-05-01 10:01:30+00', '2026-05-01 10:01:30+00')`)
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, type, api_name, arguments, identifier, state, intervention, user_id) VALUES ('m8', 'call_x', 'default', 'api', '{"k":1}', 'ident', '{"s":1}'::jsonb, '{"status":"pending"}'::jsonb, 'alice')`)
	reasonings, err := alice.FindReasonings(ctx, []string{"m1", "m2"})
	if err != nil || len(reasonings) != 1 || reasonings["m2"] == nil {
		t.Fatalf("reasonings = %#v, %v", reasonings, err)
	}
	payloads, err := alice.GetToolResultPayloads(ctx, []string{"m1", "m8", "missing"})
	if err != nil || len(payloads) != 2 || payloads[1].ID != "m8" || payloads[1].Content != "tool payload" || payloads[1].PluginState == nil {
		t.Fatalf("payloads = %#v, %v", payloads, err)
	}
	revision, statuses, err := alice.GetInterventionSnapshot(ctx, "tpc_a", []string{"m8", "m1"})
	if err != nil || revision == "" || len(statuses) != 2 || statuses[0].Status == nil || *statuses[0].Status != "pending" || statuses[1].Status != nil {
		t.Fatalf("snapshot = %q %#v %v", revision, statuses, err)
	}
	origin, err := alice.GetMessageOrigin(ctx, "m2")
	if err != nil || origin == nil || origin.ID != "m2" {
		t.Fatalf("origin = %#v, %v", origin, err)
	}
	if missingOrigin, err := bob.GetMessageOrigin(ctx, "m2"); err != nil || missingOrigin != nil {
		t.Fatalf("bob origin = %#v, %v", missingOrigin, err)
	}
	insertSession(t, "ses_a", "alice", nil)
	for _, id := range []string{"m9", "m10"} {
		if _, err := alice.Create(ctx, store.CreateMessageInput{ID: id, Role: "user", SessionID: ptr("ses_a")}); err != nil {
			t.Fatalf("create session message: %v", err)
		}
	}
	deleted, err := alice.RemoveMessagesByAssistant(ctx, nil, ptr("ses_a"), nil, nil)
	if err != nil || deleted != 2 {
		t.Fatalf("RemoveMessagesByAssistant = %d, %v", deleted, err)
	}
	if bobDeleted, err := bob.RemoveMessagesByAssistant(ctx, nil, ptr("ses_a"), nil, nil); err != nil || bobDeleted != 0 {
		t.Fatalf("bob RemoveMessagesByAssistant = %d, %v", bobDeleted, err)
	}
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	if _, err := alice.Create(ctx, store.CreateMessageInput{ID: "m11", Role: "user", GroupID: ptr("grp_a")}); err != nil {
		t.Fatalf("create group message: %v", err)
	}
	if groupDeleted, err := alice.RemoveMessagesByGroup(ctx, "grp_a", nil); err != nil || groupDeleted != 1 {
		t.Fatalf("RemoveMessagesByGroup = %d, %v", groupDeleted, err)
	}
	_ = errors.Is
}
