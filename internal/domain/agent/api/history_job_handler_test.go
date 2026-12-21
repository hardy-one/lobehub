package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func setupHistoryAPI(t *testing.T) {
	t.Helper()
	resetDatabase(t)
	for _, user := range []string{"alice", "bob", "carol", "eve"} {
		insertUser(t, user)
	}
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertRawAgent(t, "agt_api_hj_personal", "alice", nil, "public", "api-hj-personal", false)
	insertRawAgent(t, "agt_api_hj_ws_pub", "alice", strPtr(wsOne), "public", "api-hj-ws-pub", false)
	insertRawAgent(t, "agt_api_hj_ws_priv", "bob", strPtr(wsOne), "private", "api-hj-ws-priv", false)
	insertRawAgent(t, "agt_api_hj_ws_two", "alice", strPtr(wsTwo), "public", "api-hj-ws-two", false)
	insertTopic(t, "tpc_api_hj_personal", "alice", nil, strPtr("agt_api_hj_personal"), strPtr("public"))
	insertTopic(t, "tpc_api_hj_ws_1", "alice", strPtr(wsOne), strPtr("agt_api_hj_ws_pub"), strPtr("public"))
	insertTopic(t, "tpc_api_hj_ws_2", "alice", strPtr(wsOne), strPtr("agt_api_hj_ws_pub"), strPtr("public"))
	insertTopic(t, "tpc_api_hj_ws_priv", "bob", strPtr(wsOne), strPtr("agt_api_hj_ws_priv"), strPtr("private"))
	insertTopic(t, "tpc_api_hj_ws_two", "alice", strPtr(wsTwo), strPtr("agt_api_hj_ws_two"), strPtr("public"))
	insertGroup(t, "grp_api_hj_ws", "alice", strPtr(wsOne), "public")
	insertGroup(t, "grp_api_hj_ws_two", "alice", strPtr(wsTwo), "public")
	insertSession(t, "ssn_api_hj_personal", "alice", nil)
	insertSession(t, "ssn_api_hj_ws", "alice", strPtr(wsOne))
	insertSession(t, "ssn_api_hj_ws_two", "alice", strPtr(wsTwo))
}

func TestAgentHistoryJobHandlerLifecycleAndScope(t *testing.T) {
	setupHistoryAPI(t)
	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startQuotaAPIServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)
	aliceWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	aliceWS2 := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)
	eve := startQuotaAPIServer(t, pgtest.DB, testActor(t, "eve", ""), opts...)
	carolWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)

	activity1 := clock.Add(-20 * time.Minute)
	activity2 := clock.Add(-10 * time.Minute)
	copyResp, err := alice.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy",
		Payload: mustStruct(t, map[string]any{
			"agents": []any{map[string]any{"sourceAgentId": "agt_src", "newAgentId": "agt_api_hj_ws_pub"}},
			"group":  map[string]any{"sourceGroupId": "grp_src", "newGroupId": "grp_api_hj_ws"},
		}),
		AgentIds:          []string{"agt_api_hj_ws_pub"},
		SessionIds:        []string{"ssn_api_hj_ws"},
		GroupIds:          []string{"grp_api_hj_ws"},
		TargetUserId:      "alice",
		TargetWorkspaceId: strPtr(wsOne),
		Topics: []*agentv1.AgentHistoryJobTopicInput{
			{TopicId: "tpc_api_hj_ws_1", ActivityAt: timestamppb.New(activity1),
				Payload: mustStruct(t, map[string]any{"sourceTopicId": "src1"})},
			{TopicId: "tpc_api_hj_ws_2", Priority: true, ActivityAt: timestamppb.New(activity2),
				Payload: mustStruct(t, map[string]any{"sourceTopicId": "src2"})},
		},
	}))
	if err != nil {
		t.Fatalf("CreateAgentHistoryJob copy: %v", err)
	}
	copyJob := copyResp.Msg.GetJob()
	if copyJob.GetId() == "" || copyJob.GetStatus() != "pending" || copyJob.GetType() != "copy" ||
		copyJob.GetSourceUserId() != "alice" || copyJob.GetSourceWorkspaceId() != "" ||
		copyJob.GetTargetUserId() != "alice" || copyJob.GetTargetWorkspaceId() != wsOne ||
		copyJob.GetTotalTopics() != 2 || copyJob.GetCompletedTopics() != 0 ||
		copyJob.GetCompletedAt() != nil ||
		len(copyJob.GetAgentIds()) != 1 || copyJob.GetAgentIds()[0] != "agt_api_hj_ws_pub" ||
		len(copyJob.GetSessionIds()) != 1 || copyJob.GetSessionIds()[0] != "ssn_api_hj_ws" ||
		len(copyJob.GetGroupIds()) != 1 || copyJob.GetGroupIds()[0] != "grp_api_hj_ws" ||
		len(copyJob.GetAgents()) != 1 || copyJob.GetAgents()[0].GetAgentId() != "agt_api_hj_ws_pub" ||
		len(copyJob.GetGroups()) != 1 || copyJob.GetGroups()[0].GetGroupId() != "grp_api_hj_ws" ||
		len(copyJob.GetTopics()) != 2 ||
		copyJob.GetTopics()[0].GetTopicId() != "tpc_api_hj_ws_2" ||
		!copyJob.GetTopics()[0].GetPriority() ||
		copyJob.GetTopics()[1].GetTopicId() != "tpc_api_hj_ws_1" ||
		copyJob.GetTopics()[0].GetPayload().AsMap()["sourceTopicId"] != "src2" ||
		copyJob.GetCreatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("copy job = %#v", copyJob)
	}
	copyJobID := copyJob.GetId()

	clock = clock.Add(time.Minute)
	personalResp, err := alice.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy",
		Payload: mustStruct(t, map[string]any{
			"agents": []any{map[string]any{"sourceAgentId": "src", "newAgentId": "agt_api_hj_personal"}},
		}),
		AgentIds: []string{"agt_api_hj_personal"},
		Topics: []*agentv1.AgentHistoryJobTopicInput{{
			TopicId: "tpc_api_hj_personal", ActivityAt: timestamppb.New(activity1),
		}},
	}))
	if err != nil {
		t.Fatalf("CreateAgentHistoryJob personal: %v", err)
	}
	personalJob := personalResp.Msg.GetJob()
	if personalJob.GetTargetUserId() != "alice" || personalJob.GetTargetWorkspaceId() != "" ||
		personalJob.GetTotalTopics() != 1 || personalJob.GetSourceUserId() != "alice" {
		t.Fatalf("personal job = %#v", personalJob)
	}

	clock = clock.Add(time.Minute)
	transferResp, err := aliceWS.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "transfer",
		Payload: mustStruct(t, map[string]any{
			"detachSessionIds": []any{"ssn_old"},
			"agentIdRemap": []any{map[string]any{
				"sourceAgentId": "agt_api_hj_ws_pub", "newAgentId": "agt_api_hj_ws_two",
			}},
		}),
		AgentIds:          []string{"agt_api_hj_ws_two"},
		SessionIds:        []string{"ssn_api_hj_ws_two"},
		GroupIds:          []string{"grp_api_hj_ws_two"},
		TargetUserId:      "alice",
		TargetWorkspaceId: strPtr(wsTwo),
		Topics: []*agentv1.AgentHistoryJobTopicInput{{
			TopicId: "tpc_api_hj_ws_two", ActivityAt: timestamppb.New(activity2),
		}},
	}))
	if err != nil {
		t.Fatalf("CreateAgentHistoryJob transfer: %v", err)
	}
	transferJob := transferResp.Msg.GetJob()
	if transferJob.GetSourceWorkspaceId() != wsOne || transferJob.GetTargetWorkspaceId() != wsTwo ||
		transferJob.GetType() != "transfer" {
		t.Fatalf("transfer job = %#v", transferJob)
	}

	// Scope rules, same-scope transfer rejection, and target permissions.
	_, err = aliceWS.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "transfer", TargetUserId: "alice", TargetWorkspaceId: strPtr(wsOne),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = alice.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy", TargetUserId: "bob",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = eve.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy", TargetUserId: "eve", TargetWorkspaceId: strPtr(wsOne),
		AgentIds: []string{"agt_api_hj_ws_pub"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy", TargetUserId: "carol",
		AgentIds: []string{"agt_api_hj_ws_pub"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy", TargetUserId: "alice", TargetWorkspaceId: strPtr(wsOne),
		AgentIds: []string{"agt_api_hj_ws_priv"},
	}))
	requireCode(t, err, connect.CodeNotFound)
	clock = clock.Add(time.Minute)
	bobJobResp, err := bob.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy", TargetWorkspaceId: strPtr(wsOne),
		AgentIds: []string{"agt_api_hj_ws_pub"},
		Topics: []*agentv1.AgentHistoryJobTopicInput{{
			TopicId: "tpc_api_hj_ws_1", ActivityAt: timestamppb.New(activity1),
		}},
	}))
	if err != nil {
		t.Fatalf("bob target workspace copy: %v", err)
	}
	bobJob := bobJobResp.Msg.GetJob()
	if bobJob.GetSourceUserId() != "bob" || bobJob.GetTargetUserId() != "bob" ||
		bobJob.GetTargetWorkspaceId() != wsOne {
		t.Fatalf("bob job = %#v", bobJob)
	}

	// Get visibility.
	if got, err := alice.history.GetAgentHistoryJob(ctx, connect.NewRequest(&agentv1.GetAgentHistoryJobRequest{Id: copyJobID})); err != nil ||
		got.Msg.GetJob().GetId() != copyJobID {
		t.Fatalf("alice personal Get = %#v err=%v", got, err)
	}
	if got, err := aliceWS.history.GetAgentHistoryJob(ctx, connect.NewRequest(&agentv1.GetAgentHistoryJobRequest{Id: copyJobID})); err != nil ||
		got.Msg.GetJob().GetId() != copyJobID {
		t.Fatalf("aliceWS Get = %#v err=%v", got, err)
	}
	for _, client := range []quotaAPIServer{bob, bobWS, aliceWS2} {
		_, err := client.history.GetAgentHistoryJob(ctx, connect.NewRequest(&agentv1.GetAgentHistoryJobRequest{Id: copyJobID}))
		requireCode(t, err, connect.CodeNotFound)
	}
	if _, err := aliceWS2.history.GetAgentHistoryJob(ctx, connect.NewRequest(&agentv1.GetAgentHistoryJobRequest{Id: transferJob.GetId()})); err != nil {
		t.Fatalf("aliceWS2 Get transfer: %v", err)
	}
	_, err = alice.history.GetAgentHistoryJob(ctx, connect.NewRequest(&agentv1.GetAgentHistoryJobRequest{Id: transferJob.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWS.history.GetAgentHistoryJob(ctx, connect.NewRequest(&agentv1.GetAgentHistoryJobRequest{Id: transferJob.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	// List scope, filters and pagination.
	personalList, err := alice.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{}))
	if err != nil || personalList.Msg.GetTotal() != 2 || len(personalList.Msg.GetItems()) != 2 ||
		personalList.Msg.GetItems()[0].GetId() != personalJob.GetId() ||
		personalList.Msg.GetItems()[1].GetId() != copyJobID {
		t.Fatalf("alice personal List = %#v err=%v", personalList, err)
	}
	wsList, err := aliceWS.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{}))
	if err != nil || wsList.Msg.GetTotal() != 2 || len(wsList.Msg.GetItems()) != 2 ||
		wsList.Msg.GetItems()[0].GetId() != transferJob.GetId() ||
		wsList.Msg.GetItems()[1].GetId() != copyJobID {
		t.Fatalf("aliceWS List = %#v err=%v", wsList, err)
	}
	statusPending := "pending"
	typeCopy := "copy"
	filtered, err := aliceWS.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{
		Status: &statusPending, Type: &typeCopy,
	}))
	if err != nil || filtered.Msg.GetTotal() != 1 || filtered.Msg.GetItems()[0].GetId() != copyJobID {
		t.Fatalf("List filtered status/type = %#v err=%v", filtered, err)
	}
	byAgent, err := aliceWS.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{
		AgentId: strPtr("agt_api_hj_ws_pub"),
	}))
	if err != nil || byAgent.Msg.GetTotal() != 1 || byAgent.Msg.GetItems()[0].GetId() != copyJobID {
		t.Fatalf("List by agent = %#v err=%v", byAgent, err)
	}
	byGroup, err := aliceWS.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{
		GroupId: strPtr("grp_api_hj_ws"),
	}))
	if err != nil || byGroup.Msg.GetTotal() != 1 || byGroup.Msg.GetItems()[0].GetId() != copyJobID {
		t.Fatalf("List by group = %#v err=%v", byGroup, err)
	}
	byTopic, err := aliceWS.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{
		TopicId: strPtr("tpc_api_hj_ws_2"),
	}))
	if err != nil || byTopic.Msg.GetTotal() != 1 || byTopic.Msg.GetItems()[0].GetId() != copyJobID {
		t.Fatalf("List by topic = %#v err=%v", byTopic, err)
	}
	page, err := aliceWS.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{
		Limit: 1, Offset: 1,
	}))
	if err != nil || page.Msg.GetTotal() != 2 || len(page.Msg.GetItems()) != 1 ||
		page.Msg.GetItems()[0].GetId() != copyJobID {
		t.Fatalf("List page = %#v err=%v", page, err)
	}
	_, err = aliceWS.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{
		Status: strPtr("invalid"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = aliceWS.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{
		Limit: -1,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Status transitions and progress.
	progressed, err := aliceWS.history.UpdateAgentHistoryJobStatus(ctx, connect.NewRequest(&agentv1.UpdateAgentHistoryJobStatusRequest{
		Id: copyJobID, Status: "pending", CompletedTopics: apiInt32Ptr(1),
	}))
	if err != nil || progressed.Msg.GetJob().GetCompletedTopics() != 1 ||
		progressed.Msg.GetJob().GetCompletedAt() != nil {
		t.Fatalf("UpdateAgentHistoryJobStatus progress = %#v err=%v", progressed, err)
	}
	_, err = aliceWS.history.UpdateAgentHistoryJobStatus(ctx, connect.NewRequest(&agentv1.UpdateAgentHistoryJobStatusRequest{
		Id: copyJobID, Status: "pending", CompletedTopics: apiInt32Ptr(0),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = aliceWS.history.UpdateAgentHistoryJobStatus(ctx, connect.NewRequest(&agentv1.UpdateAgentHistoryJobStatusRequest{
		Id: copyJobID, Status: "pending", CompletedTopics: apiInt32Ptr(3),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	clock = clock.Add(time.Minute)
	completed, err := aliceWS.history.UpdateAgentHistoryJobStatus(ctx, connect.NewRequest(&agentv1.UpdateAgentHistoryJobStatusRequest{
		Id: copyJobID, Status: "completed",
	}))
	if err != nil || completed.Msg.GetJob().GetStatus() != "completed" ||
		completed.Msg.GetJob().GetCompletedTopics() != 2 ||
		completed.Msg.GetJob().GetCompletedAt() == nil ||
		completed.Msg.GetJob().GetCompletedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("complete job = %#v err=%v", completed, err)
	}
	_, err = aliceWS.history.UpdateAgentHistoryJobStatus(ctx, connect.NewRequest(&agentv1.UpdateAgentHistoryJobStatusRequest{
		Id: copyJobID, Status: "pending",
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = aliceWS.history.UpdateAgentHistoryJobStatus(ctx, connect.NewRequest(&agentv1.UpdateAgentHistoryJobStatusRequest{
		Id: copyJobID, Status: "completed", CompletedTopics: apiInt32Ptr(1),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = aliceWS.history.UpdateAgentHistoryJobStatus(ctx, connect.NewRequest(&agentv1.UpdateAgentHistoryJobStatusRequest{
		Id: copyJobID, Status: "invalid",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = bob.history.UpdateAgentHistoryJobStatus(ctx, connect.NewRequest(&agentv1.UpdateAgentHistoryJobStatusRequest{
		Id: copyJobID, Status: "completed",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Prioritize topic.
	prioritized, err := aliceWS2.history.PrioritizeAgentHistoryJobTopic(ctx, connect.NewRequest(&agentv1.PrioritizeAgentHistoryJobTopicRequest{
		JobId: transferJob.GetId(), TopicId: "tpc_api_hj_ws_two",
	}))
	if err != nil || !prioritized.Msg.GetTopic().GetPriority() ||
		prioritized.Msg.GetTopic().GetTopicId() != "tpc_api_hj_ws_two" {
		t.Fatalf("PrioritizeAgentHistoryJobTopic = %#v err=%v", prioritized, err)
	}
	_, err = aliceWS2.history.PrioritizeAgentHistoryJobTopic(ctx, connect.NewRequest(&agentv1.PrioritizeAgentHistoryJobTopicRequest{
		JobId: transferJob.GetId(), TopicId: "missing",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS.history.PrioritizeAgentHistoryJobTopic(ctx, connect.NewRequest(&agentv1.PrioritizeAgentHistoryJobTopicRequest{
		JobId: copyJobID, TopicId: "tpc_api_hj_ws_1",
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = bobWS.history.PrioritizeAgentHistoryJobTopic(ctx, connect.NewRequest(&agentv1.PrioritizeAgentHistoryJobTopicRequest{
		JobId: copyJobID, TopicId: "tpc_api_hj_ws_1",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Delete scope/cascade.
	bobDelete, err := bob.history.DeleteAgentHistoryJob(ctx, connect.NewRequest(&agentv1.DeleteAgentHistoryJobRequest{Id: copyJobID}))
	if err != nil || bobDelete.Msg.GetDeleted() {
		t.Fatalf("cross-scope delete = %#v err=%v", bobDelete, err)
	}
	deleted, err := aliceWS.history.DeleteAgentHistoryJob(ctx, connect.NewRequest(&agentv1.DeleteAgentHistoryJobRequest{Id: copyJobID}))
	if err != nil || !deleted.Msg.GetDeleted() || deleted.Msg.GetId() != copyJobID {
		t.Fatalf("DeleteAgentHistoryJob = %#v err=%v", deleted, err)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_history_job_topics WHERE job_id = $1`, copyJobID); count != 0 {
		t.Fatalf("topic rows after job delete = %d", count)
	}
	_, err = aliceWS.history.GetAgentHistoryJob(ctx, connect.NewRequest(&agentv1.GetAgentHistoryJobRequest{Id: copyJobID}))
	requireCode(t, err, connect.CodeNotFound)
	again, err := aliceWS.history.DeleteAgentHistoryJob(ctx, connect.NewRequest(&agentv1.DeleteAgentHistoryJobRequest{Id: copyJobID}))
	if err != nil || again.Msg.GetDeleted() {
		t.Fatalf("second delete = %#v err=%v", again, err)
	}
	if delTransfer, err := aliceWS2.history.DeleteAgentHistoryJob(ctx, connect.NewRequest(&agentv1.DeleteAgentHistoryJobRequest{
		Id: transferJob.GetId(),
	})); err != nil || !delTransfer.Msg.GetDeleted() {
		t.Fatalf("delete transfer = %#v err=%v", delTransfer, err)
	}

	// Validation on create.
	_, err = alice.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "move", TargetUserId: "alice",
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy", TargetUserId: "alice", TotalTopics: -1,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy", TargetUserId: "alice",
		Topics: []*agentv1.AgentHistoryJobTopicInput{
			{TopicId: "tpc_api_hj_personal"},
			{TopicId: "tpc_api_hj_personal"},
		},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Auth and nil DB.
	missingActor := startQuotaAPIServer(t, pgtest.DB, nil, opts...)
	_, err = missingActor.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	anonymous := startQuotaAPIServer(t, pgtest.DB, testAnonymousActor(t), opts...)
	_, err = anonymous.history.CreateAgentHistoryJob(ctx, connect.NewRequest(&agentv1.CreateAgentHistoryJobRequest{
		Type: "copy", TargetUserId: "alice",
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	nilDB := startQuotaAPIServer(t, nil, testActor(t, "alice", ""), opts...)
	_, err = nilDB.history.ListAgentHistoryJobs(ctx, connect.NewRequest(&agentv1.ListAgentHistoryJobsRequest{}))
	requireGenericInternal(t, err)
}
