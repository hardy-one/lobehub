package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

func setupHistoryJobStoreScope(t *testing.T) {
	t.Helper()
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertRawAgent(t, "agt_hj_personal", "alice", nil, "public", "hj-personal", false)
	insertRawAgent(t, "agt_hj_bob", "bob", nil, "public", "hj-bob", false)
	insertRawAgent(t, "agt_hj_ws_pub", "alice", strPtr(wsOne), "public", "hj-ws-pub", false)
	insertRawAgent(t, "agt_hj_ws_priv_bob", "bob", strPtr(wsOne), "private", "hj-ws-priv-bob", false)
	insertRawAgent(t, "agt_hj_ws_two", "alice", strPtr(wsTwo), "public", "hj-ws-two", false)
	insertTopic(t, "tpc_hj_personal", "alice", nil, strPtr("agt_hj_personal"), strPtr("public"))
	insertTopic(t, "tpc_hj_bob", "bob", nil, strPtr("agt_hj_bob"), strPtr("public"))
	insertTopic(t, "tpc_hj_ws_1", "alice", strPtr(wsOne), strPtr("agt_hj_ws_pub"), strPtr("public"))
	insertTopic(t, "tpc_hj_ws_2", "alice", strPtr(wsOne), strPtr("agt_hj_ws_pub"), strPtr("public"))
	insertTopic(t, "tpc_hj_ws_priv_bob", "bob", strPtr(wsOne), strPtr("agt_hj_ws_priv_bob"), strPtr("private"))
	insertTopic(t, "tpc_hj_ws_two", "alice", strPtr(wsTwo), strPtr("agt_hj_ws_two"), strPtr("public"))
	insertGroup(t, "grp_hj_ws", "alice", strPtr(wsOne), "public")
	insertGroup(t, "grp_hj_ws_two", "alice", strPtr(wsTwo), "public")
	insertSession(t, "ssn_hj_ws", "alice", strPtr(wsOne))
	insertSession(t, "ssn_hj_ws_two", "alice", strPtr(wsTwo))
	insertSession(t, "ssn_hj_personal", "alice", nil)
}

func TestAgentHistoryJobStoreCreateGetListStatusAssociationsAndScope(t *testing.T) {
	setupHistoryJobStoreScope(t)
	ctx := context.Background()
	clock := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return clock }
	alice := store.NewAgentHistoryJobStore(pgtest.DB, store.AgentHistoryJobStoreOptions{UserID: "alice", Clock: nowFn})
	bob := store.NewAgentHistoryJobStore(pgtest.DB, store.AgentHistoryJobStoreOptions{UserID: "bob", Clock: nowFn})
	aliceWS := store.NewAgentHistoryJobStore(pgtest.DB, store.AgentHistoryJobStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: nowFn,
	})
	bobWS := store.NewAgentHistoryJobStore(pgtest.DB, store.AgentHistoryJobStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: nowFn,
	})
	aliceWS2 := store.NewAgentHistoryJobStore(pgtest.DB, store.AgentHistoryJobStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: nowFn,
	})

	activity1 := clock.Add(-20 * time.Minute)
	activity2 := clock.Add(-10 * time.Minute)
	created, err := alice.Create(ctx, store.CreateAgentHistoryJobInput{
		ID:   "ahj_test_1",
		Type: "copy",
		Payload: map[string]any{
			"agents": []any{map[string]any{
				"sourceAgentId": "agt_src",
				"newAgentId":    "agt_hj_ws_pub",
			}},
			"group": map[string]any{
				"sourceGroupId": "grp_src",
				"newGroupId":    "grp_hj_ws",
			},
		},
		AgentIDs:          []string{"agt_hj_ws_pub"},
		SessionIDs:        []string{"ssn_hj_ws"},
		GroupIDs:          []string{"grp_hj_ws"},
		TargetUserID:      "alice",
		TargetWorkspaceID: strPtr(wsOne),
		Topics: []store.AgentHistoryJobTopicInput{
			{TopicID: "tpc_hj_ws_1", ActivityAt: activity1, Payload: map[string]any{"sourceTopicId": "src1"}},
			{TopicID: "tpc_hj_ws_2", Priority: true, ActivityAt: activity2, Payload: map[string]any{"sourceTopicId": "src2"}},
		},
	})
	if err != nil {
		t.Fatalf("Create history job: %v", err)
	}
	if created.ID != "ahj_test_1" || created.Status != "pending" || created.Type != "copy" ||
		created.Payload == nil || created.TargetUserID != "alice" ||
		created.SourceUserID != "alice" || created.SourceWorkspaceID != nil ||
		created.TargetWorkspaceID == nil || *created.TargetWorkspaceID != wsOne ||
		created.TotalTopics != 2 || created.CompletedTopics != 0 || created.CompletedAt != nil ||
		len(created.AgentIDs) != 1 || created.AgentIDs[0] != "agt_hj_ws_pub" ||
		len(created.SessionIDs) != 1 || created.SessionIDs[0] != "ssn_hj_ws" ||
		len(created.GroupIDs) != 1 || created.GroupIDs[0] != "grp_hj_ws" ||
		!created.AccessedAt.Equal(clock) || !created.CreatedAt.Equal(clock) ||
		!created.UpdatedAt.Equal(clock) {
		t.Fatalf("created history job = %#v", created)
	}
	if len(created.Agents) != 1 || created.Agents[0].JobID != "ahj_test_1" ||
		created.Agents[0].AgentID != "agt_hj_ws_pub" || created.Agents[0].ID == "" {
		t.Fatalf("created agents = %#v", created.Agents)
	}
	if len(created.Groups) != 1 || created.Groups[0].GroupID != "grp_hj_ws" ||
		created.Groups[0].JobID != "ahj_test_1" || created.Groups[0].ID == "" {
		t.Fatalf("created groups = %#v", created.Groups)
	}
	if len(created.Topics) != 2 || created.Topics[0].TopicID != "tpc_hj_ws_2" ||
		!created.Topics[0].Priority || created.Topics[1].TopicID != "tpc_hj_ws_1" ||
		created.Topics[1].Priority || created.Topics[0].Payload["sourceTopicId"] != "src2" {
		t.Fatalf("created topics = %#v", created.Topics)
	}

	// Validation and transactional rollback on out-of-scope references.
	for _, bad := range []store.CreateAgentHistoryJobInput{
		{ID: "ahj_bad_1", Type: "move", TargetUserID: "alice"},
		{ID: "ahj_bad_2", Type: "copy", Payload: map[string]any{"agents": []any{}}, TargetUserID: "alice"},
		{ID: "ahj_bad_3", Type: "copy", TargetUserID: "alice", TotalTopics: -1},
		{ID: "ahj_bad_4", Type: "copy", TargetUserID: "alice", TotalTopics: 2,
			Topics: []store.AgentHistoryJobTopicInput{{TopicID: "tpc_hj_ws_1", ActivityAt: activity1}}},
		{ID: "ahj_bad_5", Type: "copy", TargetUserID: "alice",
			AgentIDs: []string{"agt_hj_ws_pub", "agt_hj_ws_pub"}, TargetWorkspaceID: strPtr(wsOne)},
		{ID: "ahj_bad_6", Type: "copy", TargetUserID: "alice",
			Topics: []store.AgentHistoryJobTopicInput{
				{TopicID: "tpc_hj_ws_1", ActivityAt: activity1},
				{TopicID: "tpc_hj_ws_1", ActivityAt: activity1},
			}, TargetWorkspaceID: strPtr(wsOne)},
		{ID: "ahj_bad_7", Type: "copy", TargetUserID: "alice",
			Topics: []store.AgentHistoryJobTopicInput{{TopicID: "tpc_hj_ws_1"}}, TargetWorkspaceID: strPtr(wsOne)},
	} {
		if _, err := alice.Create(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid create %#v err = %v", bad, err)
		}
	}
	for _, bad := range []store.CreateAgentHistoryJobInput{
		{ID: "ahj_ref_1", Type: "copy", TargetUserID: "alice", TargetWorkspaceID: strPtr(wsOne),
			AgentIDs: []string{"agt_hj_ws_priv_bob"}},
		{ID: "ahj_ref_2", Type: "copy", TargetUserID: "alice", TargetWorkspaceID: strPtr(wsOne),
			AgentIDs: []string{"agt_hj_ws_two"}},
		{ID: "ahj_ref_3", Type: "copy", TargetUserID: "alice", TargetWorkspaceID: strPtr(wsOne),
			Topics: []store.AgentHistoryJobTopicInput{{TopicID: "tpc_hj_ws_priv_bob", ActivityAt: activity1}}},
		{ID: "ahj_ref_4", Type: "copy", TargetUserID: "alice", TargetWorkspaceID: strPtr(wsOne),
			SessionIDs: []string{"ssn_hj_ws_two"}},
		{ID: "ahj_ref_5", Type: "copy", TargetUserID: "alice", TargetWorkspaceID: strPtr(wsOne),
			GroupIDs: []string{"grp_hj_ws_two"}},
	} {
		if _, err := alice.Create(ctx, bad); !errors.Is(err, store.ErrReferenceViolation) {
			t.Fatalf("out-of-scope create %#v err = %v", bad, err)
		}
	}
	if count := countRows(t, `SELECT count(*) FROM agent_history_jobs`); count != 1 {
		t.Fatalf("jobs after failed creates = %d", count)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_history_job_agents`); count != 1 {
		t.Fatalf("agent junctions after failed creates = %d", count)
	}

	// Get visibility from personal and workspace contexts.
	if got, err := alice.Get(ctx, "ahj_test_1"); err != nil || got.ID != created.ID {
		t.Fatalf("alice personal Get = %#v err=%v", got, err)
	}
	if got, err := aliceWS.Get(ctx, "ahj_test_1"); err != nil || got.ID != created.ID {
		t.Fatalf("aliceWS Get = %#v err=%v", got, err)
	}
	for name, scoped := range map[string]*store.AgentHistoryJobStore{
		"bob": bob, "bobWS": bobWS, "aliceWS2": aliceWS2,
	} {
		if _, err := scoped.Get(ctx, "ahj_test_1"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("%s Get err = %v", name, err)
		}
	}

	clock = clock.Add(time.Minute)
	personalJob, err := alice.Create(ctx, store.CreateAgentHistoryJobInput{
		ID: "ahj_personal", Type: "copy", TargetUserID: "alice",
		Payload:  map[string]any{"agents": []any{map[string]any{"sourceAgentId": "a", "newAgentId": "agt_hj_personal"}}},
		AgentIDs: []string{"agt_hj_personal"},
		Topics: []store.AgentHistoryJobTopicInput{{
			TopicID: "tpc_hj_personal", ActivityAt: activity1,
		}},
	})
	if err != nil {
		t.Fatalf("Create personal history job: %v", err)
	}
	clock = clock.Add(time.Minute)
	transferJob, err := aliceWS.Create(ctx, store.CreateAgentHistoryJobInput{
		ID: "ahj_transfer", Type: "transfer", TargetUserID: "alice", TargetWorkspaceID: strPtr(wsTwo),
		Payload: map[string]any{
			"detachSessionIds": []any{"ssn_old"},
			"agentIdRemap": []any{map[string]any{
				"sourceAgentId": "agt_src", "newAgentId": "agt_hj_ws_two",
			}},
		},
		AgentIDs:   []string{"agt_hj_ws_two"},
		GroupIDs:   []string{"grp_hj_ws_two"},
		SessionIDs: []string{"ssn_hj_ws_two"},
		Topics: []store.AgentHistoryJobTopicInput{{
			TopicID: "tpc_hj_ws_two", ActivityAt: activity2,
		}},
	})
	if err != nil {
		t.Fatalf("Create transfer history job: %v", err)
	}
	if transferJob.SourceWorkspaceID == nil || *transferJob.SourceWorkspaceID != wsOne ||
		transferJob.TargetWorkspaceID == nil || *transferJob.TargetWorkspaceID != wsTwo {
		t.Fatalf("transfer scopes = %#v", transferJob)
	}
	if _, err := aliceWS.Get(ctx, transferJob.ID); err != nil {
		t.Fatalf("aliceWS Get transfer: %v", err)
	}
	if _, err := aliceWS2.Get(ctx, transferJob.ID); err != nil {
		t.Fatalf("aliceWS2 Get transfer: %v", err)
	}
	if _, err := alice.Get(ctx, transferJob.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("personal Get transfer err = %v", err)
	}

	// List scope, filters and pagination.
	personalList, total, err := alice.List(ctx, store.ListAgentHistoryJobsParams{})
	if err != nil || total != 2 || len(personalList) != 2 ||
		personalList[0].ID != personalJob.ID || personalList[1].ID != created.ID {
		t.Fatalf("alice personal List = %#v total=%d err=%v", personalList, total, err)
	}
	wsOneList, total, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{})
	if err != nil || total != 2 || len(wsOneList) != 2 ||
		wsOneList[0].ID != transferJob.ID || wsOneList[1].ID != created.ID {
		t.Fatalf("aliceWS List = %#v total=%d err=%v", wsOneList, total, err)
	}
	wsTwoList, total, err := aliceWS2.List(ctx, store.ListAgentHistoryJobsParams{})
	if err != nil || total != 1 || len(wsTwoList) != 1 || wsTwoList[0].ID != transferJob.ID {
		t.Fatalf("aliceWS2 List = %#v total=%d err=%v", wsTwoList, total, err)
	}
	statusPending := "pending"
	typeCopy := "copy"
	filtered, total, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{
		Status: &statusPending, Type: &typeCopy,
	})
	if err != nil || total != 1 || len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("List filtered status/type = %#v total=%d err=%v", filtered, total, err)
	}
	byAgent, total, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{
		AgentID: strPtr("agt_hj_ws_pub"),
	})
	if err != nil || total != 1 || len(byAgent) != 1 || byAgent[0].ID != created.ID {
		t.Fatalf("List by agent = %#v total=%d err=%v", byAgent, total, err)
	}
	byGroup, total, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{
		GroupID: strPtr("grp_hj_ws"),
	})
	if err != nil || total != 1 || len(byGroup) != 1 || byGroup[0].ID != created.ID {
		t.Fatalf("List by group = %#v total=%d err=%v", byGroup, total, err)
	}
	byTopic, total, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{
		TopicID: strPtr("tpc_hj_ws_2"),
	})
	if err != nil || total != 1 || len(byTopic) != 1 || byTopic[0].ID != created.ID {
		t.Fatalf("List by topic = %#v total=%d err=%v", byTopic, total, err)
	}
	page, total, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{Limit: 1, Offset: 1})
	if err != nil || total != 2 || len(page) != 1 || page[0].ID != created.ID {
		t.Fatalf("List page = %#v total=%d err=%v", page, total, err)
	}
	fromFiltered, total, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{
		CreatedFrom: quotaTimePtr(transferJob.CreatedAt), CreatedTo: quotaTimePtr(transferJob.CreatedAt),
	})
	if err != nil || total != 1 || len(fromFiltered) != 1 || fromFiltered[0].ID != transferJob.ID {
		t.Fatalf("List created range = %#v total=%d err=%v", fromFiltered, total, err)
	}
	if _, _, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{Status: strPtr("bad")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid status filter err = %v", err)
	}
	if _, _, err := aliceWS.List(ctx, store.ListAgentHistoryJobsParams{Type: strPtr("bad")}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid type filter err = %v", err)
	}

	// Status transitions and progress constraints.
	clock = clock.Add(time.Minute)
	progressed, err := aliceWS.UpdateStatus(ctx, "ahj_test_1", store.UpdateAgentHistoryJobStatusInput{
		Status: "pending", CompletedTopics: quotaIntPtr(1),
	})
	if err != nil || progressed.Status != "pending" || progressed.CompletedTopics != 1 ||
		progressed.CompletedAt != nil || !progressed.UpdatedAt.Equal(clock) {
		t.Fatalf("progress update = %#v err=%v", progressed, err)
	}
	if _, err := aliceWS.UpdateStatus(ctx, "ahj_test_1", store.UpdateAgentHistoryJobStatusInput{
		Status: "pending", CompletedTopics: quotaIntPtr(0),
	}); !errors.Is(err, store.ErrHistoryJobInvalidState) {
		t.Fatalf("decreasing progress err = %v", err)
	}
	if _, err := aliceWS.UpdateStatus(ctx, "ahj_test_1", store.UpdateAgentHistoryJobStatusInput{
		Status: "pending", CompletedAt: quotaTimePtr(clock),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("pending completed_at err = %v", err)
	}
	if _, err := aliceWS.UpdateStatus(ctx, "ahj_test_1", store.UpdateAgentHistoryJobStatusInput{
		Status: "pending", CompletedTopics: quotaIntPtr(3),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("completed beyond total err = %v", err)
	}
	completedAt := clock.Add(time.Second)
	completed, err := aliceWS.UpdateStatus(ctx, "ahj_test_1", store.UpdateAgentHistoryJobStatusInput{
		Status: "completed", CompletedTopics: quotaIntPtr(2), CompletedAt: quotaTimePtr(completedAt),
	})
	if err != nil || completed.Status != "completed" || completed.CompletedTopics != 2 ||
		completed.CompletedAt == nil || !completed.CompletedAt.Equal(completedAt) {
		t.Fatalf("complete update = %#v err=%v", completed, err)
	}
	if _, err := aliceWS.UpdateStatus(ctx, "ahj_test_1", store.UpdateAgentHistoryJobStatusInput{
		Status: "pending",
	}); !errors.Is(err, store.ErrHistoryJobInvalidState) {
		t.Fatalf("completed->pending err = %v", err)
	}
	if _, err := aliceWS.UpdateStatus(ctx, "ahj_test_1", store.UpdateAgentHistoryJobStatusInput{
		Status: "completed", CompletedTopics: quotaIntPtr(1),
	}); !errors.Is(err, store.ErrHistoryJobInvalidState) {
		t.Fatalf("completed decrease err = %v", err)
	}
	repeatCompleted, err := aliceWS.UpdateStatus(ctx, "ahj_test_1", store.UpdateAgentHistoryJobStatusInput{
		Status: "completed",
	})
	if err != nil || repeatCompleted.CompletedTopics != 2 || repeatCompleted.CompletedAt == nil ||
		!repeatCompleted.CompletedAt.Equal(completedAt) {
		t.Fatalf("repeat completed = %#v err=%v", repeatCompleted, err)
	}
	autoCompleted, err := alice.UpdateStatus(ctx, personalJob.ID, store.UpdateAgentHistoryJobStatusInput{
		Status: "completed",
	})
	if err != nil || autoCompleted.CompletedTopics != 1 || autoCompleted.CompletedAt == nil ||
		!autoCompleted.CompletedAt.Equal(clock) {
		t.Fatalf("auto completed = %#v err=%v", autoCompleted, err)
	}
	if _, err := bob.UpdateStatus(ctx, "ahj_transfer", store.UpdateAgentHistoryJobStatusInput{
		Status: "completed",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-scope UpdateStatus err = %v", err)
	}

	// Prioritize topic.
	prioritized, err := aliceWS2.PrioritizeTopic(ctx, "ahj_transfer", "tpc_hj_ws_two")
	if err != nil || !prioritized.Priority || prioritized.TopicID != "tpc_hj_ws_two" {
		t.Fatalf("PrioritizeTopic = %#v err=%v", prioritized, err)
	}
	if _, err := aliceWS2.PrioritizeTopic(ctx, "ahj_transfer", "missing-topic"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing topic prioritize err = %v", err)
	}
	if _, err := aliceWS.PrioritizeTopic(ctx, "ahj_test_1", "tpc_hj_ws_1"); !errors.Is(err, store.ErrHistoryJobInvalidState) {
		t.Fatalf("completed job prioritize err = %v", err)
	}
	if _, err := bobWS.PrioritizeTopic(ctx, "ahj_test_1", "tpc_hj_ws_1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-scope prioritize err = %v", err)
	}

	// Delete cascades and FK behavior.
	if deleted, err := bob.Delete(ctx, transferJob.ID); err != nil || deleted {
		t.Fatalf("cross-scope Delete = %v err=%v", deleted, err)
	}
	if deleted, err := alice.Delete(ctx, personalJob.ID); err != nil || !deleted {
		t.Fatalf("Delete personal job = %v err=%v", deleted, err)
	}
	if deleted, err := alice.Delete(ctx, personalJob.ID); err != nil || deleted {
		t.Fatalf("second Delete = %v err=%v", deleted, err)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_history_jobs WHERE id = 'ahj_personal'`); count != 0 {
		t.Fatalf("deleted job rows = %d", count)
	}
	execSQL(t, `DELETE FROM agents WHERE id = 'agt_hj_ws_pub'`)
	if count := countRows(t, `SELECT count(*) FROM agent_history_job_agents WHERE job_id = 'ahj_test_1'`); count != 0 {
		t.Fatalf("agent junction after agent delete = %d", count)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_history_jobs WHERE id = 'ahj_test_1'`); count != 1 {
		t.Fatalf("job after agent delete = %d", count)
	}
	execSQL(t, `DELETE FROM chat_groups WHERE id = 'grp_hj_ws'`)
	if count := countRows(t, `SELECT count(*) FROM agent_history_job_groups WHERE job_id = 'ahj_test_1'`); count != 0 {
		t.Fatalf("group junction after group delete = %d", count)
	}
	execSQL(t, `DELETE FROM topics WHERE id = 'tpc_hj_ws_2'`)
	if count := countRows(t, `SELECT count(*) FROM agent_history_job_topics WHERE job_id = 'ahj_test_1'`); count != 0 {
		t.Fatalf("topic junction after topic delete = %d", count)
	}
	if deleted, err := aliceWS.Delete(ctx, "ahj_test_1"); err != nil || !deleted {
		t.Fatalf("delete job after cascade = %v err=%v", deleted, err)
	}
	if deleted, err := aliceWS2.Delete(ctx, transferJob.ID); err != nil || !deleted {
		t.Fatalf("delete transfer job = %v err=%v", deleted, err)
	}
}
