package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestTopicHandlerCRUDRoundTrip(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertSession(t, "ses_a", "alice", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertProject(t, "prj_a", "alice", nil)
	insertProjectDirectory(t, testProjectDirectoryID, "prj_a", nil)

	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client

	completedAt := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	created := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:                     "First topic",
		Favorite:                  boolPtr(true),
		SessionId:                 strPtr("ses_a"),
		Content:                   strPtr("hello"),
		EditorData:                mustValue(t, map[string]any{"blocks": []any{"x"}}),
		AgentId:                   strPtr("agt_a"),
		GroupId:                   strPtr("grp_a"),
		ProjectId:                 strPtr("prj_a"),
		ProjectWorkingDirectoryId: strPtr(testProjectDirectoryID),
		ClientId:                  strPtr("client-1"),
		Description:               strPtr("description"),
		HistorySummary:            strPtr("summary"),
		Metadata: mustStruct(t, map[string]any{
			"reasoningConfig":   map[string]any{"effort": "high"},
			"onboardingSession": map[string]any{"step": "one"},
		}),
		Trigger:           strPtr("chat"),
		Mode:              strPtr("default"),
		Status:            topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_UNREAD),
		CompletedAt:       protoTime(completedAt),
		TotalCost:         floatPtr(1.25),
		TotalInputTokens:  int64Ptr(10),
		TotalOutputTokens: int64Ptr(20),
		TotalTokens:       int64Ptr(30),
		Cost:              mustStruct(t, map[string]any{"total": 1.25}),
		Usage:             mustStruct(t, map[string]any{"calls": 2}),
		Model:             strPtr("gpt-4o"),
		Provider:          strPtr("openai"),
		Visibility:        topicVisibilityPtr(conversationv1.TopicVisibility_TOPIC_VISIBILITY_PRIVATE),
	})

	if !strings.HasPrefix(created.GetId(), "tpc_") || len(created.GetId()) != 16 {
		t.Fatalf("generated id = %q, want tpc_<12>", created.GetId())
	}
	if created.GetUserId() != "alice" || created.WorkspaceId != nil {
		t.Fatalf("ownership = user %q workspace %v", created.GetUserId(), created.WorkspaceId)
	}
	if !created.GetFavorite() || created.GetTitle() != "First topic" {
		t.Fatalf("title/favorite = %q/%v", created.GetTitle(), created.GetFavorite())
	}
	if created.GetSessionId() != "ses_a" || created.GetAgentId() != "agt_a" ||
		created.GetGroupId() != "grp_a" || created.GetProjectId() != "prj_a" ||
		created.GetProjectWorkingDirectoryId() != testProjectDirectoryID {
		t.Fatalf("references did not round-trip: %#v", created)
	}
	if created.GetClientId() != "client-1" || created.GetDescription() != "description" ||
		created.GetHistorySummary() != "summary" || created.GetTrigger() != "chat" ||
		created.GetMode() != "default" || created.GetModel() != "gpt-4o" ||
		created.GetProvider() != "openai" {
		t.Fatalf("scalar columns did not round-trip: %#v", created)
	}
	if created.GetStatus() != conversationv1.TopicStatus_TOPIC_STATUS_UNREAD {
		t.Fatalf("status = %v, want unread", created.Status)
	}
	if created.GetVisibility() != conversationv1.TopicVisibility_TOPIC_VISIBILITY_PRIVATE {
		t.Fatalf("visibility = %v, want private", created.Visibility)
	}
	if created.GetMetadata().AsMap()["reasoningConfig"] == nil ||
		created.GetMetadata().AsMap()["onboardingSession"] == nil {
		t.Fatalf("metadata did not round-trip: %v", created.GetMetadata().AsMap())
	}
	if created.GetEditorData().AsInterface() == nil ||
		created.GetCost().AsMap()["total"] != 1.25 ||
		created.GetUsage().AsMap()["calls"] != float64(2) {
		t.Fatalf("json columns did not round-trip: editor=%v cost=%v usage=%v",
			created.GetEditorData(), created.GetCost(), created.GetUsage())
	}
	if created.GetCompletedAt() == nil || !created.GetCompletedAt().AsTime().Equal(completedAt) {
		t.Fatalf("completedAt = %v, want %v", created.GetCompletedAt(), completedAt)
	}
	if created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil || created.GetAccessedAt() == nil {
		t.Fatalf("timestamps missing: %v / %v / %v", created.CreatedAt, created.UpdatedAt, created.AccessedAt)
	}
	if created.DeletedAt != nil || created.IsDeleted != nil {
		t.Fatalf("new row has soft-delete state: deleted_at=%v is_deleted=%v", created.DeletedAt, created.IsDeleted)
	}

	// Defaults: favorite=false, status/visibility/metadata unset.
	defaults := createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "Defaults"})
	if defaults.GetFavorite() || defaults.Status != nil || defaults.Visibility != nil ||
		defaults.Metadata != nil || defaults.EditorData != nil ||
		defaults.Cost != nil || defaults.Usage != nil {
		t.Fatalf("create defaults not preserved: %#v", defaults)
	}
	if defaults.UserId != "alice" || defaults.SessionId != nil {
		t.Fatalf("default ownership/session = %q/%v", defaults.UserId, defaults.SessionId)
	}

	// GetTopicDetail returns the same row.
	gotResp, err := client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: created.GetId()}))
	if err != nil {
		t.Fatalf("GetTopicDetail: %v", err)
	}
	got := gotResp.Msg.Topic
	if got.GetTitle() != "First topic" || got.GetStatus() != conversationv1.TopicStatus_TOPIC_STATUS_UNREAD ||
		!got.GetFavorite() || got.GetMetadata().AsMap()["reasoningConfig"] == nil {
		t.Fatalf("GetTopicDetail mismatch: %#v", got)
	}

	// GetTopicsByIds deduplicates and preserves input order; missing omitted.
	byIDs, err := client.GetTopicsByIds(ctx, connect.NewRequest(&conversationv1.GetTopicsByIdsRequest{
		Ids: []string{defaults.GetId(), created.GetId(), defaults.GetId(), "tpc_missing"},
	}))
	if err != nil {
		t.Fatalf("GetTopicsByIds: %v", err)
	}
	if len(byIDs.Msg.Topics) != 2 ||
		byIDs.Msg.Topics[0].GetId() != defaults.GetId() ||
		byIDs.Msg.Topics[1].GetId() != created.GetId() {
		t.Fatalf("GetTopicsByIds order = %v", byIDs.Msg.Topics)
	}

	// Update every mutable field, including explicit clears.
	updated, err := client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
		Id: created.GetId(),
		Value: &conversationv1.TopicUpdateValue{
			Title:                     &conversationv1.NullableString{Value: strPtr("Updated title")},
			Favorite:                  &conversationv1.NullableBool{Value: boolPtr(false)},
			SessionId:                 &conversationv1.NullableString{},
			Content:                   &conversationv1.NullableString{Value: strPtr("new content")},
			EditorData:                &conversationv1.NullableValue{Value: mustValue(t, map[string]any{"blocks": []any{"y"}})},
			GroupId:                   &conversationv1.NullableString{},
			ProjectId:                 &conversationv1.NullableString{},
			ProjectWorkingDirectoryId: &conversationv1.NullableString{},
			ClientId:                  &conversationv1.NullableString{Value: strPtr("client-2")},
			Description:               &conversationv1.NullableString{Value: strPtr("new description")},
			HistorySummary:            &conversationv1.NullableString{Value: strPtr("new summary")},
			Metadata:                  &conversationv1.NullableStruct{Value: mustStruct(t, map[string]any{"fresh": "metadata"})},
			Trigger:                   &conversationv1.NullableString{Value: strPtr("api")},
			Mode:                      &conversationv1.NullableString{Value: strPtr("test")},
			Status: &conversationv1.NullableTopicStatus{
				Value: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
			},
			CompletedAt:       &conversationv1.NullableTimestamp{},
			TotalCost:         &conversationv1.NullableDouble{Value: floatPtr(2.5)},
			TotalInputTokens:  &conversationv1.NullableInt64{Value: int64Ptr(100)},
			TotalOutputTokens: &conversationv1.NullableInt64{Value: int64Ptr(200)},
			TotalTokens:       &conversationv1.NullableInt64{Value: int64Ptr(300)},
			Cost:              &conversationv1.NullableStruct{Value: mustStruct(t, map[string]any{"total": 2.5})},
			Usage:             &conversationv1.NullableStruct{Value: mustStruct(t, map[string]any{"calls": 4})},
			Model:             &conversationv1.NullableString{Value: strPtr("claude-sonnet")},
			Provider:          &conversationv1.NullableString{Value: strPtr("anthropic")},
			Visibility: &conversationv1.NullableTopicVisibility{
				Value: topicVisibilityPtr(conversationv1.TopicVisibility_TOPIC_VISIBILITY_PUBLIC),
			},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateTopic: %v", err)
	}
	rec := updated.Msg.Topic
	if rec.GetTitle() != "Updated title" || rec.GetFavorite() ||
		rec.GetSessionId() != "" || rec.GetGroupId() != "" ||
		rec.GetProjectId() != "" || rec.GetProjectWorkingDirectoryId() != "" ||
		rec.GetCompletedAt() != nil {
		t.Fatalf("cleared fields did not update: %#v", rec)
	}
	if rec.SessionId != nil || rec.GroupId != nil || rec.ProjectId != nil ||
		rec.ProjectWorkingDirectoryId != nil || rec.CompletedAt != nil {
		t.Fatalf("cleared fields are still present: %#v", rec)
	}
	if rec.GetContent() != "new content" || rec.GetDescription() != "new description" ||
		rec.GetHistorySummary() != "new summary" || rec.GetTrigger() != "api" ||
		rec.GetMode() != "test" || rec.GetModel() != "claude-sonnet" ||
		rec.GetProvider() != "anthropic" || rec.GetClientId() != "client-2" {
		t.Fatalf("updated scalars mismatch: %#v", rec)
	}
	if rec.GetStatus() != conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE ||
		rec.GetVisibility() != conversationv1.TopicVisibility_TOPIC_VISIBILITY_PUBLIC {
		t.Fatalf("status/visibility = %v/%v", rec.Status, rec.Visibility)
	}
	if rec.GetMetadata().AsMap()["fresh"] != "metadata" || rec.GetMetadata().AsMap()["reasoningConfig"] != nil {
		t.Fatalf("metadata replace mismatch: %v", rec.GetMetadata().AsMap())
	}
	if rec.GetTotalCost() != 2.5 || rec.GetTotalInputTokens() != 100 ||
		rec.GetTotalOutputTokens() != 200 || rec.GetTotalTokens() != 300 {
		t.Fatalf("usage rollup mismatch: %#v", rec)
	}

	// UpdateTopicMetadata merges without advancing updated_at.
	beforeMeta, err := client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: created.GetId()}))
	if err != nil {
		t.Fatalf("GetTopicDetail before metadata: %v", err)
	}
	updatedAtBefore := beforeMeta.Msg.Topic.GetUpdatedAt().AsTime()
	_, err = client.UpdateTopicMetadata(ctx, connect.NewRequest(&conversationv1.UpdateTopicMetadataRequest{
		Id: created.GetId(),
		Metadata: mustStruct(t, map[string]any{
			"added":             "value",
			"onboardingSession": map[string]any{"step": "two"},
		}),
	}))
	if err != nil {
		t.Fatalf("UpdateTopicMetadata: %v", err)
	}
	afterMeta, err := client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: created.GetId()}))
	if err != nil {
		t.Fatalf("GetTopicDetail after metadata: %v", err)
	}
	meta := afterMeta.Msg.Topic.GetMetadata().AsMap()
	if meta["fresh"] != "metadata" || meta["added"] != "value" {
		t.Fatalf("merged metadata = %v", meta)
	}
	if afterMeta.Msg.Topic.GetUpdatedAt().AsTime() != updatedAtBefore {
		t.Fatalf("UpdateTopicMetadata advanced updated_at: %v -> %v",
			updatedAtBefore, afterMeta.Msg.Topic.GetUpdatedAt().AsTime())
	}

	// BatchCreateTopics keeps input order and writes all rows.
	batch, err := client.BatchCreateTopics(ctx, connect.NewRequest(&conversationv1.BatchCreateTopicsRequest{
		Inputs: []*conversationv1.TopicCreateInput{
			{Title: "Batch A"},
			{Title: "Batch B", Favorite: boolPtr(true)},
		},
	}))
	if err != nil {
		t.Fatalf("BatchCreateTopics: %v", err)
	}
	if len(batch.Msg.Topics) != 2 || batch.Msg.Topics[0].GetTitle() != "Batch A" ||
		batch.Msg.Topics[1].GetTitle() != "Batch B" || !batch.Msg.Topics[1].GetFavorite() {
		t.Fatalf("BatchCreateTopics result = %#v", batch.Msg.Topics)
	}

	// MarkTopicRead only clears unread rows and returns NotFound when invisible.
	unread := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:  "Unread",
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_UNREAD),
	})
	readResp, err := client.MarkTopicRead(ctx, connect.NewRequest(&conversationv1.MarkTopicReadRequest{Id: unread.GetId()}))
	if err != nil {
		t.Fatalf("MarkTopicRead: %v", err)
	}
	if !readResp.Msg.GetCleared() || readResp.Msg.Topic.GetStatus() != conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE {
		t.Fatalf("MarkTopicRead cleared=%v status=%v", readResp.Msg.GetCleared(), readResp.Msg.Topic.GetStatus())
	}
	noopResp, err := client.MarkTopicRead(ctx, connect.NewRequest(&conversationv1.MarkTopicReadRequest{Id: unread.GetId()}))
	if err != nil {
		t.Fatalf("MarkTopicRead no-op: %v", err)
	}
	if noopResp.Msg.GetCleared() || noopResp.Msg.Topic != nil {
		t.Fatalf("MarkTopicRead no-op = %#v", noopResp.Msg)
	}
	_, err = client.MarkTopicRead(ctx, connect.NewRequest(&conversationv1.MarkTopicReadRequest{Id: "tpc_missing"}))
	requireCode(t, err, connect.CodeNotFound)

	// DeleteTopic hard-deletes and reports NotFound afterwards.
	delResp, err := client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: unread.GetId()}))
	if err != nil {
		t.Fatalf("DeleteTopic: %v", err)
	}
	if delResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteTopic deleted = %d, want 1", delResp.Msg.GetDeleted())
	}
	_, err = client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: unread.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: unread.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	// Error mapping: client_id conflict, id conflict, missing reference, invisible update.
	conflictInput := func(title string) *conversationv1.TopicCreateInput {
		return &conversationv1.TopicCreateInput{Title: title, ClientId: strPtr("dup-client")}
	}
	createTopicForTest(t, client, conflictInput("Dup 1"))
	_, err = client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{Input: conflictInput("Dup 2")}))
	conflictErr := requireCode(t, err, connect.CodeAlreadyExists)
	if !strings.Contains(conflictErr.Message(), "client id") || strings.Contains(strings.ToLower(conflictErr.Message()), "sql") {
		t.Fatalf("client id conflict message = %q", conflictErr.Message())
	}
	_, err = client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
		Input: &conversationv1.TopicCreateInput{Id: strPtr(created.GetId()), Title: "Duplicate id"},
	}))
	idConflictErr := requireCode(t, err, connect.CodeAlreadyExists)
	if !strings.Contains(idConflictErr.Message(), "topic id") {
		t.Fatalf("id conflict message = %q", idConflictErr.Message())
	}
	_, err = client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
		Input: &conversationv1.TopicCreateInput{Title: "Bad ref", SessionId: strPtr("ses_missing")},
	}))
	refErr := requireCode(t, err, connect.CodeNotFound)
	if !strings.Contains(refErr.Message(), "referenced record") {
		t.Fatalf("reference error message = %q", refErr.Message())
	}
	_, err = client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
		Input: &conversationv1.TopicCreateInput{Title: "Bad agent", AgentId: strPtr("agt_missing")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = client.CreateTopic(ctx, connect.NewRequest(&conversationv1.CreateTopicRequest{
		Input: &conversationv1.TopicCreateInput{Title: "Bad group", GroupId: strPtr("grp_missing")},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Cross-user/invisible update/delete/metadata/read return NotFound.
	bobServer := startTopicServer(t, testDB, testActor(t, "bob", ""))
	_, err = bobServer.client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
		Id:    created.GetId(),
		Value: &conversationv1.TopicUpdateValue{Title: &conversationv1.NullableString{Value: strPtr("hack")}},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobServer.client.UpdateTopicMetadata(ctx, connect.NewRequest(&conversationv1.UpdateTopicMetadataRequest{
		Id:       created.GetId(),
		Metadata: mustStruct(t, map[string]any{"hack": true}),
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobServer.client.MarkTopicRead(ctx, connect.NewRequest(&conversationv1.MarkTopicReadRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobServer.client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobServer.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestTopicHandlerGetTopicsFiltersSortPagination(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertSession(t, "ses_a", "alice", nil)
	insertSession(t, "ses_b", "alice", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertAgent(t, "agt_b", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")

	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client
	pause := func() { time.Sleep(1500 * time.Microsecond) }

	t1 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:    "t1",
		AgentId:  strPtr("agt_a"),
		Status:   topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
		Trigger:  strPtr("chat"),
		Metadata: mustStruct(t, map[string]any{"openedBy": map[string]any{"topicId": "parent"}}),
	})
	pause()
	t2 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:    "t2",
		Favorite: boolPtr(true),
		AgentId:  strPtr("agt_b"),
		Status:   topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_UNREAD),
		Trigger:  strPtr("cron"),
	})
	pause()
	t3 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:     "t3",
		SessionId: strPtr("ses_a"),
		Status:    topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_COMPLETED),
		Trigger:   strPtr("chat"),
	})
	pause()
	t4 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:   "t4",
		GroupId: strPtr("grp_a"),
		Status:  topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_WAITING_FOR_HUMAN),
	})
	pause()
	t5 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:  "t5",
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_SCHEDULED),
	})
	// Child topics of "parent": one with an agent, one without, one detached.
	tChildAgent := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:    "child agent",
		AgentId:  strPtr("agt_b"),
		Metadata: mustStruct(t, map[string]any{"openedBy": map[string]any{"topicId": "parent"}}),
	})
	tChildNull := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:    "child null",
		Metadata: mustStruct(t, map[string]any{"openedBy": map[string]any{"topicId": "parent"}}),
	})
	tDetached := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title: "child detached",
		Metadata: mustStruct(t, map[string]any{
			"openedBy": map[string]any{"topicId": "parent", "detachedAt": "2026-01-01T00:00:00Z"},
		}),
	})

	ids := func(topics []*conversationv1.Topic) []string {
		out := make([]string, len(topics))
		for i, topic := range topics {
			out[i] = topic.GetId()
		}
		return out
	}
	requireIDs := func(label string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", label, got, want)
			}
		}
	}

	// Default containerless branch, favorite first, then updated_at DESC.
	resp, err := client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{}))
	if err != nil {
		t.Fatalf("GetTopics default: %v", err)
	}
	requireIDs("default containerless", ids(resp.Msg.Items), []string{
		t2.GetId(), tDetached.GetId(), tChildNull.GetId(), tChildAgent.GetId(), t5.GetId(), t1.GetId(),
	})
	if resp.Msg.Total != 6 {
		t.Fatalf("default total = %d, want 6", resp.Msg.Total)
	}

	// Container branch: session_id = $ OR group_id = $.
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		ContainerId: strPtr("ses_a"),
	}))
	if err != nil {
		t.Fatalf("GetTopics container: %v", err)
	}
	requireIDs("container ses_a", ids(resp.Msg.Items), []string{t3.GetId()})

	// Group branch.
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		GroupId: strPtr("grp_a"),
	}))
	if err != nil {
		t.Fatalf("GetTopics group: %v", err)
	}
	requireIDs("group", ids(resp.Msg.Items), []string{t4.GetId()})

	// Agent branch plus isInbox/legacy expansion.
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		AgentId: strPtr("agt_a"),
	}))
	if err != nil {
		t.Fatalf("GetTopics agent: %v", err)
	}
	requireIDs("agent", ids(resp.Msg.Items), []string{t1.GetId()})

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		AgentId:         strPtr("agt_a"),
		IsInbox:         true,
		LegacySessionId: strPtr("ses_a"),
	}))
	if err != nil {
		t.Fatalf("GetTopics agent inbox: %v", err)
	}
	// Agent agt_a (t1), legacy session ses_a with null agent (t3), and inbox
	// null-session/group/agent rows (t5, child agent/null, detached child...).
	gotSet := map[string]bool{}
	for _, id := range ids(resp.Msg.Items) {
		gotSet[id] = true
	}
	for _, want := range []string{t1.GetId(), t3.GetId(), t5.GetId(), tDetached.GetId(), tChildNull.GetId()} {
		if !gotSet[want] {
			t.Fatalf("agent inbox query missing %s: %v", want, ids(resp.Msg.Items))
		}
	}
	if gotSet[t2.GetId()] || gotSet[t4.GetId()] {
		t.Fatalf("agent inbox query included non-matching rows: %v", ids(resp.Msg.Items))
	}

	// OpenedBy branch and openedByAgentIds presence semantics.
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		OpenedByTopicId: strPtr("parent"),
	}))
	if err != nil {
		t.Fatalf("GetTopics openedBy: %v", err)
	}
	requireIDs("openedBy", ids(resp.Msg.Items), []string{tChildNull.GetId(), tChildAgent.GetId(), t1.GetId()})

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		OpenedByTopicId:  strPtr("parent"),
		OpenedByAgentIds: &conversationv1.TopicStringList{},
		ExcludeTriggers:  []string{"cron"},
	}))
	if err != nil {
		t.Fatalf("GetTopics openedBy empty agents: %v", err)
	}
	requireIDs("openedBy empty agents", ids(resp.Msg.Items), []string{tChildNull.GetId()})

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		OpenedByTopicId:  strPtr("parent"),
		OpenedByAgentIds: &conversationv1.TopicStringList{Values: []string{"agt_a"}},
	}))
	if err != nil {
		t.Fatalf("GetTopics openedBy agents: %v", err)
	}
	requireIDs("openedBy agents", ids(resp.Msg.Items), []string{tChildNull.GetId(), t1.GetId()})

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		OpenedByTopicId:  strPtr("parent"),
		OpenedByAgentIds: &conversationv1.TopicStringList{Values: []string{"agt_b"}},
	}))
	if err != nil {
		t.Fatalf("GetTopics openedBy agt_b: %v", err)
	}
	requireIDs("openedBy agt_b", ids(resp.Msg.Items), []string{tChildNull.GetId(), tChildAgent.GetId()})

	// Trigger/status/favorite filters on the containerless branch.
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		IncludeTriggers: []string{"chat"},
	}))
	if err != nil {
		t.Fatalf("include triggers: %v", err)
	}
	requireIDs("include triggers", ids(resp.Msg.Items), []string{t1.GetId()})

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		ExcludeTriggers: []string{"chat"},
	}))
	if err != nil {
		t.Fatalf("exclude triggers: %v", err)
	}
	requireIDs("exclude triggers", ids(resp.Msg.Items), []string{
		t2.GetId(), tDetached.GetId(), tChildNull.GetId(), tChildAgent.GetId(), t5.GetId(),
	})

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		Triggers: []string{"cron"},
	}))
	if err != nil {
		t.Fatalf("triggers: %v", err)
	}
	requireIDs("triggers", ids(resp.Msg.Items), []string{t2.GetId()})

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		ExcludeStatuses: []conversationv1.TopicStatus{conversationv1.TopicStatus_TOPIC_STATUS_UNREAD},
	}))
	if err != nil {
		t.Fatalf("exclude statuses: %v", err)
	}
	excluded := map[string]bool{}
	for _, id := range ids(resp.Msg.Items) {
		excluded[id] = true
	}
	if excluded[t2.GetId()] {
		t.Fatalf("exclude statuses kept unread t2: %v", ids(resp.Msg.Items))
	}
	if len(resp.Msg.Items) != 5 {
		t.Fatalf("exclude statuses count = %d, want 5 (NULL retained): %v", len(resp.Msg.Items), ids(resp.Msg.Items))
	}

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		Statuses: []conversationv1.TopicStatus{conversationv1.TopicStatus_TOPIC_STATUS_SCHEDULED},
	}))
	if err != nil {
		t.Fatalf("statuses: %v", err)
	}
	requireIDs("statuses", ids(resp.Msg.Items), []string{t5.GetId()})

	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		Favorite: boolPtr(true),
	}))
	if err != nil {
		t.Fatalf("favorite: %v", err)
	}
	requireIDs("favorite", ids(resp.Msg.Items), []string{t2.GetId()})

	// Pagination and total.
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		Current:  int32Ptr(0),
		PageSize: int32Ptr(2),
	}))
	if err != nil {
		t.Fatalf("page 0: %v", err)
	}
	requireIDs("page 0", ids(resp.Msg.Items), []string{t2.GetId(), tDetached.GetId()})
	if resp.Msg.Total != 6 {
		t.Fatalf("page 0 total = %d, want 6", resp.Msg.Total)
	}
	pause()
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		Current:  int32Ptr(1),
		PageSize: int32Ptr(2),
	}))
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	requireIDs("page 1", ids(resp.Msg.Items), []string{tChildNull.GetId(), tChildAgent.GetId()})
	if resp.Msg.Total != 6 {
		t.Fatalf("page 1 total = %d, want 6", resp.Msg.Total)
	}
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		Current:  int32Ptr(99),
		PageSize: int32Ptr(2),
	}))
	if err != nil {
		t.Fatalf("page beyond: %v", err)
	}
	if len(resp.Msg.Items) != 0 || resp.Msg.Total != 6 {
		t.Fatalf("page beyond = %d items total %d", len(resp.Msg.Items), resp.Msg.Total)
	}
	resp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		PageSize: int32Ptr(0),
	}))
	if err != nil {
		t.Fatalf("pageSize 0: %v", err)
	}
	if len(resp.Msg.Items) != 6 {
		t.Fatalf("pageSize 0 returned %d items, want default all", len(resp.Msg.Items))
	}

	// sortBy=status ranks waitingForHuman before active even when active is newer.
	pause()
	tWait := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:  "wait",
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_WAITING_FOR_HUMAN),
	})
	pause()
	tActive := createTopicForTest(t, client, &conversationv1.TopicCreateInput{
		Title:  "active",
		Status: topicStatusPtr(conversationv1.TopicStatus_TOPIC_STATUS_ACTIVE),
	})
	respDefault, err := client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		Favorite: boolPtr(false),
	}))
	if err != nil {
		t.Fatalf("get default sort: %v", err)
	}
	if indexOfID(ids(respDefault.Msg.Items), tActive.GetId()) > indexOfID(ids(respDefault.Msg.Items), tWait.GetId()) {
		t.Fatalf("default sort should place newer active before wait: %v", ids(respDefault.Msg.Items))
	}
	respStatus, err := client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{
		Favorite: boolPtr(false),
		SortBy:   topicSortByPtr(conversationv1.TopicQuerySortBy_TOPIC_QUERY_SORT_BY_STATUS),
	}))
	if err != nil {
		t.Fatalf("get status sort: %v", err)
	}
	if indexOfID(ids(respStatus.Msg.Items), tWait.GetId()) > indexOfID(ids(respStatus.Msg.Items), tActive.GetId()) {
		t.Fatalf("status sort should place waitingForHuman before active: %v", ids(respStatus.Msg.Items))
	}
}

func indexOfID(values []string, target string) int {
	for i, value := range values {
		if value == target {
			return i
		}
	}
	return len(values)
}
