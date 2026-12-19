package api_test

import (
	"testing"

	"connectrpc.com/connect"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
)

func TestTopicHandlerSoftDeleteRestorePurge(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client

	t1 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "s1"})
	t2 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "s2"})
	_ = createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "s3"})

	// Soft delete stamps deleted_at/is_deleted on visible live rows, skipping missing ids.
	softResp, err := client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids: []string{t1.GetId(), "tpc_missing"},
	}))
	if err != nil {
		t.Fatalf("SoftDeleteTopics: %v", err)
	}
	if len(softResp.Msg.Topics) != 1 || softResp.Msg.Topics[0].GetId() != t1.GetId() {
		t.Fatalf("SoftDeleteTopics returned %v", softResp.Msg.Topics)
	}
	stamped := softResp.Msg.Topics[0]
	if stamped.IsDeleted == nil || !stamped.GetIsDeleted() || stamped.DeletedAt == nil {
		t.Fatalf("soft deleted row state = is_deleted=%v deleted_at=%v", stamped.IsDeleted, stamped.DeletedAt)
	}
	deletedAt, isDeleted := queryTopicDeleted(t, t1.GetId())
	if !deletedAt.Valid || !isDeleted.Valid || !isDeleted.Bool {
		t.Fatalf("DB soft-delete columns = %v / %v", deletedAt, isDeleted)
	}

	// Trashed rows disappear from ordinary reads/lists and cannot be updated.
	_, err = client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: t1.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	listResp, err := client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{}))
	if err != nil {
		t.Fatalf("GetTopics after soft delete: %v", err)
	}
	if listResp.Msg.Total != 2 || len(listResp.Msg.Items) != 2 {
		t.Fatalf("GetTopics after soft delete = %d items total %d", len(listResp.Msg.Items), listResp.Msg.Total)
	}
	_, err = client.UpdateTopic(ctx, connect.NewRequest(&conversationv1.UpdateTopicRequest{
		Id:    t1.GetId(),
		Value: &conversationv1.TopicUpdateValue{Title: &conversationv1.NullableString{Value: strPtr("while trashed")}},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Repeated soft delete does not restamp the row.
	again, err := client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids: []string{t1.GetId()},
	}))
	if err != nil {
		t.Fatalf("SoftDeleteTopics again: %v", err)
	}
	if len(again.Msg.Topics) != 0 {
		t.Fatalf("repeat soft delete returned %d rows", len(again.Msg.Topics))
	}
	deletedAtAgain, _ := queryTopicDeleted(t, t1.GetId())
	if !deletedAtAgain.Time.Equal(deletedAt.Time) {
		t.Fatalf("soft delete restamped deleted_at: %v -> %v", deletedAt.Time, deletedAtAgain.Time)
	}

	// ListTrashedTopics preserves input order, deduplicates and scopes rows.
	trashed, err := client.ListTrashedTopics(ctx, connect.NewRequest(&conversationv1.ListTrashedTopicsRequest{
		Ids: []string{t2.GetId(), t1.GetId(), t1.GetId(), "tpc_missing"},
	}))
	if err != nil {
		t.Fatalf("ListTrashedTopics: %v", err)
	}
	if len(trashed.Msg.Topics) != 1 || trashed.Msg.Topics[0].GetId() != t1.GetId() {
		t.Fatalf("ListTrashedTopics = %v", trashed.Msg.Topics)
	}

	// Restore only touches trashed rows and clears both columns to NULL.
	restored, err := client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{
		Ids: []string{t1.GetId(), t2.GetId()},
	}))
	if err != nil {
		t.Fatalf("RestoreTopics: %v", err)
	}
	if len(restored.Msg.Topics) != 1 || restored.Msg.Topics[0].GetId() != t1.GetId() {
		t.Fatalf("RestoreTopics = %v", restored.Msg.Topics)
	}
	if restored.Msg.Topics[0].IsDeleted != nil || restored.Msg.Topics[0].DeletedAt != nil {
		t.Fatalf("restored row still carries soft-delete columns: %#v", restored.Msg.Topics[0])
	}
	restoredDeletedAt, restoredIsDeleted := queryTopicDeleted(t, t1.GetId())
	if restoredDeletedAt.Valid || restoredIsDeleted.Valid {
		t.Fatalf("restored DB columns = %v / %v, want NULL/NULL", restoredDeletedAt, restoredIsDeleted)
	}
	_, err = client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: t1.GetId()}))
	if err != nil {
		t.Fatalf("GetTopicDetail after restore: %v", err)
	}
	noOpRestore, err := client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{
		Ids: []string{t1.GetId(), t2.GetId()},
	}))
	if err != nil {
		t.Fatalf("RestoreTopics live rows: %v", err)
	}
	if len(noOpRestore.Msg.Topics) != 0 {
		t.Fatalf("restore live rows returned %v", noOpRestore.Msg.Topics)
	}

	// Purge only removes trashed rows and returns removed ids.
	if _, err := client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids: []string{t1.GetId()},
	})); err != nil {
		t.Fatalf("SoftDeleteTopics before purge: %v", err)
	}
	purged, err := client.PurgeTopics(ctx, connect.NewRequest(&conversationv1.PurgeTopicsRequest{
		Ids: []string{t1.GetId(), t2.GetId(), "tpc_missing"},
	}))
	if err != nil {
		t.Fatalf("PurgeTopics: %v", err)
	}
	if len(purged.Msg.RemovedIds) != 1 || purged.Msg.RemovedIds[0] != t1.GetId() {
		t.Fatalf("PurgeTopics removed = %v", purged.Msg.RemovedIds)
	}
	if countTopics(t, "id = $1", t1.GetId()) != 0 {
		t.Fatal("purged topic still exists")
	}
	if countTopics(t, "id = $1", t2.GetId()) != 1 {
		t.Fatal("purge removed a live topic")
	}

	// SoftDeleteAllTopics only sweeps the caller's live rows.
	allSoft, err := client.SoftDeleteAllTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteAllTopicsRequest{}))
	if err != nil {
		t.Fatalf("SoftDeleteAllTopics: %v", err)
	}
	if len(allSoft.Msg.Topics) != 2 {
		t.Fatalf("SoftDeleteAllTopics returned %d rows, want 2", len(allSoft.Msg.Topics))
	}
	listResp, err = client.GetTopics(ctx, connect.NewRequest(&conversationv1.GetTopicsRequest{}))
	if err != nil {
		t.Fatalf("GetTopics after soft delete all: %v", err)
	}
	if listResp.Msg.Total != 0 {
		t.Fatalf("live topics after soft delete all = %d", listResp.Msg.Total)
	}
	restoreIDs := make([]string, 0, len(allSoft.Msg.Topics))
	for _, topic := range allSoft.Msg.Topics {
		restoreIDs = append(restoreIDs, topic.GetId())
	}
	restoredAll, err := client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{Ids: restoreIDs}))
	if err != nil {
		t.Fatalf("RestoreTopics after soft delete all: %v", err)
	}
	if len(restoredAll.Msg.Topics) != 2 {
		t.Fatalf("restore after soft delete all returned %d", len(restoredAll.Msg.Topics))
	}
}

func TestTopicHandlerHardDeleteAndBatchDelete(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := topicTestContext(t)
	server := startTopicServer(t, testDB, testActor(t, "alice", ""))
	client := server.client

	h1 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "h1"})
	h2 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "h2"})
	h3 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "h3"})

	del, err := client.DeleteTopic(ctx, connect.NewRequest(&conversationv1.DeleteTopicRequest{Id: h1.GetId()}))
	if err != nil {
		t.Fatalf("DeleteTopic: %v", err)
	}
	if del.Msg.GetDeleted() != 1 {
		t.Fatalf("DeleteTopic deleted = %d, want 1", del.Msg.GetDeleted())
	}
	_, err = client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: h1.GetId()}))
	requireCode(t, err, connect.CodeNotFound)

	batch, err := client.BatchDeleteTopics(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsRequest{
		Ids: []string{h2.GetId(), h3.GetId(), "tpc_missing"},
	}))
	if err != nil {
		t.Fatalf("BatchDeleteTopics: %v", err)
	}
	if batch.Msg.GetDeleted() != 2 {
		t.Fatalf("BatchDeleteTopics deleted = %d, want 2", batch.Msg.GetDeleted())
	}
	if countTopics(t, "") != 0 {
		t.Fatalf("remaining topics = %d", countTopics(t, ""))
	}

	// Empty batch calls are no-ops.
	emptyBatch, err := client.BatchDeleteTopics(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsRequest{}))
	if err != nil || emptyBatch.Msg.GetDeleted() != 0 {
		t.Fatalf("empty BatchDeleteTopics = %v, err %v", emptyBatch, err)
	}
	emptySoft, err := client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{}))
	if err != nil || len(emptySoft.Msg.Topics) != 0 {
		t.Fatalf("empty SoftDeleteTopics = %v, err %v", emptySoft, err)
	}
	emptyRestore, err := client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{}))
	if err != nil || len(emptyRestore.Msg.Topics) != 0 {
		t.Fatalf("empty RestoreTopics = %v, err %v", emptyRestore, err)
	}
	emptyPurge, err := client.PurgeTopics(ctx, connect.NewRequest(&conversationv1.PurgeTopicsRequest{}))
	if err != nil || len(emptyPurge.Msg.RemovedIds) != 0 {
		t.Fatalf("empty PurgeTopics = %v, err %v", emptyPurge, err)
	}

	// DeleteAllTopics hard-deletes the caller's live rows.
	h4 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "h4"})
	h5 := createTopicForTest(t, client, &conversationv1.TopicCreateInput{Title: "h5"})
	all, err := client.DeleteAllTopics(ctx, connect.NewRequest(&conversationv1.DeleteAllTopicsRequest{}))
	if err != nil {
		t.Fatalf("DeleteAllTopics: %v", err)
	}
	if all.Msg.GetDeleted() != 2 {
		t.Fatalf("DeleteAllTopics deleted = %d, want 2", all.Msg.GetDeleted())
	}
	_, err = client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: h4.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: h5.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	allAgain, err := client.DeleteAllTopics(ctx, connect.NewRequest(&conversationv1.DeleteAllTopicsRequest{}))
	if err != nil || allAgain.Msg.GetDeleted() != 0 {
		t.Fatalf("second DeleteAllTopics = %v, err %v", allAgain, err)
	}
}

func TestTopicHandlerSweepsByParentAndScope(t *testing.T) {
	resetDatabase(t)
	for _, id := range []string{"alice", "bob"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws1", "alice")
	ws1 := strPtr("ws1")
	insertSession(t, "ses_a", "alice", ws1)
	insertChatGroup(t, "grp_a", "alice", ws1, "public")
	insertAgent(t, "agt_a", "alice", ws1, "public")

	ctx := topicTestContext(t)
	alice := startTopicServer(t, testDB, testActor(t, "alice", "ws1"))
	bob := startTopicServer(t, testDB, testActor(t, "bob", "ws1"))
	public := topicVisibilityPtr(conversationv1.TopicVisibility_TOPIC_VISIBILITY_PUBLIC)
	createAlice := func(title string, mutate func(*conversationv1.TopicCreateInput)) *conversationv1.Topic {
		input := &conversationv1.TopicCreateInput{Title: title, Visibility: public}
		mutate(input)
		return createTopicForTest(t, alice.client, input)
	}
	createBob := func(title string, mutate func(*conversationv1.TopicCreateInput)) *conversationv1.Topic {
		input := &conversationv1.TopicCreateInput{Title: title, Visibility: public}
		mutate(input)
		return createTopicForTest(t, bob.client, input)
	}
	idsOf := func(topics []*conversationv1.Topic) map[string]bool {
		out := make(map[string]bool, len(topics))
		for _, topic := range topics {
			out[topic.GetId()] = true
		}
		return out
	}
	requireTopicCount := func(label string, got int, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("%s = %d, want %d", label, got, want)
		}
	}
	requireNotFound := func(t *testing.T, err error) {
		t.Helper()
		requireCode(t, err, connect.CodeNotFound)
	}

	// Both users create topics under the same workspace session/group/agent ids.
	aSes := createAlice("a ses", func(in *conversationv1.TopicCreateInput) { in.SessionId = strPtr("ses_a") })
	bSes := createBob("b ses", func(in *conversationv1.TopicCreateInput) { in.SessionId = strPtr("ses_a") })
	aGrp := createAlice("a grp", func(in *conversationv1.TopicCreateInput) { in.GroupId = strPtr("grp_a") })
	bGrp := createBob("b grp", func(in *conversationv1.TopicCreateInput) { in.GroupId = strPtr("grp_a") })
	aAgt := createAlice("a agt", func(in *conversationv1.TopicCreateInput) { in.AgentId = strPtr("agt_a") })
	bAgt := createBob("b agt", func(in *conversationv1.TopicCreateInput) { in.AgentId = strPtr("agt_a") })

	// SoftDeleteTopicsBySessionId: own scope touches only the caller's row.
	softSes, err := alice.client.SoftDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsBySessionIdRequest{
		SessionId: strPtr("ses_a"),
	}))
	if err != nil {
		t.Fatalf("SoftDeleteTopicsBySessionId own: %v", err)
	}
	if !idsOf(softSes.Msg.Topics)[aSes.GetId()] || idsOf(softSes.Msg.Topics)[bSes.GetId()] {
		t.Fatalf("soft delete own session returned %v", softSes.Msg.Topics)
	}
	requireTopicCount("soft delete own session count", len(softSes.Msg.Topics), 1)
	if _, err := bob.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: bSes.GetId()})); err != nil {
		t.Fatalf("bob topic should stay live: %v", err)
	}
	if _, err := alice.client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{Ids: []string{aSes.GetId()}})); err != nil {
		t.Fatalf("restore aSes: %v", err)
	}
	// Workspace scope is the explicit widening (owner-role check is an API gap).
	softSes, err = alice.client.SoftDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsBySessionIdRequest{
		SessionId: strPtr("ses_a"),
		Scope:     conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_WORKSPACE,
	}))
	if err != nil {
		t.Fatalf("SoftDeleteTopicsBySessionId workspace: %v", err)
	}
	requireTopicCount("soft delete workspace session count", len(softSes.Msg.Topics), 2)
	if !idsOf(softSes.Msg.Topics)[aSes.GetId()] || !idsOf(softSes.Msg.Topics)[bSes.GetId()] {
		t.Fatalf("soft delete workspace session returned %v", softSes.Msg.Topics)
	}
	if _, err := bob.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: bSes.GetId()})); err == nil {
		t.Fatal("bob topic should be trashed after workspace sweep")
	} else {
		requireNotFound(t, err)
	}
	if _, err := alice.client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{
		Ids: []string{aSes.GetId(), bSes.GetId()},
	})); err != nil {
		t.Fatalf("restore session topics: %v", err)
	}

	// SoftDeleteTopicsByGroupId: own vs workspace scope.
	softGrp, err := alice.client.SoftDeleteTopicsByGroupId(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsByGroupIdRequest{
		GroupId: strPtr("grp_a"),
	}))
	if err != nil {
		t.Fatalf("SoftDeleteTopicsByGroupId own: %v", err)
	}
	requireTopicCount("soft delete own group count", len(softGrp.Msg.Topics), 1)
	if !idsOf(softGrp.Msg.Topics)[aGrp.GetId()] {
		t.Fatalf("soft delete own group returned %v", softGrp.Msg.Topics)
	}
	if _, err := alice.client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{Ids: []string{aGrp.GetId()}})); err != nil {
		t.Fatalf("restore aGrp: %v", err)
	}
	softGrp, err = alice.client.SoftDeleteTopicsByGroupId(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsByGroupIdRequest{
		GroupId: strPtr("grp_a"),
		Scope:   conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_WORKSPACE,
	}))
	if err != nil {
		t.Fatalf("SoftDeleteTopicsByGroupId workspace: %v", err)
	}
	requireTopicCount("soft delete workspace group count", len(softGrp.Msg.Topics), 2)
	if _, err := alice.client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{
		Ids: []string{aGrp.GetId(), bGrp.GetId()},
	})); err != nil {
		t.Fatalf("restore group topics: %v", err)
	}

	// BatchDeleteTopicsByAgentId hard deletes with own vs workspace scope.
	delAgt, err := alice.client.BatchDeleteTopicsByAgentId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsByAgentIdRequest{
		AgentId: "agt_a",
	}))
	if err != nil {
		t.Fatalf("BatchDeleteTopicsByAgentId own: %v", err)
	}
	requireTopicCount("hard delete own agent count", int(delAgt.Msg.GetDeleted()), 1)
	if _, err := bob.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: bAgt.GetId()})); err != nil {
		t.Fatalf("bob agent topic should stay live: %v", err)
	}
	delAgt, err = alice.client.BatchDeleteTopicsByAgentId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsByAgentIdRequest{
		AgentId: "agt_a",
		Scope:   conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_WORKSPACE,
	}))
	if err != nil {
		t.Fatalf("BatchDeleteTopicsByAgentId workspace: %v", err)
	}
	requireTopicCount("hard delete workspace agent count", int(delAgt.Msg.GetDeleted()), 1)
	if _, err := bob.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: bAgt.GetId()})); err == nil {
		t.Fatal("bob agent topic should be deleted after workspace sweep")
	} else {
		requireNotFound(t, err)
	}
	_ = aAgt

	// BatchDeleteTopicsBySessionId and ByGroupId hard delete with scopes.
	delSes, err := alice.client.BatchDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsBySessionIdRequest{
		SessionId: strPtr("ses_a"),
	}))
	if err != nil {
		t.Fatalf("BatchDeleteTopicsBySessionId own: %v", err)
	}
	requireTopicCount("hard delete own session count", int(delSes.Msg.GetDeleted()), 1)
	delSes, err = alice.client.BatchDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsBySessionIdRequest{
		SessionId: strPtr("ses_a"),
		Scope:     conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_WORKSPACE,
	}))
	if err != nil {
		t.Fatalf("BatchDeleteTopicsBySessionId workspace: %v", err)
	}
	requireTopicCount("hard delete workspace session count", int(delSes.Msg.GetDeleted()), 1)

	delGrp, err := alice.client.BatchDeleteTopicsByGroupId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsByGroupIdRequest{
		GroupId: strPtr("grp_a"),
	}))
	if err != nil {
		t.Fatalf("BatchDeleteTopicsByGroupId own: %v", err)
	}
	requireTopicCount("hard delete own group count", int(delGrp.Msg.GetDeleted()), 1)
	delGrp, err = alice.client.BatchDeleteTopicsByGroupId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsByGroupIdRequest{
		GroupId: strPtr("grp_a"),
		Scope:   conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_WORKSPACE,
	}))
	if err != nil {
		t.Fatalf("BatchDeleteTopicsByGroupId workspace: %v", err)
	}
	requireTopicCount("hard delete workspace group count", int(delGrp.Msg.GetDeleted()), 1)

	// Bulk by ids and all-rows sweeps stay caller-scoped by default.
	pA := createAlice("pA", func(*conversationv1.TopicCreateInput) {})
	pB := createBob("pB", func(*conversationv1.TopicCreateInput) {})
	softIDs, err := alice.client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids: []string{pA.GetId(), pB.GetId()},
	}))
	if err != nil {
		t.Fatalf("SoftDeleteTopics own ids: %v", err)
	}
	requireTopicCount("soft delete own ids count", len(softIDs.Msg.Topics), 1)
	if !idsOf(softIDs.Msg.Topics)[pA.GetId()] {
		t.Fatalf("soft delete own ids returned %v", softIDs.Msg.Topics)
	}
	if _, err := alice.client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{Ids: []string{pA.GetId()}})); err != nil {
		t.Fatalf("restore pA: %v", err)
	}
	softIDs, err = alice.client.SoftDeleteTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteTopicsRequest{
		Ids:   []string{pA.GetId(), pB.GetId()},
		Scope: conversationv1.TopicBulkScope_TOPIC_BULK_SCOPE_WORKSPACE,
	}))
	if err != nil {
		t.Fatalf("SoftDeleteTopics workspace ids: %v", err)
	}
	requireTopicCount("soft delete workspace ids count", len(softIDs.Msg.Topics), 2)
	if _, err := alice.client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{
		Ids: []string{pA.GetId(), pB.GetId()},
	})); err != nil {
		t.Fatalf("restore pA/pB: %v", err)
	}

	softAll, err := alice.client.SoftDeleteAllTopics(ctx, connect.NewRequest(&conversationv1.SoftDeleteAllTopicsRequest{}))
	if err != nil {
		t.Fatalf("SoftDeleteAllTopics: %v", err)
	}
	requireTopicCount("soft delete all count", len(softAll.Msg.Topics), 1)
	if !idsOf(softAll.Msg.Topics)[pA.GetId()] {
		t.Fatalf("SoftDeleteAllTopics returned %v", softAll.Msg.Topics)
	}
	if _, err := bob.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: pB.GetId()})); err != nil {
		t.Fatalf("bob pB should stay live after alice soft delete all: %v", err)
	}
	if _, err := alice.client.RestoreTopics(ctx, connect.NewRequest(&conversationv1.RestoreTopicsRequest{Ids: []string{pA.GetId()}})); err != nil {
		t.Fatalf("restore pA after soft all: %v", err)
	}

	delAll, err := alice.client.DeleteAllTopics(ctx, connect.NewRequest(&conversationv1.DeleteAllTopicsRequest{}))
	if err != nil {
		t.Fatalf("DeleteAllTopics: %v", err)
	}
	requireTopicCount("delete all count", int(delAll.Msg.GetDeleted()), 1)
	if _, err := bob.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: pB.GetId()})); err != nil {
		t.Fatalf("bob pB should stay live after alice delete all: %v", err)
	}

	// Nil session_id matches NULL-session rows.
	nA := createAlice("nA", func(*conversationv1.TopicCreateInput) {})
	delNil, err := alice.client.BatchDeleteTopicsBySessionId(ctx, connect.NewRequest(&conversationv1.BatchDeleteTopicsBySessionIdRequest{}))
	if err != nil {
		t.Fatalf("BatchDeleteTopicsBySessionId nil: %v", err)
	}
	if delNil.Msg.GetDeleted() != 1 {
		t.Fatalf("nil session sweep deleted = %d, want 1", delNil.Msg.GetDeleted())
	}
	if _, err := alice.client.GetTopicDetail(ctx, connect.NewRequest(&conversationv1.GetTopicDetailRequest{Id: nA.GetId()})); err == nil {
		t.Fatal("nA should be deleted by nil session sweep")
	} else {
		requireNotFound(t, err)
	}
}
