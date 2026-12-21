package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestExtraMessageRelationsAndMutationsPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertAPITopic(t, "tpc_a", "alice", nil, nil, nil)
	insertAPITopic(t, "tpc_b", "bob", nil, nil, nil)
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url) VALUES ('file_a', 'alice', 'image/png', 'a.png', 12, 'https://x/a.png')`)
	execSQL(t, `INSERT INTO files (id, user_id, file_type, name, size, url) VALUES ('file_b', 'bob', 'image/png', 'b.png', 12, 'https://x/b.png')`)
	ctx := topicTestContext(t)
	alice := startTopicServer(t, testDB, testActor(t, "alice", "")).client
	bob := startTopicServer(t, testDB, testActor(t, "bob", "")).client
	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	parent := createMessageForTest(t, alice, &conversationv1.MessageCreateInput{
		Id: strPtr("msg_parent"), Role: "assistant", Content: strPtr("Beta NEEDLE"),
		TopicId: strPtr("tpc_a"), Model: strPtr("gpt"), Tools: mustValue(t, []any{map[string]any{"id": "call_1", "arguments": `{"a":1}`}}),
		Metadata: mustStruct(t, map[string]any{"agentSender": map[string]any{"id": "agt_x"}, "keep": "yes"}),
		Usage:    mustStruct(t, map[string]any{"totalTokens": 10}), Reasoning: mustValue(t, map[string]any{"content": "think"}),
		CreatedAt: protoTime(t0.Add(time.Minute)), UpdatedAt: protoTime(t0.Add(time.Minute)),
	})
	tool := createMessageForTest(t, alice, &conversationv1.MessageCreateInput{
		Id: strPtr("msg_tool"), Role: "tool", Content: strPtr("tool payload"),
		TopicId: strPtr("tpc_a"), ParentId: strPtr(parent.GetId()), CreatedAt: protoTime(t0.Add(2 * time.Minute)),
	})
	user := createMessageForTest(t, alice, &conversationv1.MessageCreateInput{
		Id: strPtr("msg_user"), Role: "user", Content: strPtr("alpha needle"),
		TopicId: strPtr("tpc_a"), Model: strPtr("claude"), CreatedAt: protoTime(t0),
	})
	execSQL(t, `INSERT INTO message_plugins (id, tool_call_id, type, api_name, arguments, identifier, state, intervention, user_id)
		VALUES ($1, 'call_1', 'default', 'api', '{"a":1}', 'ident', '{"a":1,"keep":true}'::jsonb, '{"status":"pending"}'::jsonb, 'alice')`, tool.GetId())

	added, err := alice.AddFilesToMessage(ctx, connect.NewRequest(&conversationv1.AddFilesToMessageRequest{Id: tool.GetId(), FileIds: []string{"file_a", "file_a"}}))
	if err != nil || !added.Msg.GetSuccess() || len(added.Msg.GetFiles()) != 1 || added.Msg.GetFiles()[0].GetFileId() != "file_a" {
		t.Fatalf("AddFilesToMessage = %#v, %v", added, err)
	}
	if again, err := alice.AddFilesToMessage(ctx, connect.NewRequest(&conversationv1.AddFilesToMessageRequest{Id: tool.GetId(), FileIds: []string{"file_a"}})); err != nil || len(again.Msg.GetFiles()) != 1 {
		t.Fatalf("AddFilesToMessage idempotent = %#v, %v", again, err)
	}
	requireCode(t, func() error {
		_, err := bob.AddFilesToMessage(ctx, connect.NewRequest(&conversationv1.AddFilesToMessageRequest{Id: tool.GetId(), FileIds: []string{"file_b"}}))
		return err
	}(), connect.CodeNotFound)
	requireCode(t, func() error {
		_, err := alice.AddFilesToMessage(ctx, connect.NewRequest(&conversationv1.AddFilesToMessageRequest{Id: tool.GetId(), FileIds: []string{"file_b"}}))
		return err
	}(), connect.CodeNotFound)
	detail, err := alice.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: tool.GetId()}))
	if err != nil || detail.Msg.GetMessage().GetRelations() == nil || detail.Msg.GetMessage().GetRelations().GetPlugin() == nil || len(detail.Msg.GetMessage().GetRelations().GetFiles()) != 1 {
		t.Fatalf("GetMessageDetail relations = %#v, %v", detail, err)
	}
	requireCode(t, func() error {
		_, err := bob.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: tool.GetId()}))
		return err
	}(), connect.CodeNotFound)
	state, err := alice.UpdatePluginState(ctx, connect.NewRequest(&conversationv1.UpdatePluginStateRequest{Id: tool.GetId(), Value: mustStruct(t, map[string]any{"a": 2.0, "b": 3.0})}))
	if err != nil || state.Msg.GetPlugin().GetState().GetStructValue().AsMap()["a"] != 2.0 || state.Msg.GetPlugin().GetState().GetStructValue().AsMap()["keep"] != true {
		t.Fatalf("UpdatePluginState = %#v, %v", state, err)
	}
	requireCode(t, func() error {
		_, err := bob.UpdatePluginState(ctx, connect.NewRequest(&conversationv1.UpdatePluginStateRequest{Id: tool.GetId(), Value: mustStruct(t, map[string]any{"x": 1})}))
		return err
	}(), connect.CodeNotFound)
	cleared, err := alice.UpdatePluginError(ctx, connect.NewRequest(&conversationv1.UpdatePluginErrorRequest{Id: tool.GetId()}))
	if err != nil || cleared.Msg.GetPlugin().GetError() != nil {
		t.Fatalf("UpdatePluginError clear = %#v, %v", cleared, err)
	}
	pluginResp, err := alice.UpdateMessagePlugin(ctx, connect.NewRequest(&conversationv1.UpdateMessagePluginRequest{Id: tool.GetId(), Value: &conversationv1.MessagePluginUpdate{Arguments: nullableStringValue(strPtr(`{"a":2}`))}}))
	if err != nil || pluginResp.Msg.GetPlugin().GetArguments() != `{"a":2}` {
		t.Fatalf("UpdateMessagePlugin = %#v, %v", pluginResp, err)
	}
	toolResp, err := alice.UpdateToolMessage(ctx, connect.NewRequest(&conversationv1.UpdateToolMessageRequest{Id: tool.GetId(), Value: &conversationv1.UpdateToolMessageValue{Content: strPtr("updated"), Metadata: mustStruct(t, map[string]any{"merged": true}), PluginState: mustStruct(t, map[string]any{"s": 1}), HeterogeneousToolState: &conversationv1.HeterogeneousToolStateSnapshot{OperationId: "op_1", SnapshotSeq: 2}}}))
	if err != nil || !toolResp.Msg.GetApplied() || toolResp.Msg.GetMessage().GetContent() != "updated" || toolResp.Msg.GetMessage().GetContent() == "" {
		t.Fatalf("UpdateToolMessage = %#v, %v", toolResp, err)
	}
	argsResp, err := alice.UpdateToolArguments(ctx, connect.NewRequest(&conversationv1.UpdateToolArgumentsRequest{ToolCallId: "call_1", Value: mustValue(t, map[string]any{"a": 3})}))
	if err != nil || !argsResp.Msg.GetSuccess() || argsResp.Msg.GetPlugin().GetArguments() != `{"a":3}` {
		t.Fatalf("UpdateToolArguments = %#v, %v", argsResp, err)
	}
	batch, err := alice.BatchMutate(ctx, connect.NewRequest(&conversationv1.BatchMutateRequest{Operations: []*conversationv1.MessageBatchOperation{
		{Type: "createMessage", Message: &conversationv1.MessageCreateInput{Id: strPtr("msg_batch"), Role: "user", Content: strPtr("batched"), TopicId: strPtr("tpc_a"), Metadata: mustStruct(t, map[string]any{"sentAt": "x", "keep": "y"})}},
		{Type: "updateMessage", Id: "msg_missing", Value: &conversationv1.MessageUpdateValue{Content: nullableStringValue(strPtr("x"))}},
	}}))
	if err != nil || batch.Msg.GetSuccess() || len(batch.Msg.GetResults()) != 2 || !batch.Msg.GetResults()[0].GetSuccess() || batch.Msg.GetResults()[0].GetId() != "msg_batch" || batch.Msg.GetResults()[1].GetSuccess() || batch.Msg.GetResults()[1].GetError() != "not found" {
		t.Fatalf("BatchMutate = %#v, %v", batch, err)
	}
	createdBatch, err := alice.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "msg_batch"}))
	if err != nil || createdBatch.Msg.GetMessage().GetMetadata().AsMap()["keep"] != "y" {
		t.Fatalf("batch create metadata = %#v, %v", createdBatch, err)
	}
	if _, ok := createdBatch.Msg.GetMessage().GetMetadata().AsMap()["sentAt"]; ok {
		t.Fatal("server-owned metadata was not stripped")
	}
	execSQL(t, `INSERT INTO message_groups (id, topic_id, user_id) VALUES ('mg_a', 'tpc_a', 'alice')`)
	groupResp, err := alice.UpdateMessageGroupMetadata(ctx, connect.NewRequest(&conversationv1.UpdateMessageGroupMetadataRequest{MessageGroupId: "mg_a", Metadata: mustStruct(t, map[string]any{"expanded": true})}))
	if err != nil || groupResp.Msg.GetMessageGroup().GetMetadata().AsMap()["expanded"] != true {
		t.Fatalf("UpdateMessageGroupMetadata = %#v, %v", groupResp, err)
	}
	requireCode(t, func() error {
		_, err := bob.UpdateMessageGroupMetadata(ctx, connect.NewRequest(&conversationv1.UpdateMessageGroupMetadataRequest{MessageGroupId: "mg_a", Metadata: mustStruct(t, map[string]any{"expanded": true})}))
		return err
	}(), connect.CodeNotFound)
	compressed, err := alice.CreateCompressionGroup(ctx, connect.NewRequest(&conversationv1.CreateCompressionGroupRequest{TopicId: "tpc_a", MessageIds: []string{user.GetId()}}))
	if err != nil || !compressed.Msg.GetSuccess() || compressed.Msg.GetMessageGroupId() == "" || len(compressed.Msg.GetMessagesToSummarize()) != 1 {
		t.Fatalf("CreateCompressionGroup = %#v, %v", compressed, err)
	}
	members, err := alice.GetCompressedGroupMembers(ctx, connect.NewRequest(&conversationv1.GetCompressedGroupMembersRequest{GroupId: compressed.Msg.GetMessageGroupId(), TopicId: "tpc_a", UntilId: user.GetId()}))
	if err != nil || len(members.Msg.GetMessages()) != 1 || members.Msg.GetMessages()[0].GetId() != user.GetId() {
		t.Fatalf("GetCompressedGroupMembers = %#v, %v", members, err)
	}
	if _, err := alice.CancelCompression(ctx, connect.NewRequest(&conversationv1.CancelCompressionRequest{TopicId: "tpc_a", MessageGroupId: compressed.Msg.GetMessageGroupId()})); err != nil {
		t.Fatalf("CancelCompression: %v", err)
	}
	cursor, err := alice.GetMessagesByCursor(ctx, connect.NewRequest(&conversationv1.GetMessagesByCursorRequest{TopicId: "tpc_a", RoundLimit: int32Ptr(1)}))
	if err != nil || len(cursor.Msg.GetMessages()) == 0 || cursor.Msg.GetDirection() != "backward" {
		t.Fatalf("GetMessagesByCursor = %#v, %v", cursor, err)
	}
	count, err := alice.Count(ctx, connect.NewRequest(&conversationv1.CountRequest{Filters: &conversationv1.MessageAnalyticsFilters{TopicId: strPtr("tpc_a")}}))
	if err != nil || count.Msg.GetCount() < 4 {
		t.Fatalf("Count = %#v, %v", count, err)
	}
	if bobCount, err := bob.Count(ctx, connect.NewRequest(&conversationv1.CountRequest{Filters: &conversationv1.MessageAnalyticsFilters{TopicId: strPtr("tpc_a")}})); err != nil || bobCount.Msg.GetCount() != 0 {
		t.Fatalf("bob count = %#v, %v", bobCount, err)
	}
	byTopic, err := alice.CountByTopic(ctx, connect.NewRequest(&conversationv1.CountByTopicRequest{}))
	if err != nil || len(byTopic.Msg.GetItems()) != 1 || byTopic.Msg.GetItems()[0].GetTopicId() != "tpc_a" {
		t.Fatalf("CountByTopic = %#v, %v", byTopic, err)
	}
	words, err := alice.CountWords(ctx, connect.NewRequest(&conversationv1.CountWordsRequest{}))
	if err != nil || words.Msg.GetCount() <= 0 {
		t.Fatalf("CountWords = %#v, %v", words, err)
	}
	stats, err := alice.TopicStats(ctx, connect.NewRequest(&conversationv1.TopicStatsRequest{}))
	if err != nil || stats.Msg.GetTopics() != 1 || stats.Msg.GetTotalMessages() < 4 {
		t.Fatalf("TopicStats = %#v, %v", stats, err)
	}
	ranks, err := alice.RankModels(ctx, connect.NewRequest(&conversationv1.RankModelsRequest{}))
	if err != nil || len(ranks.Msg.GetItems()) < 2 {
		t.Fatalf("RankModels = %#v, %v", ranks, err)
	}
	if _, err := alice.GetHeatmaps(ctx, connect.NewRequest(&conversationv1.GetHeatmapsRequest{})); err != nil {
		t.Fatalf("GetHeatmaps: %v", err)
	}
	if _, err := alice.GetTokenHeatmaps(ctx, connect.NewRequest(&conversationv1.GetTokenHeatmapsRequest{})); err != nil {
		t.Fatalf("GetTokenHeatmaps: %v", err)
	}
	inTopic, err := alice.SearchInTopic(ctx, connect.NewRequest(&conversationv1.SearchInTopicRequest{TopicId: "tpc_a", Keyword: "needle"}))
	if err != nil || len(inTopic.Msg.GetItems()) != 2 || inTopic.Msg.GetItems()[0].GetSnippet() == "" {
		t.Fatalf("SearchInTopic = %#v, %v", inTopic, err)
	}
	found, err := alice.SearchMessages(ctx, connect.NewRequest(&conversationv1.SearchMessagesRequest{Keywords: "needle"}))
	if err != nil || len(found.Msg.GetItems()) != 2 {
		t.Fatalf("SearchMessages = %#v, %v", found, err)
	}
	keyword, err := alice.SearchByKeyword(ctx, connect.NewRequest(&conversationv1.SearchByKeywordRequest{Keywords: "needle", Limit: int32Ptr(1)}))
	if err != nil || len(keyword.Msg.GetItems()) != 1 || !keyword.Msg.GetHasMore() {
		t.Fatalf("SearchByKeyword = %#v, %v", keyword, err)
	}
	reasonings, err := alice.GetReasonings(ctx, connect.NewRequest(&conversationv1.GetReasoningsRequest{MessageIds: []string{parent.GetId()}}))
	if err != nil || len(reasonings.Msg.GetReasonings()) != 1 {
		t.Fatalf("GetReasonings = %#v, %v", reasonings, err)
	}
	payload, err := alice.GetToolResultPayload(ctx, connect.NewRequest(&conversationv1.GetToolResultPayloadRequest{MessageId: tool.GetId()}))
	if err != nil || !payload.Msg.GetFound() || payload.Msg.GetContent() != "updated" || payload.Msg.GetPluginState().GetStructValue().AsMap()["s"] != 1.0 {
		t.Fatalf("GetToolResultPayload = %#v, %v", payload, err)
	}
	payloads, err := alice.GetToolResultPayloads(ctx, connect.NewRequest(&conversationv1.GetToolResultPayloadsRequest{MessageIds: []string{tool.GetId(), "missing"}}))
	if err != nil || len(payloads.Msg.GetItems()) != 1 {
		t.Fatalf("GetToolResultPayloads = %#v, %v", payloads, err)
	}
	if missing, err := alice.GetToolResultPayload(ctx, connect.NewRequest(&conversationv1.GetToolResultPayloadRequest{MessageId: "missing"})); err != nil || missing.Msg.GetFound() {
		t.Fatalf("missing payload = %#v, %v", missing, err)
	}
	snapshot, err := alice.GetInterventionSnapshot(ctx, connect.NewRequest(&conversationv1.GetInterventionSnapshotRequest{TopicId: "tpc_a", MessageIds: []string{tool.GetId(), user.GetId()}}))
	if err != nil || snapshot.Msg.GetRevision() == "" || len(snapshot.Msg.GetStatuses()) != 2 || snapshot.Msg.GetStatuses()[0].GetStatus() != "pending" || snapshot.Msg.GetStatuses()[1].Status != nil {
		t.Fatalf("GetInterventionSnapshot = %#v, %v", snapshot, err)
	}
	execSQL(t, `UPDATE messages SET metadata = coalesce(metadata, '{}'::jsonb) || '{"agentSender":{"id":"agt_x"}}'::jsonb WHERE id = $1`, parent.GetId())
	origin, err := alice.GetMessageOrigin(ctx, connect.NewRequest(&conversationv1.GetMessageOriginRequest{Id: parent.GetId()}))
	if err != nil || !origin.Msg.GetFound() || origin.Msg.GetId() != parent.GetId() || origin.Msg.GetAgentSender() == nil {
		t.Fatalf("GetMessageOrigin = %#v, %v", origin, err)
	}
	if missingOrigin, err := alice.GetMessageOrigin(ctx, connect.NewRequest(&conversationv1.GetMessageOriginRequest{Id: "missing"})); err != nil || missingOrigin.Msg.GetFound() {
		t.Fatalf("missing origin = %#v, %v", missingOrigin, err)
	}
	all, err := alice.ListAll(ctx, connect.NewRequest(&conversationv1.ListAllRequest{PageSize: int32Ptr(2)}))
	if err != nil || len(all.Msg.GetItems()) != 2 || all.Msg.GetTotal() < 4 {
		t.Fatalf("ListAll = %#v, %v", all, err)
	}
	execSQL(t, `INSERT INTO message_queries (id, message_id, user_id) VALUES ('00000000-0000-0000-0000-000000000077', $1, 'alice')`, tool.GetId())
	removed, err := alice.RemoveMessageQuery(ctx, connect.NewRequest(&conversationv1.RemoveMessageQueryRequest{Id: "00000000-0000-0000-0000-000000000077"}))
	if err != nil || removed.Msg.GetDeleted() != 1 {
		t.Fatalf("RemoveMessageQuery = %#v, %v", removed, err)
	}
}
