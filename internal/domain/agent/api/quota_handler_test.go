package api_test

import (
	"math"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
)

func apiInt32Ptr(value int32) *int32       { return &value }
func apiInt64Ptr(value int64) *int64       { return &value }
func apiFloat64Ptr(value float64) *float64 { return &value }
func apiTS(value time.Time) *timestamppb.Timestamp {
	return timestamppb.New(value)
}

func TestAgentQuotaHandlerPersonalFlowAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertProviderAccount(t, apiQuotaAcctAlice, "alice", nil, "claude-code", "public")
	insertProviderAccount(t, apiQuotaAcctBob, "bob", nil, "codex", "public")
	insertDevice(t, apiQuotaDevAlice, "alice", nil, "private")
	insertDevice(t, apiQuotaDevBob, "bob", nil, "private")
	insertRawAgent(t, "agt_api_quota_alice", "alice", nil, "public", "api-quota-alice", false)
	insertRawAgent(t, "agt_api_quota_bob", "bob", nil, "public", "api-quota-bob", false)
	insertTopic(t, "tpc_api_quota_alice", "alice", nil, strPtr("agt_api_quota_alice"), strPtr("public"))
	insertTopic(t, "tpc_api_quota_bob", "bob", nil, strPtr("agt_api_quota_bob"), strPtr("public"))
	insertMessage(t, "msg_api_quota_alice", "alice", nil, strPtr("tpc_api_quota_alice"), strPtr("agt_api_quota_alice"))
	insertMessage(t, "msg_api_quota_bob", "bob", nil, strPtr("tpc_api_quota_bob"), strPtr("agt_api_quota_bob"))
	insertOperation(t, "op_api_quota_alice", "alice", nil)
	insertOperation(t, "op_api_quota_bob", "bob", nil)

	clock := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	alice := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", ""), opts...)
	bob := startQuotaAPIServer(t, pgtest.DB, testActor(t, "bob", ""), opts...)

	resetsAt := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	windowStart := resetsAt.Add(-5 * time.Hour)
	firstSeen := clock
	lastSeen := clock.Add(5 * time.Minute)
	windowResp, err := alice.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId:            apiQuotaAcctAlice,
		LimitType:            "session",
		ResetsAt:             apiTS(resetsAt),
		WindowStartAt:        apiTS(windowStart),
		WindowSeconds:        5 * 60 * 60,
		PeakUtilization:      apiInt32Ptr(40),
		LastUtilization:      apiInt32Ptr(30),
		ObservedCostUsd:      apiFloat64Ptr(1.25),
		ObservedTokens:       apiInt64Ptr(500),
		EstimatedCapacityUsd: apiFloat64Ptr(100),
		FirstSeenAt:          apiTS(firstSeen),
		LastSeenAt:           apiTS(lastSeen),
	}))
	if err != nil {
		t.Fatalf("UpsertQuotaWindow: %v", err)
	}
	window := windowResp.Msg.GetWindow()
	if window.GetId() == "" || window.GetAccountId() != apiQuotaAcctAlice ||
		window.GetUserId() != "alice" || window.GetWorkspaceId() != "" ||
		window.GetLimitType() != "session" || window.GetScopeKey() != "" ||
		window.GetWindowSeconds() != 5*60*60 || window.GetPeakUtilization() != 40 ||
		window.GetLastUtilization() != 30 || window.GetObservedCostUsd() != 1.25 ||
		window.GetObservedTokens() != 500 || window.GetEstimatedCapacityUsd() != 100 ||
		window.GetContaminated() || window.GetRateLimitedAt() != nil ||
		window.GetCreatedAt().AsTime().Unix() != clock.Unix() ||
		window.GetUpdatedAt().AsTime().Unix() != clock.Unix() {
		t.Fatalf("created window = %#v", window)
	}
	clock = clock.Add(time.Minute)
	rateLimited := clock
	updatedResp, err := alice.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId:       apiQuotaAcctAlice,
		LimitType:       "session",
		ResetsAt:        apiTS(resetsAt),
		WindowStartAt:   apiTS(windowStart),
		WindowSeconds:   5 * 60 * 60,
		PeakUtilization: apiInt32Ptr(20),
		LastUtilization: apiInt32Ptr(65),
		RateLimitedAt:   apiTS(rateLimited),
		ObservedCostUsd: apiFloat64Ptr(2.5),
		ObservedTokens:  apiInt64Ptr(1200),
		Contaminated:    boolPtr(true),
	}))
	if err != nil {
		t.Fatalf("second UpsertQuotaWindow: %v", err)
	}
	updated := updatedResp.Msg.GetWindow()
	if updated.GetPeakUtilization() != 40 || updated.GetLastUtilization() != 65 ||
		updated.GetRateLimitedAt().AsTime().Unix() != rateLimited.Unix() ||
		updated.GetObservedCostUsd() != 2.5 || updated.GetObservedTokens() != 1200 ||
		!updated.GetContaminated() {
		t.Fatalf("updated window = %#v", updated)
	}
	resetsLater := resetsAt.Add(5 * time.Hour)
	if _, err := alice.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "weekly_all", ScopeKey: strPtr("Fable"),
		ResetsAt: apiTS(resetsLater), WindowStartAt: apiTS(resetsLater.Add(-7 * 24 * time.Hour)),
		WindowSeconds: 7 * 24 * 60 * 60, PeakUtilization: apiInt32Ptr(15),
	})); err != nil {
		t.Fatalf("weekly UpsertQuotaWindow: %v", err)
	}
	allWindows, err := alice.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctAlice,
	}))
	if err != nil || allWindows.Msg.GetTotal() != 2 || len(allWindows.Msg.GetItems()) != 2 ||
		allWindows.Msg.GetItems()[0].GetLimitType() != "weekly_all" {
		t.Fatalf("ListQuotaWindows = %#v err=%v", allWindows, err)
	}
	sessionWindows, err := alice.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctAlice, LimitType: strPtr("session"), ScopeKey: strPtr(""),
		ResetsFrom: apiTS(resetsAt), ResetsTo: apiTS(resetsAt), Limit: 1,
	}))
	if err != nil || sessionWindows.Msg.GetTotal() != 1 || len(sessionWindows.Msg.GetItems()) != 1 ||
		sessionWindows.Msg.GetItems()[0].GetId() != window.GetId() {
		t.Fatalf("ListQuotaWindows filtered = %#v err=%v", sessionWindows, err)
	}
	_, err = bob.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctAlice,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Snapshots.
	captured1 := clock.Add(-10 * time.Minute)
	captured2 := clock.Add(-5 * time.Minute)
	snapshotResp, err := alice.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctAlice, DeviceId: strPtr(apiQuotaDevAlice),
		LimitType: "session", ResetsAt: apiTS(resetsAt), Utilization: 30,
		Severity: strPtr("normal"), IsActive: boolPtr(true), CapturedAt: apiTS(captured1),
		Raw: mustStruct(t, map[string]any{"kind": "session"}),
	}))
	if err != nil {
		t.Fatalf("CreateQuotaSnapshot: %v", err)
	}
	snapshot := snapshotResp.Msg.GetSnapshot()
	if snapshot.GetId() == "" || snapshot.GetAccountId() != apiQuotaAcctAlice ||
		snapshot.GetDeviceId() != apiQuotaDevAlice || snapshot.GetUtilization() != 30 ||
		snapshot.GetSeverity() != "normal" || !snapshot.GetIsActive() ||
		snapshot.GetRaw().AsMap()["kind"] != "session" ||
		snapshot.GetCapturedAt().AsTime().Unix() != captured1.Unix() {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	if _, err := alice.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session", Utilization: 50,
		CapturedAt: apiTS(captured1.Add(-time.Minute)),
	})); err != nil {
		t.Fatalf("CreateQuotaSnapshot earliest: %v", err)
	}
	if _, err := alice.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session", Utilization: 70, CapturedAt: apiTS(captured2),
	})); err != nil {
		t.Fatalf("CreateQuotaSnapshot second: %v", err)
	}
	if _, err := alice.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "weekly_all", ScopeKey: strPtr("Fable"),
		Utilization: 10, CapturedAt: apiTS(captured2),
	})); err != nil {
		t.Fatalf("CreateQuotaSnapshot weekly: %v", err)
	}
	snapshotList, err := alice.quota.ListQuotaSnapshots(ctx, connect.NewRequest(&agentv1.ListQuotaSnapshotsRequest{
		AccountId: apiQuotaAcctAlice, Limit: 1, Offset: 1,
	}))
	if err != nil || snapshotList.Msg.GetTotal() != 4 || len(snapshotList.Msg.GetItems()) != 1 ||
		snapshotList.Msg.GetItems()[0].GetId() != snapshot.GetId() {
		t.Fatalf("ListQuotaSnapshots page = %#v err=%v", snapshotList, err)
	}
	latestSnapshots, err := alice.quota.GetLatestQuotaSnapshots(ctx, connect.NewRequest(&agentv1.GetLatestQuotaSnapshotsRequest{
		AccountId: apiQuotaAcctAlice,
	}))
	if err != nil || len(latestSnapshots.Msg.GetItems()) != 2 {
		t.Fatalf("GetLatestQuotaSnapshots = %#v err=%v", latestSnapshots, err)
	}
	_, err = bob.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session", Utilization: 1,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctAlice, DeviceId: strPtr(apiQuotaDevBob),
		LimitType: "session", Utilization: 1,
	}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = alice.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session", Utilization: 101,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Calibrations.
	calResp, err := alice.quota.CreateQuotaCalibration(ctx, connect.NewRequest(&agentv1.CreateQuotaCalibrationRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session",
		CapacityUsd: 500, CapacityTokensEquivalent: apiInt64Ptr(10_000_000),
		ModelMix:    mustStruct(t, map[string]any{"claude-sonnet": 0.8, "claude-opus": 0.2}),
		SampleCount: 4, Confidence: apiFloat64Ptr(0.75), Method: strPtr("theil_sen"),
		WindowSeconds: apiInt32Ptr(5 * 60 * 60),
		CalibratedAt:  apiTS(clock.Add(-time.Hour)),
		Metadata:      mustStruct(t, map[string]any{"note": "first"}),
	}))
	if err != nil {
		t.Fatalf("CreateQuotaCalibration: %v", err)
	}
	calibration := calResp.Msg.GetCalibration()
	if calibration.GetId() == "" || calibration.GetCapacityUsd() != 500 ||
		calibration.GetCapacityTokensEquivalent() != 10_000_000 ||
		calibration.GetModelMix().AsMap()["claude-sonnet"] != 0.8 ||
		calibration.GetSampleCount() != 4 || calibration.GetConfidence() != 0.75 ||
		calibration.GetMethod() != "theil_sen" || calibration.GetWindowSeconds() != 5*60*60 ||
		calibration.GetMetadata().AsMap()["note"] != "first" {
		t.Fatalf("calibration = %#v", calibration)
	}
	if _, err := alice.quota.CreateQuotaCalibration(ctx, connect.NewRequest(&agentv1.CreateQuotaCalibrationRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session", CapacityUsd: 520, SampleCount: 6,
	})); err != nil {
		t.Fatalf("CreateQuotaCalibration second: %v", err)
	}
	latestCal, err := alice.quota.GetLatestQuotaCalibration(ctx, connect.NewRequest(&agentv1.GetLatestQuotaCalibrationRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session",
	}))
	if err != nil || !latestCal.Msg.GetFound() || latestCal.Msg.GetCalibration().GetCapacityUsd() != 520 {
		t.Fatalf("GetLatestQuotaCalibration = %#v err=%v", latestCal, err)
	}
	missingCal, err := alice.quota.GetLatestQuotaCalibration(ctx, connect.NewRequest(&agentv1.GetLatestQuotaCalibrationRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "never",
	}))
	if err != nil || missingCal.Msg.GetFound() || missingCal.Msg.GetCalibration() != nil {
		t.Fatalf("missing calibration = %#v err=%v", missingCal, err)
	}
	calList, err := alice.quota.ListQuotaCalibrations(ctx, connect.NewRequest(&agentv1.ListQuotaCalibrationsRequest{
		AccountId: apiQuotaAcctAlice, LimitType: strPtr("session"), Limit: 1, Offset: 1,
	}))
	if err != nil || calList.Msg.GetTotal() != 2 || len(calList.Msg.GetItems()) != 1 ||
		calList.Msg.GetItems()[0].GetId() != calibration.GetId() {
		t.Fatalf("ListQuotaCalibrations = %#v err=%v", calList, err)
	}
	_, err = alice.quota.CreateQuotaCalibration(ctx, connect.NewRequest(&agentv1.CreateQuotaCalibrationRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session", CapacityUsd: 100,
		SampleCount: 1, Confidence: apiFloat64Ptr(1.5),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	// Usage ledger and summary.
	occurred1 := clock.Add(-2 * time.Hour)
	ledgerResp, err := alice.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		AccountId: strPtr(apiQuotaAcctAlice), Provider: "claude-code", Model: strPtr("claude-sonnet"),
		OccurredAt: apiTS(occurred1), InputTokens: apiInt32Ptr(100), OutputTokens: apiInt32Ptr(50),
		CacheReadTokens: apiInt32Ptr(20), CostUsd: apiFloat64Ptr(0.75), CostSource: strPtr("reported"),
		MessageId: strPtr("msg_api_quota_alice"), OperationId: strPtr("op_api_quota_alice"),
		TopicId: strPtr("tpc_api_quota_alice"), AgentId: strPtr("agt_api_quota_alice"),
		ExternalEventId: strPtr("evt-1"), Metadata: mustStruct(t, map[string]any{"turn": 1}),
	}))
	if err != nil || !ledgerResp.Msg.GetCreated() {
		t.Fatalf("CreateQuotaUsageLedger = %#v err=%v", ledgerResp, err)
	}
	ledger := ledgerResp.Msg.GetLedger()
	if ledger.GetId() == "" || ledger.GetAccountId() != apiQuotaAcctAlice ||
		ledger.GetMessageId() != "msg_api_quota_alice" ||
		ledger.GetOperationId() != "op_api_quota_alice" ||
		ledger.GetTopicId() != "tpc_api_quota_alice" ||
		ledger.GetAgentId() != "agt_api_quota_alice" ||
		ledger.GetExternalEventId() != "evt-1" ||
		ledger.GetMetadata().AsMap()["turn"] != float64(1) {
		t.Fatalf("ledger = %#v", ledger)
	}
	replay, err := alice.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		Provider: "claude-code", OccurredAt: apiTS(occurred1), ExternalEventId: strPtr("evt-1"),
	}))
	if err != nil || replay.Msg.GetCreated() || replay.Msg.GetLedger().GetId() != ledger.GetId() {
		t.Fatalf("idempotent ledger = %#v err=%v", replay, err)
	}
	_, err = bob.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		Provider: "codex", OccurredAt: apiTS(occurred1), ExternalEventId: strPtr("evt-1"),
	}))
	requireCode(t, err, connect.CodeAlreadyExists)
	outOfScope, err := alice.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		Provider: "claude-code", OccurredAt: apiTS(clock.Add(-time.Hour)),
		MessageId: strPtr("msg_api_quota_bob"), OperationId: strPtr("op_api_quota_bob"),
		TopicId: strPtr("tpc_api_quota_bob"), AgentId: strPtr("agt_api_quota_bob"),
		ExternalEventId: strPtr("evt-2"),
	}))
	if err != nil || outOfScope.Msg.GetLedger().GetMessageId() != "" ||
		outOfScope.Msg.GetLedger().GetAgentId() != "" ||
		outOfScope.Msg.GetLedger().GetAccountId() != "" {
		t.Fatalf("out-of-scope links = %#v err=%v", outOfScope, err)
	}
	if _, err := alice.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		Provider: "codex", OccurredAt: apiTS(clock), InputTokens: apiInt32Ptr(200),
		OutputTokens: apiInt32Ptr(100), CostUsd: apiFloat64Ptr(1.5), ExternalEventId: strPtr("evt-3"),
	})); err != nil {
		t.Fatalf("CreateQuotaUsageLedger third: %v", err)
	}
	ledgerList, err := alice.quota.ListQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.ListQuotaUsageLedgerRequest{
		Provider: strPtr("claude-code"), AgentId: strPtr("agt_api_quota_alice"), Limit: 1,
	}))
	if err != nil || ledgerList.Msg.GetTotal() != 1 || len(ledgerList.Msg.GetItems()) != 1 ||
		ledgerList.Msg.GetItems()[0].GetId() != ledger.GetId() {
		t.Fatalf("ListQuotaUsageLedger filtered = %#v err=%v", ledgerList, err)
	}
	pageLedgers, err := alice.quota.ListQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.ListQuotaUsageLedgerRequest{
		Limit: 1, Offset: 1,
	}))
	if err != nil || pageLedgers.Msg.GetTotal() != 3 || len(pageLedgers.Msg.GetItems()) != 1 {
		t.Fatalf("ListQuotaUsageLedger page = %#v err=%v", pageLedgers, err)
	}
	summary, err := alice.quota.GetQuotaUsageSummary(ctx, connect.NewRequest(&agentv1.GetQuotaUsageSummaryRequest{}))
	if err != nil || summary.Msg.GetEntryCount() != 3 ||
		math.Abs(summary.Msg.GetTotalCostUsd()-2.25) > 1e-6 ||
		summary.Msg.GetInputTokens() != 300 || summary.Msg.GetOutputTokens() != 150 {
		t.Fatalf("GetQuotaUsageSummary = %#v err=%v", summary, err)
	}

	// Validation and auth/nil DB.
	_, err = alice.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session",
		ResetsAt: apiTS(resetsAt), WindowStartAt: apiTS(windowStart.Add(time.Second)),
		WindowSeconds: 5 * 60 * 60,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctAlice, Limit: -1,
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = alice.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		Provider: "", OccurredAt: apiTS(clock),
	}))
	requireCode(t, err, connect.CodeInvalidArgument)

	missingActor := startQuotaAPIServer(t, pgtest.DB, nil, opts...)
	_, err = missingActor.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctAlice,
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	anonymous := startQuotaAPIServer(t, pgtest.DB, testAnonymousActor(t), opts...)
	_, err = anonymous.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctAlice, LimitType: "session",
		ResetsAt: apiTS(resetsAt), WindowStartAt: apiTS(windowStart), WindowSeconds: 5 * 60 * 60,
	}))
	requireCode(t, err, connect.CodeUnauthenticated)
	nilDB := startQuotaAPIServer(t, nil, testActor(t, "alice", ""), opts...)
	_, err = nilDB.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctAlice,
	}))
	requireGenericInternal(t, err)
}

func TestAgentQuotaHandlerWorkspacePermissions(t *testing.T) {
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
	insertProviderAccount(t, apiQuotaAcctWSPublic, "alice", strPtr(wsOne), "claude-code", "public")
	insertProviderAccount(t, apiQuotaAcctWSPrivate, "bob", strPtr(wsOne), "codex", "private")
	insertProviderAccount(t, apiQuotaAcctWSTwo, "alice", strPtr(wsTwo), "claude-code", "public")
	insertDevice(t, apiQuotaDevWS, "alice", strPtr(wsOne), "public")
	insertDevice(t, apiQuotaDevWSPrivate, "bob", strPtr(wsOne), "private")
	insertRawAgent(t, "agt_api_quota_ws", "alice", strPtr(wsOne), "public", "api-quota-ws", false)
	insertTopic(t, "tpc_api_quota_ws", "alice", strPtr(wsOne), strPtr("agt_api_quota_ws"), strPtr("public"))
	insertMessage(t, "msg_api_quota_ws", "alice", strPtr(wsOne), strPtr("tpc_api_quota_ws"), strPtr("agt_api_quota_ws"))
	insertOperation(t, "op_api_quota_ws", "alice", strPtr(wsOne))

	clock := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	opts := []api.HandlerOption{api.WithClock(func() time.Time { return clock })}
	ctx := testContext(t)
	aliceWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", wsOne), opts...)
	bobWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "bob", wsOne), opts...)
	carolWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "carol", wsOne), opts...)
	eveWS := startQuotaAPIServer(t, pgtest.DB, testActor(t, "eve", wsOne), opts...)
	aliceWS2 := startQuotaAPIServer(t, pgtest.DB, testActor(t, "alice", wsTwo), opts...)

	resetsAt := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	windowStart := resetsAt.Add(-5 * time.Hour)
	windowResp, err := bobWS.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session",
		ResetsAt: apiTS(resetsAt), WindowStartAt: apiTS(windowStart),
		WindowSeconds: 5 * 60 * 60, PeakUtilization: apiInt32Ptr(20),
	}))
	if err != nil || windowResp.Msg.GetWindow().GetWorkspaceId() != wsOne {
		t.Fatalf("bobWS UpsertQuotaWindow = %#v err=%v", windowResp, err)
	}
	_, err = carolWS.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session",
		ResetsAt: apiTS(resetsAt), WindowStartAt: apiTS(windowStart), WindowSeconds: 5 * 60 * 60,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = eveWS.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session",
		ResetsAt: apiTS(resetsAt), WindowStartAt: apiTS(windowStart), WindowSeconds: 5 * 60 * 60,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctWSPrivate, LimitType: "session",
		ResetsAt: apiTS(resetsAt), WindowStartAt: apiTS(windowStart), WindowSeconds: 5 * 60 * 60,
	}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := bobWS.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctWSPrivate, LimitType: "session",
		ResetsAt: apiTS(resetsAt), WindowStartAt: apiTS(windowStart),
		WindowSeconds: 5 * 60 * 60, PeakUtilization: apiInt32Ptr(10),
	})); err != nil {
		t.Fatalf("bobWS private UpsertQuotaWindow: %v", err)
	}
	_, err = aliceWS2.quota.UpsertQuotaWindow(ctx, connect.NewRequest(&agentv1.UpsertQuotaWindowRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session",
		ResetsAt: apiTS(resetsAt), WindowStartAt: apiTS(windowStart), WindowSeconds: 5 * 60 * 60,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Viewer can read; non-member cannot; private accounts stay hidden.
	if list, err := carolWS.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctWSPublic,
	})); err != nil || list.Msg.GetTotal() != 1 {
		t.Fatalf("viewer ListQuotaWindows = %#v err=%v", list, err)
	}
	_, err = eveWS.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctWSPublic,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctWSPrivate,
	}))
	requireCode(t, err, connect.CodeNotFound)
	if list, err := aliceWS.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctWSPublic,
	})); err != nil || list.Msg.GetTotal() != 1 || list.Msg.GetItems()[0].GetUserId() != "bob" {
		t.Fatalf("aliceWS shared ListQuotaWindows = %#v err=%v", list, err)
	}
	_, err = aliceWS2.quota.ListQuotaWindows(ctx, connect.NewRequest(&agentv1.ListQuotaWindowsRequest{
		AccountId: apiQuotaAcctWSPublic,
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Snapshot/device visibility and writes.
	if _, err := bobWS.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctWSPublic, DeviceId: strPtr(apiQuotaDevWS),
		LimitType: "session", Utilization: 25,
	})); err != nil {
		t.Fatalf("bobWS CreateQuotaSnapshot: %v", err)
	}
	_, err = carolWS.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session", Utilization: 25,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = aliceWS.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctWSPublic, DeviceId: strPtr(apiQuotaDevWSPrivate),
		LimitType: "session", Utilization: 25,
	}))
	requireCode(t, err, connect.CodeNotFound)
	if _, err := bobWS.quota.CreateQuotaSnapshot(ctx, connect.NewRequest(&agentv1.CreateQuotaSnapshotRequest{
		AccountId: apiQuotaAcctWSPublic, DeviceId: strPtr(apiQuotaDevWSPrivate),
		LimitType: "session", Utilization: 25,
	})); err != nil {
		t.Fatalf("bobWS private device snapshot: %v", err)
	}
	if _, err := aliceWS.quota.CreateQuotaCalibration(ctx, connect.NewRequest(&agentv1.CreateQuotaCalibrationRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session", CapacityUsd: 500, SampleCount: 4,
	})); err != nil {
		t.Fatalf("aliceWS CreateQuotaCalibration: %v", err)
	}
	_, err = carolWS.quota.CreateQuotaCalibration(ctx, connect.NewRequest(&agentv1.CreateQuotaCalibrationRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session", CapacityUsd: 500, SampleCount: 4,
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	if latest, err := bobWS.quota.GetLatestQuotaCalibration(ctx, connect.NewRequest(&agentv1.GetLatestQuotaCalibrationRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session",
	})); err != nil || !latest.Msg.GetFound() {
		t.Fatalf("bobWS GetLatestQuotaCalibration = %#v err=%v", latest, err)
	}
	_, err = aliceWS2.quota.GetLatestQuotaCalibration(ctx, connect.NewRequest(&agentv1.GetLatestQuotaCalibrationRequest{
		AccountId: apiQuotaAcctWSPublic, LimitType: "session",
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Ledger workspace scope and viewer permissions.
	if _, err := bobWS.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		AccountId: strPtr(apiQuotaAcctWSPublic), Provider: "claude-code",
		OccurredAt: apiTS(clock), AgentId: strPtr("agt_api_quota_ws"),
		TopicId: strPtr("tpc_api_quota_ws"), MessageId: strPtr("msg_api_quota_ws"),
		OperationId: strPtr("op_api_quota_ws"), CostUsd: apiFloat64Ptr(1),
		ExternalEventId: strPtr("evt-ws"),
	})); err != nil {
		t.Fatalf("bobWS CreateQuotaUsageLedger: %v", err)
	}
	wsLedgers, err := aliceWS.quota.ListQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.ListQuotaUsageLedgerRequest{
		AgentId: strPtr("agt_api_quota_ws"),
	}))
	if err != nil || wsLedgers.Msg.GetTotal() != 1 ||
		wsLedgers.Msg.GetItems()[0].GetWorkspaceId() != wsOne ||
		wsLedgers.Msg.GetItems()[0].GetAgentId() != "agt_api_quota_ws" {
		t.Fatalf("aliceWS ListQuotaUsageLedger = %#v err=%v", wsLedgers, err)
	}
	if _, err := bobWS.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		AccountId: strPtr(apiQuotaAcctWSPrivate), Provider: "codex",
		OccurredAt: apiTS(clock), CostUsd: apiFloat64Ptr(0.25),
		ExternalEventId: strPtr("evt-ws-priv"),
	})); err != nil {
		t.Fatalf("bobWS private ledger: %v", err)
	}
	aliceWsSummary, err := aliceWS.quota.GetQuotaUsageSummary(ctx, connect.NewRequest(&agentv1.GetQuotaUsageSummaryRequest{}))
	if err != nil || aliceWsSummary.Msg.GetEntryCount() != 1 ||
		math.Abs(aliceWsSummary.Msg.GetTotalCostUsd()-1) > 1e-6 {
		t.Fatalf("aliceWS summary leaked private ledger = %#v err=%v", aliceWsSummary, err)
	}
	_, err = carolWS.quota.CreateQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.CreateQuotaUsageLedgerRequest{
		Provider: "claude-code", OccurredAt: apiTS(clock),
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	_, err = eveWS.quota.ListQuotaUsageLedger(ctx, connect.NewRequest(&agentv1.ListQuotaUsageLedgerRequest{}))
	requireCode(t, err, connect.CodePermissionDenied)
}
