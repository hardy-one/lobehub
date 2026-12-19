package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestMessageHandlerCRUDRoundTripAndErrors(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertSession(t, "ses_a", "alice", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertAPITopic(t, "tpc_a", "alice", nil, nil, nil)
	insertAPIThread(t, "thd_a", "tpc_a", "alice", "continuation", nil, nil)

	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client

	createdAt := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(30 * time.Minute)
	root := createMessageForTest(t, client, &conversationv1.MessageCreateInput{
		Role:          "user",
		Content:       strPtr("hello"),
		EditorData:    mustValue(t, map[string]any{"blocks": []any{"x"}}),
		Summary:       strPtr("summary"),
		Reasoning:     mustValue(t, map[string]any{"content": "think"}),
		Search:        mustValue(t, map[string]any{"query": "q"}),
		Metadata:      mustStruct(t, map[string]any{"keep": "yes", "usage": map[string]any{"legacy": 1}}),
		Model:         strPtr("gpt-4o"),
		Provider:      strPtr("openai"),
		Favorite:      boolPtr(true),
		Error:         mustValue(t, map[string]any{"type": "err"}),
		Tools:         mustValue(t, []any{map[string]any{"id": "call_1", "identifier": "search"}}),
		TraceId:       strPtr("trace-1"),
		ObservationId: strPtr("obs-1"),
		ClientId:      strPtr("client-1"),
		SessionId:     strPtr("ses_a"),
		TopicId:       strPtr("tpc_a"),
		AgentId:       strPtr("agt_a"),
		CreatedAt:     protoTime(createdAt),
		UpdatedAt:     protoTime(updatedAt),
	})
	if len(root.GetId()) != 22 || root.GetId()[:4] != "msg_" {
		t.Fatalf("generated id = %q, want msg_<18>", root.GetId())
	}
	if root.GetRole() != "user" || root.GetContent() != "hello" || root.GetSummary() != "summary" ||
		root.GetModel() != "gpt-4o" || root.GetProvider() != "openai" || !root.GetFavorite() {
		t.Fatalf("scalar fields did not round-trip: %#v", root)
	}
	if root.GetUserId() != "alice" || root.WorkspaceId != nil || root.GetSessionId() != "ses_a" ||
		root.GetTopicId() != "tpc_a" || root.GetAgentId() != "agt_a" || root.GetClientId() != "client-1" ||
		root.GetTraceId() != "trace-1" || root.GetObservationId() != "obs-1" {
		t.Fatalf("references did not round-trip: %#v", root)
	}
	if root.GetMetadata().AsMap()["keep"] != "yes" {
		t.Fatalf("metadata = %v", root.GetMetadata().AsMap())
	}
	if _, exists := root.GetMetadata().AsMap()["usage"]; exists {
		t.Fatalf("metadata kept usage: %v", root.GetMetadata().AsMap())
	}
	if root.GetUsage().AsMap()["legacy"] != float64(1) {
		t.Fatalf("legacy usage = %v", root.GetUsage().AsMap())
	}
	if root.GetEditorData().AsInterface() == nil || root.GetReasoning().AsInterface() == nil ||
		root.GetSearch().AsInterface() == nil || root.GetError().AsInterface() == nil ||
		root.GetTools().AsInterface() == nil {
		t.Fatalf("json values missing: %#v", root)
	}
	if root.GetCreatedAt().AsTime() != createdAt || root.GetUpdatedAt().AsTime() != updatedAt ||
		root.GetAccessedAt() == nil {
		t.Fatalf("timestamps = %v/%v/%v", root.GetCreatedAt(), root.GetUpdatedAt(), root.GetAccessedAt())
	}
	if root.DeletedAt != nil || root.IsDeleted != nil {
		t.Fatalf("new row carries soft-delete state: %v/%v", root.DeletedAt, root.IsDeleted)
	}

	defaults := createMessageForTest(t, client, &conversationv1.MessageCreateInput{Role: "assistant"})
	if defaults.GetId() == "" || defaults.Favorite == nil || *defaults.Favorite {
		t.Fatalf("defaults = %#v", defaults)
	}
	if defaults.Content != nil || defaults.Metadata != nil || defaults.Usage != nil || defaults.SessionId != nil {
		t.Fatalf("default nullable fields not nil: %#v", defaults)
	}

	groupMessage := createMessageForTest(t, client, &conversationv1.MessageCreateInput{
		Id: strPtr("msg_group"), Role: "assistant", GroupId: strPtr("grp_a"), SessionId: strPtr("ses_a"),
	})
	if groupMessage.GetId() != "msg_group" || groupMessage.SessionId != nil ||
		groupMessage.GetGroupId() != "grp_a" {
		t.Fatalf("group message = %#v", groupMessage)
	}

	child := createMessageForTest(t, client, &conversationv1.MessageCreateInput{
		Id: strPtr("msg_child"), Role: "assistant", Content: strPtr("child"),
		ParentId: strPtr(root.GetId()), TopicId: strPtr("tpc_a"),
		CreatedAt: protoTime(createdAt.Add(time.Minute)),
	})
	threadMessage := createMessageForTest(t, client, &conversationv1.MessageCreateInput{
		Id: strPtr("msg_thread"), Role: "assistant", Content: strPtr("thread"),
		ParentId: strPtr(root.GetId()), TopicId: strPtr("tpc_a"), ThreadId: strPtr("thd_a"),
		CreatedAt: protoTime(createdAt.Add(2 * time.Minute)),
	})

	// Reads.
	detail, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: root.GetId()}))
	if err != nil || detail.Msg.GetMessage().GetId() != root.GetId() {
		t.Fatalf("GetMessageDetail = %#v, %v", detail, err)
	}
	byIDs, err := client.GetMessagesByIds(ctx, connect.NewRequest(&conversationv1.GetMessagesByIdsRequest{
		Ids: []string{groupMessage.GetId(), "msg_missing", root.GetId(), groupMessage.GetId()},
	}))
	if err != nil {
		t.Fatalf("GetMessagesByIds: %v", err)
	}
	if len(byIDs.Msg.GetMessages()) != 2 || byIDs.Msg.GetMessages()[0].GetId() != "msg_group" ||
		byIDs.Msg.GetMessages()[1].GetId() != root.GetId() {
		t.Fatalf("GetMessagesByIds order = %#v", byIDs.Msg.GetMessages())
	}
	byClient, err := client.GetMessageByClientId(ctx, connect.NewRequest(&conversationv1.GetMessageByClientIdRequest{ClientId: "client-1"}))
	if err != nil || byClient.Msg.GetMessage().GetId() != root.GetId() {
		t.Fatalf("GetMessageByClientId = %#v, %v", byClient, err)
	}
	requireCode(t, func() error {
		_, err := client.GetMessageByClientId(ctx, connect.NewRequest(&conversationv1.GetMessageByClientIdRequest{ClientId: "missing"}))
		return err
	}(), connect.CodeNotFound)
	bySession, err := client.GetMessagesBySessionId(ctx, connect.NewRequest(&conversationv1.GetMessagesBySessionIdRequest{
		SessionId: strPtr("ses_a"),
	}))
	if err != nil || len(bySession.Msg.GetMessages()) != 1 || bySession.Msg.GetMessages()[0].GetId() != root.GetId() {
		t.Fatalf("GetMessagesBySessionId = %#v, %v", bySession, err)
	}
	children, err := client.GetMessageChildren(ctx, connect.NewRequest(&conversationv1.GetMessageChildrenRequest{
		ParentId: root.GetId(),
	}))
	if err != nil {
		t.Fatalf("GetMessageChildren: %v", err)
	}
	if len(children.Msg.GetMessages()) != 2 || children.Msg.GetMessages()[0].GetId() != child.GetId() ||
		children.Msg.GetMessages()[1].GetId() != threadMessage.GetId() {
		t.Fatalf("children = %#v", children.Msg.GetMessages())
	}
	tree, err := client.GetTopicMessageTree(ctx, connect.NewRequest(&conversationv1.GetTopicMessageTreeRequest{
		TopicId: "tpc_a",
	}))
	if err != nil || len(tree.Msg.GetNodes()) != 2 || tree.Msg.GetNodes()[0].GetId() != root.GetId() ||
		tree.Msg.GetNodes()[1].GetId() != child.GetId() {
		t.Fatalf("tree = %#v, %v", tree, err)
	}
	threadTree, err := client.GetTopicMessageTree(ctx, connect.NewRequest(&conversationv1.GetTopicMessageTreeRequest{
		TopicId: "tpc_a", ThreadId: strPtr("thd_a"),
	}))
	if err != nil || len(threadTree.Msg.GetNodes()) != 1 || threadTree.Msg.GetNodes()[0].GetId() != threadMessage.GetId() {
		t.Fatalf("thread tree = %#v, %v", threadTree, err)
	}
	descendant, err := client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
		TopicId: "tpc_a", AncestorId: root.GetId(), DescendantId: child.GetId(),
	}))
	if err != nil || !descendant.Msg.GetIsDescendant() {
		t.Fatalf("descendant = %#v, %v", descendant, err)
	}
	notDescendant, err := client.CheckMessageDescendant(ctx, connect.NewRequest(&conversationv1.CheckMessageDescendantRequest{
		TopicId: "tpc_a", AncestorId: child.GetId(), DescendantId: root.GetId(),
	}))
	if err != nil || notDescendant.Msg.GetIsDescendant() {
		t.Fatalf("reverse descendant = %#v, %v", notDescendant, err)
	}

	// Update scalar fields, metadata merge/usage promotion, explicit clear.
	updated, err := client.UpdateMessage(ctx, connect.NewRequest(&conversationv1.UpdateMessageRequest{
		Id: root.GetId(),
		Value: &conversationv1.MessageUpdateValue{
			Role:          nullableStringValue(strPtr("assistant")),
			Content:       nullableStringValue(strPtr("updated")),
			EditorData:    nullableValueValue(t, map[string]any{"blocks": []any{"y"}}),
			Model:         &conversationv1.NullableString{},
			Provider:      nullableStringValue(strPtr("anthropic")),
			TraceId:       nullableStringValue(strPtr("trace-2")),
			ObservationId: &conversationv1.NullableString{},
			Metadata: nullableStructValue(t, map[string]any{
				"nested": map[string]any{"b": 2},
				"usage":  map[string]any{"new": 2},
			}),
		},
	}))
	if err != nil {
		t.Fatalf("UpdateMessage: %v", err)
	}
	updatedMsg := updated.Msg.GetMessage()
	if updatedMsg.GetRole() != "assistant" || updatedMsg.GetContent() != "updated" ||
		updatedMsg.Model != nil || updatedMsg.GetProvider() != "anthropic" ||
		updatedMsg.GetTraceId() != "trace-2" || updatedMsg.ObservationId != nil {
		t.Fatalf("updated scalar fields = %#v", updatedMsg)
	}
	if updatedMsg.GetMetadata().AsMap()["keep"] != "yes" ||
		updatedMsg.GetMetadata().AsMap()["nested"].(map[string]any)["b"] != float64(2) {
		t.Fatalf("merged metadata = %v", updatedMsg.GetMetadata().AsMap())
	}
	if _, exists := updatedMsg.GetMetadata().AsMap()["usage"]; exists {
		t.Fatalf("metadata kept usage: %v", updatedMsg.GetMetadata().AsMap())
	}
	if updatedMsg.GetUsage().AsMap()["new"] != float64(2) {
		t.Fatalf("promoted usage = %v", updatedMsg.GetUsage().AsMap())
	}
	if updatedMsg.GetUpdatedAt().AsTime() != updatedAt {
		t.Fatalf("updatedAt advanced to %v, want %v", updatedMsg.GetUpdatedAt().AsTime(), updatedAt)
	}

	metadataUpdated, err := client.UpdateMessageMetadata(ctx, connect.NewRequest(&conversationv1.UpdateMessageMetadataRequest{
		Id:       root.GetId(),
		Metadata: mustStruct(t, map[string]any{"deep": map[string]any{"k": "v"}, "usage": map[string]any{"meta": 3}}),
	}))
	if err != nil {
		t.Fatalf("UpdateMessageMetadata: %v", err)
	}
	if metadataUpdated.Msg.GetMessage().GetMetadata().AsMap()["deep"].(map[string]any)["k"] != "v" ||
		metadataUpdated.Msg.GetMessage().GetUsage().AsMap()["meta"] != float64(3) {
		t.Fatalf("metadata update = %v / %v", metadataUpdated.Msg.GetMessage().GetMetadata().AsMap(),
			metadataUpdated.Msg.GetMessage().GetUsage().AsMap())
	}
	if _, exists := metadataUpdated.Msg.GetMessage().GetMetadata().AsMap()["usage"]; exists {
		t.Fatalf("metadata update kept usage: %v", metadataUpdated.Msg.GetMessage().GetMetadata().AsMap())
	}
	if metadataUpdated.Msg.GetMessage().GetUpdatedAt().AsTime() != updatedAt {
		t.Fatalf("UpdateMessageMetadata advanced updatedAt")
	}
	// Empty patch returns the existing visible row.
	noop, err := client.UpdateMessage(ctx, connect.NewRequest(&conversationv1.UpdateMessageRequest{Id: root.GetId()}))
	if err != nil || noop.Msg.GetMessage().GetId() != root.GetId() {
		t.Fatalf("empty patch update = %#v, %v", noop, err)
	}

	// Error mapping.
	notFoundCases := []func() error{
		func() error {
			_, err := client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: "msg_missing"}))
			return err
		},
		func() error {
			_, err := client.UpdateMessage(ctx, connect.NewRequest(&conversationv1.UpdateMessageRequest{
				Id: "msg_missing", Value: &conversationv1.MessageUpdateValue{},
			}))
			return err
		},
		func() error {
			_, err := client.UpdateMessageMetadata(ctx, connect.NewRequest(&conversationv1.UpdateMessageMetadataRequest{
				Id: "msg_missing", Metadata: mustStruct(t, map[string]any{"x": 1}),
			}))
			return err
		},
		func() error {
			_, err := client.DeleteMessage(ctx, connect.NewRequest(&conversationv1.DeleteMessageRequest{Id: "msg_missing"}))
			return err
		},
		func() error {
			_, err := client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
				Input: &conversationv1.MessageCreateInput{Role: "user", TopicId: strPtr("tpc_missing")},
			}))
			return err
		},
	}
	for i, call := range notFoundCases {
		requireCode(t, call(), connect.CodeNotFound)
		_ = i
	}

	alreadyExistsCases := []struct {
		name string
		call func() error
		want string
	}{
		{
			name: "client id conflict",
			call: func() error {
				_, err := client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
					Input: &conversationv1.MessageCreateInput{Role: "user", ClientId: strPtr("client-1")},
				}))
				return err
			},
			want: "message client id already exists for user",
		},
		{
			name: "id conflict",
			call: func() error {
				_, err := client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
					Input: &conversationv1.MessageCreateInput{Role: "user", Id: strPtr(root.GetId())},
				}))
				return err
			},
			want: "message id already exists",
		},
	}
	for _, tc := range alreadyExistsCases {
		t.Run(tc.name, func(t *testing.T) {
			connectErr := requireCode(t, tc.call(), connect.CodeAlreadyExists)
			if connectErr.Message() != tc.want {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.want)
			}
		})
	}
	invalidRoleErr := requireCode(t, func() error {
		_, err := client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
			Input: &conversationv1.MessageCreateInput{Role: "bogus"},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	if invalidRoleErr.Message() != "invalid message input" {
		t.Fatalf("invalid role message = %q", invalidRoleErr.Message())
	}
	requireCode(t, func() error {
		_, err := client.UpdateMessage(ctx, connect.NewRequest(&conversationv1.UpdateMessageRequest{
			Id: root.GetId(), Value: &conversationv1.MessageUpdateValue{Role: nullableStringValue(strPtr("bogus"))},
		}))
		return err
	}(), connect.CodeInvalidArgument)

	// BatchCreateMessages preserves order and rolls back on failure.
	batchAt := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	batch, err := client.BatchCreateMessages(ctx, connect.NewRequest(&conversationv1.BatchCreateMessagesRequest{
		Inputs: []*conversationv1.MessageCreateInput{
			{Id: strPtr("msg_b1"), Role: "user", Content: strPtr("one"), CreatedAt: protoTime(batchAt)},
			{Id: strPtr("msg_b2"), Role: "assistant", Content: strPtr("two"), ParentId: strPtr("msg_b1")},
		},
	}))
	if err != nil || len(batch.Msg.GetMessages()) != 2 ||
		batch.Msg.GetMessages()[0].GetId() != "msg_b1" || batch.Msg.GetMessages()[1].GetId() != "msg_b2" {
		t.Fatalf("BatchCreateMessages = %#v, %v", batch, err)
	}
	requireCode(t, func() error {
		_, err := client.BatchCreateMessages(ctx, connect.NewRequest(&conversationv1.BatchCreateMessagesRequest{
			Inputs: []*conversationv1.MessageCreateInput{
				{Id: strPtr("msg_b3"), Role: "user"},
				{Id: strPtr("msg_b4"), Role: "bogus"},
			},
		}))
		return err
	}(), connect.CodeInvalidArgument)
	var b3Count int
	if err := testDB.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE id = 'msg_b3'`).Scan(&b3Count); err != nil {
		t.Fatalf("count b3: %v", err)
	}
	if b3Count != 0 {
		t.Fatal("batch failure did not roll back")
	}
}

func TestMessageHandlerScopeIsolationAndHeaders(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, "ws1", "alice")
	insertAPITopic(t, "tpc_pub", "alice", nil, nil, nil)
	insertAPITopic(t, "tpc_ws_pub", "alice", strPtr("ws1"), strPtr("public"), nil)
	insertAPITopic(t, "tpc_ws_priv", "alice", strPtr("ws1"), strPtr("private"), nil)
	insertAPITopic(t, "tpc_visitor", "alice", nil, nil, strPtr("visitor"))
	insertAPITopic(t, "tpc_trashed", "alice", nil, nil, nil)
	execSQL(t, `UPDATE topics SET deleted_at = now(), is_deleted = true WHERE id = 'tpc_trashed'`)

	insertAPIMessage(t, apiMessageFixture{ID: "m_personal", UserID: "alice"})
	insertAPIMessage(t, apiMessageFixture{ID: "m_pub", UserID: "alice", WorkspaceID: strPtr("ws1"), TopicID: strPtr("tpc_ws_pub")})
	insertAPIMessage(t, apiMessageFixture{ID: "m_priv", UserID: "alice", WorkspaceID: strPtr("ws1"), TopicID: strPtr("tpc_ws_priv")})
	insertAPIMessage(t, apiMessageFixture{ID: "m_priv_topic_personal", UserID: "alice", TopicID: strPtr("tpc_pub")})
	insertAPIMessage(t, apiMessageFixture{ID: "m_visitor", UserID: "alice", TopicID: strPtr("tpc_visitor")})
	insertAPIMessage(t, apiMessageFixture{ID: "m_trashed_topic", UserID: "alice", TopicID: strPtr("tpc_trashed")})
	insertAPIMessage(t, apiMessageFixture{ID: "m_bob", UserID: "bob"})
	insertAPIMessage(t, apiMessageFixture{ID: "m_bob_ws", UserID: "bob", WorkspaceID: strPtr("ws1"), TopicID: strPtr("tpc_ws_pub")})

	ctx := topicTestContext(t)
	alicePersonal := startTopicServer(t, testDB, testActor(t, "alice", ""))
	bobPersonal := startTopicServer(t, testDB, testActor(t, "bob", ""))
	aliceWS := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bobWS := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))

	getDetail := func(server topicTestServer, id string) error {
		_, err := server.client.GetMessageDetail(ctx, connect.NewRequest(&conversationv1.GetMessageDetailRequest{Id: id}))
		return err
	}
	if err := getDetail(alicePersonal, "m_personal"); err != nil {
		t.Fatalf("alice personal detail: %v", err)
	}
	for _, id := range []string{"m_pub", "m_priv", "m_visitor", "m_trashed_topic", "m_bob"} {
		requireCode(t, getDetail(alicePersonal, id), connect.CodeNotFound)
	}
	requireCode(t, getDetail(bobPersonal, "m_personal"), connect.CodeNotFound)
	if err := getDetail(aliceWS, "m_pub"); err != nil {
		t.Fatalf("alice workspace public: %v", err)
	}
	if err := getDetail(aliceWS, "m_priv"); err != nil {
		t.Fatalf("alice workspace private: %v", err)
	}
	if err := getDetail(aliceWS, "m_bob_ws"); err != nil {
		t.Fatalf("alice workspace bob public: %v", err)
	}
	requireCode(t, getDetail(aliceWS, "m_personal"), connect.CodeNotFound)
	requireCode(t, getDetail(bobWS, "m_priv"), connect.CodeNotFound)
	requireCode(t, getDetail(bobWS, "m_personal"), connect.CodeNotFound)

	// Workspace write checks topic visibility: bob can use the public topic but
	// not alice's private topic.
	createdWS := createMessageForTest(t, bobWS.client, &conversationv1.MessageCreateInput{
		Role: "user", Content: strPtr("ws"), TopicId: strPtr("tpc_ws_pub"),
	})
	if createdWS.GetUserId() != "bob" || createdWS.GetWorkspaceId() != "ws1" {
		t.Fatalf("workspace create ownership = %q/%v", createdWS.GetUserId(), createdWS.WorkspaceId)
	}
	requireCode(t, func() error {
		_, err := bobWS.client.CreateMessage(ctx, connect.NewRequest(&conversationv1.CreateMessageRequest{
			Input: &conversationv1.MessageCreateInput{Role: "user", TopicId: strPtr("tpc_ws_priv")},
		}))
		return err
	}(), connect.CodeNotFound)

	// Forged identity headers have no effect.
	forgedServer := startTopicServer(t, testDB, testActor(t, "alice", ""), withRequestHeaders(map[string]string{
		"X-User-Id":      "bob",
		"X-Workspace-Id": "ws1",
	}))
	forged := createMessageForTest(t, forgedServer.client, &conversationv1.MessageCreateInput{
		Role: "user", Content: strPtr("forged"),
	})
	if forged.GetUserId() != "alice" || forged.WorkspaceId != nil {
		t.Fatalf("forged headers changed scope: %q/%v", forged.GetUserId(), forged.WorkspaceId)
	}
}
