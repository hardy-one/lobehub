package api_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
)

func TestThreadHandlerCRUDRoundTripAndErrors(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertRawTopic(t, "tpc_a", "alice", "", "", "", "Alice topic")
	insertRawTopic(t, "tpc_bob", "bob", "", "", "", "Bob topic")
	insertAPIMessage(t, apiMessageFixture{
		ID: "msg_src", UserID: "alice", TopicID: strPtr("tpc_a"), CreatedAt: apiMessageTime(0),
	})
	insertAPIThread(t, "thd_parent", "tpc_a", "alice", "", nil, nil)

	ctx := topicTestContext(t)
	alice := startTopicServer(t, testDB, testActor(t, "alice", ""))
	bob := startTopicServer(t, testDB, testActor(t, "bob", ""))

	editorValue := mustValue(t, map[string]any{"blocks": []any{"x"}})
	metadata := mustStruct(t, map[string]any{"subagentType": "Explore"})
	createResp, err := alice.client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{
		Input: &conversationv1.ThreadCreateInput{
			Title:           strPtr("First thread"),
			Content:         strPtr("hello"),
			EditorData:      editorValue,
			Type:            conversationv1.ThreadType_THREAD_TYPE_CONTINUATION,
			TopicId:         "tpc_a",
			SourceMessageId: strPtr("msg_src"),
			ParentThreadId:  strPtr("thd_parent"),
			ClientId:        strPtr("client-1"),
			AgentId:         strPtr("agt_a"),
			GroupId:         strPtr("grp_a"),
			Metadata:        metadata,
		},
	}))
	if err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	created := createResp.Msg.GetThread()
	if !strings.HasPrefix(created.GetId(), "thd_") || len(created.GetId()) != 20 {
		t.Fatalf("generated id = %q, want thd_<16>", created.GetId())
	}
	if created.GetUserId() != "alice" || created.WorkspaceId != nil {
		t.Fatalf("ownership = user %q workspace %v", created.GetUserId(), created.WorkspaceId)
	}
	if created.GetTopicId() != "tpc_a" ||
		created.GetType() != conversationv1.ThreadType_THREAD_TYPE_CONTINUATION {
		t.Fatalf("topic/type = %q/%v", created.GetTopicId(), created.GetType())
	}
	if created.GetStatus() != conversationv1.ThreadStatus_THREAD_STATUS_ACTIVE {
		t.Fatalf("default status = %v, want active", created.Status)
	}
	if created.GetTitle() != "First thread" || created.GetContent() != "hello" ||
		created.GetSourceMessageId() != "msg_src" ||
		created.GetParentThreadId() != "thd_parent" ||
		created.GetClientId() != "client-1" ||
		created.GetAgentId() != "agt_a" || created.GetGroupId() != "grp_a" {
		t.Fatalf("created scalars/references = %#v", created)
	}
	if created.GetEditorData().AsInterface() == nil ||
		created.GetMetadata().AsMap()["subagentType"] != "Explore" {
		t.Fatalf("created json = %v / %v", created.GetEditorData(), created.GetMetadata())
	}
	if created.GetLastActiveAt() == nil || created.GetAccessedAt() == nil ||
		created.GetCreatedAt() == nil || created.GetUpdatedAt() == nil {
		t.Fatalf("timestamps missing: %#v", created)
	}
	if created.DeletedAt != nil || created.IsDeleted != nil {
		t.Fatalf("new row carries soft-delete state: %v/%v", created.DeletedAt, created.IsDeleted)
	}

	// Defaults: explicit id/status, nil remaining nullable fields.
	defaultsResp, err := alice.client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{
		Input: &conversationv1.ThreadCreateInput{
			Id:      strPtr("thd_explicit"),
			Type:    conversationv1.ThreadType_THREAD_TYPE_STANDALONE,
			Status:  threadStatusPtr(conversationv1.ThreadStatus_THREAD_STATUS_COMPLETED),
			TopicId: "tpc_a",
		},
	}))
	if err != nil {
		t.Fatalf("CreateThread explicit: %v", err)
	}
	defaults := defaultsResp.Msg.GetThread()
	if defaults.GetId() != "thd_explicit" ||
		defaults.GetType() != conversationv1.ThreadType_THREAD_TYPE_STANDALONE ||
		defaults.GetStatus() != conversationv1.ThreadStatus_THREAD_STATUS_COMPLETED {
		t.Fatalf("explicit create = %#v", defaults)
	}
	if defaults.Title != nil || defaults.Content != nil || defaults.EditorData != nil ||
		defaults.Metadata != nil || defaults.SourceMessageId != nil ||
		defaults.ParentThreadId != nil || defaults.ClientId != nil ||
		defaults.AgentId != nil || defaults.GroupId != nil {
		t.Fatalf("default nullable fields not nil: %#v", defaults)
	}

	gotResp, err := alice.client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: created.GetId()}))
	if err != nil {
		t.Fatalf("GetThread: %v", err)
	}
	got := gotResp.Msg.GetThread()
	if got.GetId() != created.GetId() || got.GetTitle() != "First thread" ||
		got.GetStatus() != conversationv1.ThreadStatus_THREAD_STATUS_ACTIVE {
		t.Fatalf("GetThread = %#v", got)
	}
	_, err = alice.client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: "thd_missing"}))
	requireCode(t, err, connect.CodeNotFound)

	// Update every mutable field, including explicit clears.
	updateResp, err := alice.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
		Id: created.GetId(),
		Value: &conversationv1.ThreadUpdateValue{
			Title:           &conversationv1.NullableString{Value: strPtr("Updated title")},
			Content:         &conversationv1.NullableString{Value: strPtr("new content")},
			EditorData:      &conversationv1.NullableValue{Value: mustValue(t, map[string]any{"blocks": []any{"y"}})},
			Type:            &conversationv1.NullableThreadType{Value: threadTypePtr(conversationv1.ThreadType_THREAD_TYPE_EVAL)},
			Status:          &conversationv1.NullableThreadStatus{Value: threadStatusPtr(conversationv1.ThreadStatus_THREAD_STATUS_FAILED)},
			SourceMessageId: &conversationv1.NullableString{},
			ParentThreadId:  &conversationv1.NullableString{Value: strPtr("thd_parent")},
			ClientId:        &conversationv1.NullableString{Value: strPtr("client-2")},
			AgentId:         &conversationv1.NullableString{},
			GroupId:         &conversationv1.NullableString{Value: strPtr("grp_a")},
			Metadata:        &conversationv1.NullableStruct{Value: mustStruct(t, map[string]any{"fresh": "metadata"})},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateThread: %v", err)
	}
	updated := updateResp.Msg.GetThread()
	if updated.GetTitle() != "Updated title" || updated.GetContent() != "new content" ||
		updated.GetType() != conversationv1.ThreadType_THREAD_TYPE_EVAL ||
		updated.GetStatus() != conversationv1.ThreadStatus_THREAD_STATUS_FAILED ||
		updated.GetClientId() != "client-2" || updated.GetGroupId() != "grp_a" ||
		updated.GetParentThreadId() != "thd_parent" {
		t.Fatalf("updated scalars = %#v", updated)
	}
	if updated.SourceMessageId != nil || updated.AgentId != nil {
		t.Fatalf("cleared fields still present: source=%v agent=%v", updated.SourceMessageId, updated.AgentId)
	}
	if updated.GetEditorData().AsInterface() == nil ||
		updated.GetMetadata().AsMap()["fresh"] != "metadata" {
		t.Fatalf("updated json = %v / %v", updated.GetEditorData(), updated.GetMetadata())
	}

	// Empty value is allowed and advances updated_at; explicit clear sets NULL.
	emptyResp, err := alice.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
		Id: created.GetId(),
	}))
	if err != nil || emptyResp.Msg.GetThread().GetTitle() != "Updated title" {
		t.Fatalf("UpdateThread empty value = %#v, %v", emptyResp, err)
	}
	clearedResp, err := alice.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
		Id: created.GetId(),
		Value: &conversationv1.ThreadUpdateValue{
			Status: &conversationv1.NullableThreadStatus{},
		},
	}))
	if err != nil || clearedResp.Msg.GetThread().Status != nil {
		t.Fatalf("UpdateThread clear status = %#v, %v", clearedResp, err)
	}

	invalidArgumentCases := []struct {
		name string
		call func() error
	}{
		{
			name: "self parent update",
			call: func() error {
				_, err := alice.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
					Id: created.GetId(),
					Value: &conversationv1.ThreadUpdateValue{
						ParentThreadId: &conversationv1.NullableString{Value: strPtr(created.GetId())},
					},
				}))
				return err
			},
		},
		{
			name: "clear type",
			call: func() error {
				_, err := alice.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
					Id: created.GetId(),
					Value: &conversationv1.ThreadUpdateValue{
						Type: &conversationv1.NullableThreadType{},
					},
				}))
				return err
			},
		},
		{
			name: "unspecified type create",
			call: func() error {
				_, err := alice.client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{
					Input: &conversationv1.ThreadCreateInput{TopicId: "tpc_a"},
				}))
				return err
			},
		},
	}
	for _, tc := range invalidArgumentCases {
		t.Run(tc.name, func(t *testing.T) {
			requireCode(t, tc.call(), connect.CodeInvalidArgument)
		})
	}

	// Missing/cross-scope references map to NotFound.
	notFoundCreates := []struct {
		name  string
		input *conversationv1.ThreadCreateInput
	}{
		{"missing topic", &conversationv1.ThreadCreateInput{
			Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_missing",
		}},
		{"cross-user topic", &conversationv1.ThreadCreateInput{
			Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_bob",
		}},
		{"missing source message", &conversationv1.ThreadCreateInput{
			Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_a",
			SourceMessageId: strPtr("msg_missing"),
		}},
		{"missing parent thread", &conversationv1.ThreadCreateInput{
			Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_a",
			ParentThreadId: strPtr("thd_missing"),
		}},
		{"missing agent", &conversationv1.ThreadCreateInput{
			Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_a",
			AgentId: strPtr("agt_missing"),
		}},
		{"missing group", &conversationv1.ThreadCreateInput{
			Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_a",
			GroupId: strPtr("grp_missing"),
		}},
	}
	for _, tc := range notFoundCreates {
		t.Run(tc.name, func(t *testing.T) {
			_, err := alice.client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{Input: tc.input}))
			connectErr := requireCode(t, err, connect.CodeNotFound)
			if connectErr.Message() != "referenced record not found" {
				t.Fatalf("message = %q", connectErr.Message())
			}
		})
	}
	crossUpdate, err := bob.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
		Id: created.GetId(),
		Value: &conversationv1.ThreadUpdateValue{
			Title: &conversationv1.NullableString{Value: strPtr("hack")},
		},
	}))
	if crossUpdate != nil {
		t.Fatalf("cross-user update returned %#v", crossUpdate)
	}
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.client.DeleteThread(ctx, connect.NewRequest(&conversationv1.DeleteThreadRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	// Conflicts map to AlreadyExists without leaking SQL/values.
	createThreadForTest := func(t *testing.T, client conversationv1connect.ConversationServiceClient, input *conversationv1.ThreadCreateInput) (*conversationv1.Thread, error) {
		t.Helper()
		resp, err := client.CreateThread(ctx, connect.NewRequest(&conversationv1.CreateThreadRequest{Input: input}))
		if err != nil {
			return nil, err
		}
		return resp.Msg.GetThread(), nil
	}
	if _, err := createThreadForTest(t, alice.client, &conversationv1.ThreadCreateInput{
		Id: strPtr("thd_dup"), Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_a",
	}); err != nil {
		t.Fatalf("create thd_dup: %v", err)
	}
	_, err = createThreadForTest(t, alice.client, &conversationv1.ThreadCreateInput{
		Id: strPtr("thd_dup"), Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_a",
	})
	connectErr := requireCode(t, err, connect.CodeAlreadyExists)
	if connectErr.Message() != "thread id already exists" {
		t.Fatalf("id conflict message = %q", connectErr.Message())
	}
	if _, err := createThreadForTest(t, alice.client, &conversationv1.ThreadCreateInput{
		Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_a", ClientId: strPtr("client-dup"),
	}); err != nil {
		t.Fatalf("create client-dup: %v", err)
	}
	_, err = createThreadForTest(t, alice.client, &conversationv1.ThreadCreateInput{
		Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_a", ClientId: strPtr("client-dup"),
	})
	connectErr = requireCode(t, err, connect.CodeAlreadyExists)
	if connectErr.Message() != "thread client id already exists for user" {
		t.Fatalf("client conflict message = %q", connectErr.Message())
	}
	if strings.Contains(connectErr.Message(), "client-dup") || strings.Contains(connectErr.Message(), "INSERT") {
		t.Fatalf("conflict message leaked: %q", connectErr.Message())
	}

	// Delete is scoped/idempotent; DeleteAll only removes caller-created live rows.
	deleteResp, err := alice.client.DeleteThread(ctx, connect.NewRequest(&conversationv1.DeleteThreadRequest{Id: created.GetId()}))
	if err != nil || deleteResp.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteThread = %#v, %v", deleteResp, err)
	}
	_, err = alice.client.DeleteThread(ctx, connect.NewRequest(&conversationv1.DeleteThreadRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: created.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	// Bob has one live thread that alice's DeleteAll must not touch.
	if _, err := createThreadForTest(t, bob.client, &conversationv1.ThreadCreateInput{
		Type: conversationv1.ThreadType_THREAD_TYPE_CONTINUATION, TopicId: "tpc_bob",
	}); err != nil {
		t.Fatalf("bob create thread: %v", err)
	}
	deleteAllResp, err := alice.client.DeleteAllThreads(ctx, connect.NewRequest(&conversationv1.DeleteAllThreadsRequest{}))
	if err != nil || deleteAllResp.Msg.GetDeleted() < 1 {
		t.Fatalf("DeleteAllThreads = %#v, %v", deleteAllResp, err)
	}
	if _, err := bob.client.ListThreads(ctx, connect.NewRequest(&conversationv1.ListThreadsRequest{})); err != nil {
		t.Fatalf("bob ListThreads after alice DeleteAll: %v", err)
	}
}

func TestThreadHandlerListFiltersPaginationAndScopeIsolation(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob", "carol"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	insertWorkspace(t, "ws2", "carol")
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertRawTopic(t, "tpc_alice_personal", "alice", "", "", "", "Alice personal")
	insertRawTopic(t, "tpc_bob_personal", "bob", "", "", "", "Bob personal")
	insertRawTopic(t, "tpc_alice_ws1_pub", "alice", "ws1", "public", "", "Alice ws public")
	insertRawTopic(t, "tpc_alice_ws1_priv", "alice", "ws1", "private", "", "Alice ws private")
	insertRawTopic(t, "tpc_bob_ws1_pub", "bob", "ws1", "public", "", "Bob ws public")
	insertRawTopic(t, "tpc_bob_ws1_priv", "bob", "ws1", "private", "", "Bob ws private")
	insertRawTopic(t, "tpc_carol_ws2_pub", "carol", "ws2", "public", "", "Carol ws2 public")
	insertRawTopic(t, "tpc_ws1_visitor", "alice", "ws1", "public", "visitor-1", "Visitor")
	insertRawTopic(t, "tpc_ws1_trashed", "alice", "ws1", "public", "", "Trashed")
	insertRawTopic(t, "tpc_ws1_deleted_at_only", "alice", "ws1", "public", "", "Deleted at only")
	execSQL(t, `UPDATE topics SET is_deleted = TRUE WHERE id = 'tpc_ws1_trashed'`)
	execSQL(t, `UPDATE topics SET deleted_at = $1 WHERE id = 'tpc_ws1_deleted_at_only'`, apiMessageTime(time.Hour))

	base := apiMessageTime(0)
	deletedAt := base.Add(time.Hour)
	ws1 := "ws1"
	ws2 := "ws2"
	threads := []apiThreadFixture{
		{ID: "thd_a1", TopicID: "tpc_alice_personal", UserID: "alice", Type: "continuation",
			Status: strPtr("active"), AgentID: strPtr("agt_a"), GroupID: strPtr("grp_a"),
			CreatedAt: base, UpdatedAt: base},
		{ID: "thd_a2", TopicID: "tpc_alice_personal", UserID: "alice", Type: "standalone",
			Status: strPtr("completed"), ParentThreadID: strPtr("thd_a1"),
			CreatedAt: base, UpdatedAt: base.Add(time.Minute)},
		{ID: "thd_a3", TopicID: "tpc_alice_personal", UserID: "alice", Type: "eval",
			Status: strPtr("failed"), CreatedAt: base, UpdatedAt: base.Add(2 * time.Minute)},
		{ID: "thd_bpersonal", TopicID: "tpc_bob_personal", UserID: "bob", Type: "continuation",
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base.Add(3 * time.Minute)},
		{ID: "thd_aws_pub", TopicID: "tpc_alice_ws1_pub", UserID: "alice", WorkspaceID: &ws1,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base},
		{ID: "thd_aws_priv", TopicID: "tpc_alice_ws1_priv", UserID: "alice", WorkspaceID: &ws1,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base},
		{ID: "thd_bws_pub", TopicID: "tpc_bob_ws1_pub", UserID: "bob", WorkspaceID: &ws1,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base},
		{ID: "thd_bws_priv", TopicID: "tpc_bob_ws1_priv", UserID: "bob", WorkspaceID: &ws1,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base},
		{ID: "thd_cws2", TopicID: "tpc_carol_ws2_pub", UserID: "carol", WorkspaceID: &ws2,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base},
		{ID: "thd_ws_visitor", TopicID: "tpc_ws1_visitor", UserID: "alice", WorkspaceID: &ws1,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base},
		{ID: "thd_ws_trashed_topic", TopicID: "tpc_ws1_trashed", UserID: "alice", WorkspaceID: &ws1,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base},
		{ID: "thd_ws_deleted_at_only", TopicID: "tpc_ws1_deleted_at_only", UserID: "alice", WorkspaceID: &ws1,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base},
		{ID: "thd_ws_softdeleted", TopicID: "tpc_alice_ws1_pub", UserID: "alice", WorkspaceID: &ws1,
			Status: strPtr("active"), CreatedAt: base, UpdatedAt: base, DeletedAt: &deletedAt, IsDeleted: boolPtr(true)},
	}
	for _, thread := range threads {
		insertAPIThreadFixture(t, thread)
	}

	ctx := topicTestContext(t)
	alicePersonal := startTopicServer(t, testDB, testActor(t, "alice", ""))
	bobPersonal := startTopicServer(t, testDB, testActor(t, "bob", ""))
	aliceWS1 := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bobWS1 := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))
	aliceWS2 := startTopicServer(t, testDB, testActor(t, "alice", "ws2"))

	requireThreadSet := func(label string, resp *conversationv1.ListThreadsResponse, want ...string) {
		t.Helper()
		got := make(map[string]struct{}, len(resp.GetItems()))
		for _, item := range resp.GetItems() {
			got[item.GetId()] = struct{}{}
		}
		if len(got) != len(want) || int(resp.GetTotal()) != len(want) {
			t.Fatalf("%s = %v (total %d), want %v", label, got, resp.GetTotal(), want)
		}
		for _, id := range want {
			if _, ok := got[id]; !ok {
				t.Fatalf("%s = %v, want %v", label, got, want)
			}
		}
	}
	list := func(t *testing.T, server topicTestServer, req *conversationv1.ListThreadsRequest) *conversationv1.ListThreadsResponse {
		t.Helper()
		resp, err := server.client.ListThreads(ctx, connect.NewRequest(req))
		if err != nil {
			t.Fatalf("ListThreads: %v", err)
		}
		return resp.Msg
	}
	requireOrdered := func(label string, resp *conversationv1.ListThreadsResponse, want ...string) {
		t.Helper()
		got := make([]string, 0, len(resp.GetItems()))
		for _, item := range resp.GetItems() {
			got = append(got, item.GetId())
		}
		if len(got) != len(want) {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s = %v, want %v", label, got, want)
			}
		}
	}

	ordered := list(t, alicePersonal, &conversationv1.ListThreadsRequest{})
	requireOrdered("alice personal all", ordered, "thd_a3", "thd_a2", "thd_a1")
	if ordered.GetTotal() != 3 {
		t.Fatalf("alice personal total = %d, want 3", ordered.GetTotal())
	}
	requireThreadSet("alice personal topic filter", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		TopicId: strPtr("tpc_alice_personal"),
	}), "thd_a1", "thd_a2", "thd_a3")
	requireOrdered("parent null filter", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		ParentThreadId: strPtr(""),
	}), "thd_a3", "thd_a1")
	requireOrdered("parent value filter", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		ParentThreadId: strPtr("thd_a1"),
	}), "thd_a2")
	requireOrdered("agent value filter", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		AgentId: strPtr("agt_a"),
	}), "thd_a1")
	requireOrdered("agent null filter", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		AgentId: strPtr(""),
	}), "thd_a3", "thd_a2")
	requireOrdered("group value filter", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		GroupId: strPtr("grp_a"),
	}), "thd_a1")
	requireThreadSet("types filter", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		Types: []conversationv1.ThreadType{
			conversationv1.ThreadType_THREAD_TYPE_EVAL,
			conversationv1.ThreadType_THREAD_TYPE_STANDALONE,
		},
	}), "thd_a3", "thd_a2")
	requireThreadSet("statuses filter", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		Statuses: []conversationv1.ThreadStatus{
			conversationv1.ThreadStatus_THREAD_STATUS_FAILED,
			conversationv1.ThreadStatus_THREAD_STATUS_COMPLETED,
		},
	}), "thd_a3", "thd_a2")
	requireOrdered("page 0", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		Current: int32Ptr(0), PageSize: int32Ptr(2),
	}), "thd_a3", "thd_a2")
	pageOne := list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		Current: int32Ptr(1), PageSize: int32Ptr(2),
	})
	requireOrdered("page 1", pageOne, "thd_a1")
	if pageOne.GetTotal() != 3 {
		t.Fatalf("page 1 total = %d, want 3", pageOne.GetTotal())
	}
	requireOrdered("page beyond", list(t, alicePersonal, &conversationv1.ListThreadsRequest{
		Current: int32Ptr(2), PageSize: int32Ptr(2),
	}))
	requireThreadSet("bob personal", list(t, bobPersonal, &conversationv1.ListThreadsRequest{}), "thd_bpersonal")

	// Workspace isolation and visibility gates.
	requireThreadSet("alice ws1", list(t, aliceWS1, &conversationv1.ListThreadsRequest{}),
		"thd_aws_pub", "thd_aws_priv", "thd_bws_pub", "thd_ws_deleted_at_only")
	requireThreadSet("bob ws1", list(t, bobWS1, &conversationv1.ListThreadsRequest{}),
		"thd_aws_pub", "thd_bws_pub", "thd_bws_priv", "thd_ws_deleted_at_only")
	requireThreadSet("alice ws2 sees ws2 public", list(t, aliceWS2, &conversationv1.ListThreadsRequest{}), "thd_cws2")

	for _, id := range []string{
		"thd_bpersonal", "thd_aws_pub", "thd_aws_priv", "thd_bws_pub",
		"thd_ws_visitor", "thd_ws_trashed_topic", "thd_ws_softdeleted",
	} {
		_, err := alicePersonal.client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: id}))
		requireCode(t, err, connect.CodeNotFound)
	}
	for _, id := range []string{"thd_a1", "thd_a2", "thd_aws_priv"} {
		_, err := bobPersonal.client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: id}))
		requireCode(t, err, connect.CodeNotFound)
		_, err = bobPersonal.client.DeleteThread(ctx, connect.NewRequest(&conversationv1.DeleteThreadRequest{Id: id}))
		requireCode(t, err, connect.CodeNotFound)
	}
	for _, id := range []string{"thd_bws_priv", "thd_ws_visitor", "thd_ws_trashed_topic", "thd_ws_softdeleted"} {
		_, err := aliceWS1.client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: id}))
		requireCode(t, err, connect.CodeNotFound)
	}

	// Workspace teammate can update a public thread in the same workspace.
	if _, err := aliceWS1.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
		Id: "thd_bws_pub",
		Value: &conversationv1.ThreadUpdateValue{
			Title: &conversationv1.NullableString{Value: strPtr("teammate update")},
		},
	})); err != nil {
		t.Fatalf("workspace update teammate public thread: %v", err)
	}
	_, err := aliceWS1.client.UpdateThread(ctx, connect.NewRequest(&conversationv1.UpdateThreadRequest{
		Id: "thd_bws_priv",
		Value: &conversationv1.ThreadUpdateValue{
			Title: &conversationv1.NullableString{Value: strPtr("hack")},
		},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Forged identity headers cannot override the verified ActorContext.
	forged := startTopicServer(t, testDB, testActor(t, "bob", ""), withRequestHeaders(map[string]string{
		"X-User-Id":      "alice",
		"X-Workspace-Id": "ws1",
	}))
	requireThreadSet("forged headers bob personal", list(t, forged, &conversationv1.ListThreadsRequest{}), "thd_bpersonal")
	_, err = forged.client.GetThread(ctx, connect.NewRequest(&conversationv1.GetThreadRequest{Id: "thd_a1"}))
	requireCode(t, err, connect.CodeNotFound)

	// DeleteAll removes only caller-created live threads in caller scope.
	deleted, err := aliceWS1.client.DeleteAllThreads(ctx, connect.NewRequest(&conversationv1.DeleteAllThreadsRequest{}))
	if err != nil || deleted.Msg.GetDeleted() != 3 {
		t.Fatalf("alice ws1 DeleteAllThreads = %#v, %v", deleted, err)
	}
	requireThreadSet("bob ws1 after alice DeleteAll", list(t, bobWS1, &conversationv1.ListThreadsRequest{}),
		"thd_bws_pub", "thd_bws_priv")
	requireOrdered("alice personal after ws DeleteAll", list(t, alicePersonal, &conversationv1.ListThreadsRequest{}),
		"thd_a3", "thd_a2", "thd_a1")
}
