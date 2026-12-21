package api_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func TestAgentCronJobHandlerPersonalLifecycle(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertRawAgent(t, "agt_api_cron_alice", "alice", nil, "public", "api-cron-alice", false)
	insertRawAgent(t, "agt_api_cron_bob", "bob", nil, "public", "api-cron-bob", false)
	insertGroup(t, "grp_api_cron_alice", "alice", nil, "public")
	insertGroup(t, "grp_api_cron_bob", "bob", nil, "public")

	clock := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startQuotaAPIServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	createdResp, err := alice.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_alice", GroupId: strPtr("grp_api_cron_alice"),
		Name: strPtr("Daily Report"), Description: strPtr("Generate report"),
		CronPattern: "0 * * * *", Timezone: strPtr("Asia/Tokyo"),
		Content: "Summarize", EditData: mustValue(t, map[string]any{"format": "markdown"}),
		MaxExecutions: apiInt32Ptr(5),
		ExecutionConditions: mustStruct(t, map[string]any{
			"activeDays":          []any{1, 2},
			"activeHours":         map[string]any{"start": 9, "end": 17},
			"maxExecutionsPerDay": 2,
		}),
	}))
	if err != nil {
		t.Fatalf("CreateAgentCronJob: %v", err)
	}
	job := createdResp.Msg.GetJob()
	if job.GetId() == "" || job.GetAgentId() != "agt_api_cron_alice" ||
		job.GetGroupId() != "grp_api_cron_alice" || job.GetUserId() != "alice" ||
		job.GetWorkspaceId() != "" || job.GetName() != "Daily Report" ||
		job.GetDescription() != "Generate report" || !job.GetEnabled() ||
		job.GetCronPattern() != "0 * * * *" || job.GetTimezone() != "Asia/Tokyo" ||
		job.GetContent() != "Summarize" || job.GetMaxExecutions() != 5 ||
		job.GetRemainingExecutions() != 5 || job.GetTotalExecutions() != 0 ||
		job.GetEditData().GetStructValue().AsMap()["format"] != "markdown" ||
		job.GetExecutionConditions().AsMap()["maxExecutionsPerDay"] != float64(2) ||
		job.GetCreatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("created cron job = %#v", job)
	}
	clock = clock.Add(time.Minute)
	defaultsResp, err := alice.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_alice", CronPattern: "*/30 * * * *", Content: "Default",
	}))
	if err != nil {
		t.Fatalf("CreateAgentCronJob defaults: %v", err)
	}
	defaults := defaultsResp.Msg.GetJob()
	if !defaults.GetEnabled() || defaults.GetTimezone() != "UTC" ||
		defaults.GetMaxExecutions() != 0 || defaults.GetRemainingExecutions() != 0 {
		// Proto3 optional int32 presence: nil reads as 0. Check response JSON presence below.
		if defaults.GetEnabled() != true || defaults.GetTimezone() != "UTC" {
			t.Fatalf("default cron job = %#v", defaults)
		}
	}
	if defaults.MaxExecutions != nil || defaults.RemainingExecutions != nil {
		t.Fatalf("default executions should be unset: %#v", defaults)
	}
	defaultsID := defaults.GetId()

	clock = clock.Add(time.Minute)
	keywordResp, err := alice.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_alice", CronPattern: "15 * * * *",
		Name: strPtr("Unique Keyword"), Content: "search",
	}))
	if err != nil {
		t.Fatalf("CreateAgentCronJob keyword: %v", err)
	}
	keywordID := keywordResp.Msg.GetJob().GetId()

	list, err := alice.cron.ListAgentCronJobs(ctx, connect.NewRequest(&agentv1.ListAgentCronJobsRequest{}))
	if err != nil || list.Msg.GetTotal() != 3 || len(list.Msg.GetItems()) != 3 ||
		list.Msg.GetItems()[0].GetId() != keywordID {
		t.Fatalf("ListAgentCronJobs = %#v err=%v", list, err)
	}
	filtered, err := alice.cron.ListAgentCronJobs(ctx, connect.NewRequest(&agentv1.ListAgentCronJobsRequest{
		AgentId: strPtr("agt_api_cron_alice"), Keyword: strPtr("keyword"),
	}))
	if err != nil || filtered.Msg.GetTotal() != 1 || filtered.Msg.GetItems()[0].GetId() != keywordID {
		t.Fatalf("ListAgentCronJobs filtered = %#v err=%v", filtered, err)
	}
	page, err := alice.cron.ListAgentCronJobs(ctx, connect.NewRequest(&agentv1.ListAgentCronJobsRequest{
		Limit: 1, Offset: 1,
	}))
	if err != nil || page.Msg.GetTotal() != 3 || len(page.Msg.GetItems()) != 1 ||
		page.Msg.GetItems()[0].GetId() != defaultsID {
		t.Fatalf("ListAgentCronJobs page = %#v err=%v", page, err)
	}

	// Update semantics.
	executedAt := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	execSQL(t, `UPDATE agent_cron_jobs SET last_executed_at = $1 WHERE id = $2`, executedAt, job.GetId())
	clock = clock.Add(time.Minute)
	updatedResp, err := alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id:          job.GetId(),
		Name:        &agentv1.QuotaNullableString{Value: strPtr("Renamed")},
		Description: &agentv1.QuotaNullableString{},
		Content:     strPtr("Updated content"),
		EditData:    &agentv1.QuotaNullableValue{Value: mustValue(t, map[string]any{"version": 2})},
	}))
	if err != nil {
		t.Fatalf("UpdateAgentCronJob: %v", err)
	}
	updated := updatedResp.Msg.GetJob()
	if updated.GetName() != "Renamed" || updated.GetDescription() != "" ||
		updated.GetContent() != "Updated content" ||
		updated.GetLastExecutedAt().AsTime().Unix() != executedAt.Unix() ||
		updated.GetUpdatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("updated cron job = %#v", updated)
	}
	samePattern, err := alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: job.GetId(), CronPattern: strPtr("0 * * * *"),
	}))
	if err != nil || samePattern.Msg.GetJob().GetLastExecutedAt() == nil {
		t.Fatalf("same pattern update = %#v err=%v", samePattern, err)
	}
	changedPattern, err := alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: job.GetId(), CronPattern: strPtr("* * * * *"),
	}))
	if err != nil || changedPattern.Msg.GetJob().GetCronPattern() != "* * * * *" ||
		changedPattern.Msg.GetJob().GetLastExecutedAt() != nil {
		t.Fatalf("pattern change = %#v err=%v", changedPattern, err)
	}
	maxUpdated, err := alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: job.GetId(), MaxExecutions: &agentv1.QuotaNullableInt32{Value: apiInt32Ptr(10)},
	}))
	if err != nil || maxUpdated.Msg.GetJob().GetMaxExecutions() != 10 ||
		maxUpdated.Msg.GetJob().GetRemainingExecutions() != 10 {
		t.Fatalf("max update = %#v err=%v", maxUpdated, err)
	}
	cleared, err := alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id:                  job.GetId(),
		MaxExecutions:       &agentv1.QuotaNullableInt32{},
		Timezone:            &agentv1.QuotaNullableString{},
		EditData:            &agentv1.QuotaNullableValue{},
		ExecutionConditions: &agentv1.QuotaNullableValue{},
	}))
	if err != nil || cleared.Msg.GetJob().Timezone != nil ||
		cleared.Msg.GetJob().MaxExecutions != nil ||
		cleared.Msg.GetJob().RemainingExecutions != nil ||
		cleared.Msg.GetJob().EditData != nil ||
		cleared.Msg.GetJob().ExecutionConditions != nil {
		t.Fatalf("cleared job = %#v err=%v", cleared, err)
	}
	_, err = alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: job.GetId(),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: job.GetId(), CronPattern: strPtr("bad"),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: job.GetId(), Timezone: &agentv1.QuotaNullableString{Value: strPtr("Mars/Olympus")},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: job.GetId(), ExecutionConditions: &agentv1.QuotaNullableValue{Value: mustValue(t, "not-object")},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Pause/resume and exhausted reset.
	paused, err := alice.cron.PauseAgentCronJob(ctx, connect.NewRequest(&agentv1.PauseAgentCronJobRequest{
		Id: job.GetId(),
	}))
	if err != nil || paused.Msg.GetJob().GetEnabled() {
		t.Fatalf("PauseAgentCronJob = %#v err=%v", paused, err)
	}
	resumed, err := alice.cron.ResumeAgentCronJob(ctx, connect.NewRequest(&agentv1.ResumeAgentCronJobRequest{
		Id: job.GetId(),
	}))
	if err != nil || !resumed.Msg.GetJob().GetEnabled() {
		t.Fatalf("ResumeAgentCronJob = %#v err=%v", resumed, err)
	}
	execSQL(t, `UPDATE agent_cron_jobs SET enabled = false, max_executions = 3, remaining_executions = 0,
		total_executions = 3, last_executed_at = $1 WHERE id = $2`, executedAt, job.GetId())
	_, err = alice.cron.ResumeAgentCronJob(ctx, connect.NewRequest(&agentv1.ResumeAgentCronJobRequest{
		Id: job.GetId(),
	}))
	requireCode(t, err, connect.CodeFailedPrecondition)
	reset, err := alice.cron.ResumeAgentCronJob(ctx, connect.NewRequest(&agentv1.ResumeAgentCronJobRequest{
		Id: job.GetId(), ResetExecutions: true, MaxExecutions: apiInt32Ptr(6),
	}))
	if err != nil || !reset.Msg.GetJob().GetEnabled() ||
		reset.Msg.GetJob().GetMaxExecutions() != 6 ||
		reset.Msg.GetJob().GetRemainingExecutions() != 6 ||
		reset.Msg.GetJob().GetTotalExecutions() != 0 ||
		reset.Msg.GetJob().GetLastExecutedAt() != nil {
		t.Fatalf("reset resume = %#v err=%v", reset, err)
	}

	// Cross-user isolation and validation on create.
	_, err = bob.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_alice", CronPattern: "0 * * * *", Content: "x",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.cron.GetAgentCronJob(ctx, connect.NewRequest(&agentv1.GetAgentCronJobRequest{Id: job.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: job.GetId(), Name: &agentv1.QuotaNullableString{Value: strPtr("Hacked")},
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.cron.PauseAgentCronJob(ctx, connect.NewRequest(&agentv1.PauseAgentCronJobRequest{Id: job.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bob.cron.ResumeAgentCronJob(ctx, connect.NewRequest(&agentv1.ResumeAgentCronJobRequest{Id: job.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	bobDelete, err := bob.cron.DeleteAgentCronJob(ctx, connect.NewRequest(&agentv1.DeleteAgentCronJobRequest{Id: job.GetId()}))
	if err != nil || bobDelete.Msg.GetDeleted() {
		t.Fatalf("cross-user delete = %#v err=%v", bobDelete, err)
	}
	for _, bad := range []*agentv1.CreateAgentCronJobRequest{
		{AgentId: "agt_api_cron_alice", CronPattern: "bad", Content: "x"},
		{AgentId: "agt_api_cron_alice", CronPattern: "0 * * * *", Content: " "},
		{AgentId: "agt_api_cron_alice", CronPattern: "0 * * * *", Content: "x", Timezone: strPtr("Mars/Olympus")},
		{AgentId: "agt_api_cron_alice", CronPattern: "0 * * * *", Content: "x", MaxExecutions: apiInt32Ptr(-1)},
		{AgentId: "agt_api_cron_alice", CronPattern: "0 * * * *", Content: "x",
			ExecutionConditions: mustStruct(t, map[string]any{"activeDays": []any{9}})},
	} {
		_, err := alice.cron.CreateAgentCronJob(ctx, connect.NewRequest(bad))
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// Soft delete.
	clock = clock.Add(time.Minute)
	deleted, err := alice.cron.DeleteAgentCronJob(ctx, connect.NewRequest(&agentv1.DeleteAgentCronJobRequest{
		Id: job.GetId(),
	}))
	if err != nil || !deleted.Msg.GetDeleted() || deleted.Msg.GetId() != job.GetId() ||
		deleted.Msg.GetDeletedAt() == nil ||
		deleted.Msg.GetDeletedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("DeleteAgentCronJob = %#v err=%v", deleted, err)
	}
	_, err = alice.cron.GetAgentCronJob(ctx, connect.NewRequest(&agentv1.GetAgentCronJobRequest{Id: job.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	again, err := alice.cron.DeleteAgentCronJob(ctx, connect.NewRequest(&agentv1.DeleteAgentCronJobRequest{
		Id: job.GetId(),
	}))
	if err != nil || again.Msg.GetDeleted() {
		t.Fatalf("second DeleteAgentCronJob = %#v err=%v", again, err)
	}

	// Auth and nil DB.
	missingActor := startQuotaAPIServer(t, pgtest.DB, nil, opts...)
	_, err = missingActor.cron.ListAgentCronJobs(ctx, connect.NewRequest(&agentv1.ListAgentCronJobsRequest{}))
	requireCode(t, err, connect.CodeUnauthenticated)
	anonymous := startQuotaAPIServer(t, pgtest.DB, testAnonymousActor(t), opts...)
	_, err = anonymous.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_alice", CronPattern: "0 * * * *", Content: "x",
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	nilDB := startQuotaAPIServer(t, nil, testActor(t, "alice", ""), opts...)
	_, err = nilDB.cron.ListAgentCronJobs(ctx, connect.NewRequest(&agentv1.ListAgentCronJobsRequest{}))
	requireGenericInternal(t, err)
}

func TestAgentCronJobHandlerWorkspacePermissions(t *testing.T) {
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
	insertRawAgent(t, "agt_api_cron_ws_pub", "alice", strPtr(wsOne), "public", "api-cron-ws-pub", false)
	insertRawAgent(t, "agt_api_cron_ws_priv", "bob", strPtr(wsOne), "private", "api-cron-ws-priv", false)
	insertRawAgent(t, "agt_api_cron_ws_two", "alice", strPtr(wsTwo), "public", "api-cron-ws-two", false)
	insertGroup(t, "grp_api_cron_ws", "alice", strPtr(wsOne), "public")
	insertGroup(t, "grp_api_cron_ws_two", "alice", strPtr(wsTwo), "public")

	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	aliceWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carolWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	eveWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "eve", wsOne), opts...)
	aliceWS2 := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	publicResp, err := bobWS.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_ws_pub", GroupId: strPtr("grp_api_cron_ws"),
		CronPattern: "0 * * * *", Content: "Team job",
	}))
	if err != nil {
		t.Fatalf("bobWS CreateAgentCronJob public: %v", err)
	}
	publicJob := publicResp.Msg.GetJob()
	if publicJob.GetWorkspaceId() != wsOne || publicJob.GetUserId() != "bob" {
		t.Fatalf("workspace cron = %#v", publicJob)
	}
	if got, err := aliceWS.cron.GetAgentCronJob(ctx, connect.NewRequest(&agentv1.GetAgentCronJobRequest{
		Id: publicJob.GetId(),
	})); err != nil || got.Msg.GetJob().GetId() != publicJob.GetId() {
		t.Fatalf("aliceWS GetAgentCronJob = %#v err=%v", got, err)
	}
	_, err = aliceWS2.cron.GetAgentCronJob(ctx, connect.NewRequest(&agentv1.GetAgentCronJobRequest{
		Id: publicJob.GetId(),
	}))
	requireCode(t, err, connect.CodeNotFound)
	privateResp, err := bobWS.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_ws_priv", CronPattern: "0 * * * *", Content: "Private job",
	}))
	if err != nil {
		t.Fatalf("bobWS private cron: %v", err)
	}
	privateJob := privateResp.Msg.GetJob()
	list, err := aliceWS.cron.ListAgentCronJobs(ctx, connect.NewRequest(&agentv1.ListAgentCronJobsRequest{}))
	if err != nil || list.Msg.GetTotal() != 1 || len(list.Msg.GetItems()) != 1 ||
		list.Msg.GetItems()[0].GetId() != publicJob.GetId() {
		t.Fatalf("aliceWS ListAgentCronJobs = %#v err=%v", list, err)
	}
	_, err = aliceWS.cron.GetAgentCronJob(ctx, connect.NewRequest(&agentv1.GetAgentCronJobRequest{Id: privateJob.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_ws_priv", CronPattern: "0 * * * *", Content: "x",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = aliceWS2.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_ws_pub", CronPattern: "0 * * * *", Content: "x",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_ws_pub", CronPattern: "0 * * * *", Content: "x",
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = bobWS.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_ws_pub", GroupId: strPtr("grp_api_cron_ws_two"),
		CronPattern: "0 * * * *", Content: "x",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Viewer reads allowed; writes denied; non-member denied.
	if viewerList, err := carolWS.cron.ListAgentCronJobs(ctx, connect.NewRequest(&agentv1.ListAgentCronJobsRequest{})); err != nil ||
		viewerList.Msg.GetTotal() != 1 {
		t.Fatalf("viewer list = %#v err=%v", viewerList, err)
	}
	_, err = eveWS.cron.ListAgentCronJobs(ctx, connect.NewRequest(&agentv1.ListAgentCronJobsRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.cron.CreateAgentCronJob(ctx, connect.NewRequest(&agentv1.CreateAgentCronJobRequest{
		AgentId: "agt_api_cron_ws_pub", CronPattern: "0 * * * *", Content: "x",
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.cron.UpdateAgentCronJob(ctx, connect.NewRequest(&agentv1.UpdateAgentCronJobRequest{
		Id: publicJob.GetId(), Name: &agentv1.QuotaNullableString{Value: strPtr("Viewer")},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.cron.PauseAgentCronJob(ctx, connect.NewRequest(&agentv1.PauseAgentCronJobRequest{
		Id: publicJob.GetId(),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = carolWS.cron.DeleteAgentCronJob(ctx, connect.NewRequest(&agentv1.DeleteAgentCronJobRequest{
		Id: publicJob.GetId(),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
}
