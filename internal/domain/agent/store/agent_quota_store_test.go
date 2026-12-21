package store_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

const (
	quotaAcctAlice     = "11111111-1111-4111-8111-111111111111"
	quotaAcctBob       = "22222222-2222-4222-8222-222222222222"
	quotaAcctWSPublic  = "33333333-3333-4333-8333-333333333333"
	quotaAcctWSPrivate = "44444444-4444-4444-8444-444444444444"
	quotaAcctWSTwo     = "55555555-5555-4555-8555-555555555555"
	quotaDevAlice      = "66666666-6666-4666-8666-666666666666"
	quotaDevBob        = "77777777-7777-4777-8777-777777777777"
	quotaDevWS         = "88888888-8888-4888-8888-888888888888"
)

func quotaIntPtr(value int) *int              { return &value }
func quotaInt64Ptr(value int64) *int64        { return &value }
func quotaFloatPtr(value float64) *float64    { return &value }
func quotaTimePtr(value time.Time) *time.Time { return &value }

func setupQuotaStoreScope(t *testing.T) {
	t.Helper()
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, wsOne)
	insertWorkspace(t, wsTwo)
	insertWorkspaceMember(t, wsOne, "alice", "owner")
	insertWorkspaceMember(t, wsOne, "bob", "member")
	insertWorkspaceMember(t, wsOne, "carol", "viewer")
	insertWorkspaceMember(t, wsTwo, "alice", "owner")
	insertProviderAccount(t, quotaAcctAlice, "alice", nil, "claude-code", "public")
	insertProviderAccount(t, quotaAcctBob, "bob", nil, "codex", "public")
	insertProviderAccount(t, quotaAcctWSPublic, "alice", strPtr(wsOne), "claude-code", "public")
	insertProviderAccount(t, quotaAcctWSPrivate, "bob", strPtr(wsOne), "codex", "private")
	insertProviderAccount(t, quotaAcctWSTwo, "alice", strPtr(wsTwo), "claude-code", "public")
	insertDevice(t, quotaDevAlice, "alice", nil, "private")
	insertDevice(t, quotaDevBob, "bob", nil, "private")
	insertDevice(t, quotaDevWS, "alice", strPtr(wsOne), "public")
}

func TestAgentQuotaStoreWindowsAndSnapshots(t *testing.T) {
	setupQuotaStoreScope(t)
	ctx := context.Background()
	clock := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return clock }
	alice := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{UserID: "alice", Clock: nowFn})
	bob := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{UserID: "bob", Clock: nowFn})
	aliceWS := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: nowFn,
	})
	bobWS := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: nowFn,
	})
	aliceWS2 := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsTwo), Clock: nowFn,
	})

	resetsAt := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	windowStart := resetsAt.Add(-5 * time.Hour)
	firstSeen := clock
	lastSeen := clock.Add(5 * time.Minute)
	created, err := alice.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID:            quotaAcctAlice,
		LimitType:            "session",
		ScopeKey:             "",
		ResetsAt:             resetsAt,
		WindowStartAt:        windowStart,
		WindowSeconds:        5 * 60 * 60,
		PeakUtilization:      40,
		LastUtilization:      quotaIntPtr(30),
		ObservedCostUSD:      quotaFloatPtr(1.25),
		ObservedTokens:       quotaInt64Ptr(500),
		EstimatedCapacityUSD: quotaFloatPtr(100),
		Contaminated:         false,
		FirstSeenAt:          quotaTimePtr(firstSeen),
		LastSeenAt:           quotaTimePtr(lastSeen),
	})
	if err != nil {
		t.Fatalf("UpsertWindow: %v", err)
	}
	if created.ID == "" || created.AccountID != quotaAcctAlice || created.UserID != "alice" ||
		created.WorkspaceID != nil || created.LimitType != "session" || created.ScopeKey != "" ||
		!created.ResetsAt.Equal(resetsAt) || !created.WindowStartAt.Equal(windowStart) ||
		created.WindowSeconds != 5*60*60 || created.PeakUtilization != 40 ||
		created.LastUtilization == nil || *created.LastUtilization != 30 ||
		created.ObservedCostUSD == nil || *created.ObservedCostUSD != 1.25 ||
		created.ObservedTokens == nil || *created.ObservedTokens != 500 ||
		created.EstimatedCapacityUSD == nil || *created.EstimatedCapacityUSD != 100 ||
		created.Contaminated || created.RateLimitedAt != nil ||
		created.FirstSeenAt == nil || !created.FirstSeenAt.Equal(firstSeen) ||
		created.LastSeenAt == nil || !created.LastSeenAt.Equal(lastSeen) ||
		!created.AccessedAt.Equal(clock) || !created.CreatedAt.Equal(clock) ||
		!created.UpdatedAt.Equal(clock) {
		t.Fatalf("created window = %#v", created)
	}

	clock = clock.Add(time.Minute)
	rateLimited := clock
	updated, err := alice.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID:       quotaAcctAlice,
		LimitType:       "session",
		ResetsAt:        resetsAt,
		WindowStartAt:   windowStart,
		WindowSeconds:   5 * 60 * 60,
		PeakUtilization: 25,
		LastUtilization: quotaIntPtr(65),
		RateLimitedAt:   quotaTimePtr(rateLimited),
		ObservedCostUSD: quotaFloatPtr(2.5),
		ObservedTokens:  quotaInt64Ptr(1200),
		Contaminated:    true,
		FirstSeenAt:     quotaTimePtr(firstSeen),
		LastSeenAt:      quotaTimePtr(rateLimited),
	})
	if err != nil {
		t.Fatalf("second UpsertWindow: %v", err)
	}
	if updated.ID != created.ID || updated.PeakUtilization != 40 ||
		updated.LastUtilization == nil || *updated.LastUtilization != 65 ||
		updated.RateLimitedAt == nil || !updated.RateLimitedAt.Equal(rateLimited) ||
		updated.ObservedCostUSD == nil || *updated.ObservedCostUSD != 2.5 ||
		updated.ObservedTokens == nil || *updated.ObservedTokens != 1200 ||
		!updated.Contaminated || !updated.CreatedAt.Equal(clock.Add(-time.Minute)) ||
		!updated.UpdatedAt.Equal(clock) || !updated.AccessedAt.Equal(clock.Add(-time.Minute)) {
		t.Fatalf("updated window = %#v", updated)
	}
	laterRateLimit := clock.Add(10 * time.Minute)
	third, err := alice.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID:       quotaAcctAlice,
		LimitType:       "session",
		ResetsAt:        resetsAt,
		WindowStartAt:   windowStart,
		WindowSeconds:   5 * 60 * 60,
		PeakUtilization: 10,
		RateLimitedAt:   quotaTimePtr(laterRateLimit),
		Contaminated:    false,
	})
	if err != nil {
		t.Fatalf("third UpsertWindow: %v", err)
	}
	if third.PeakUtilization != 40 || third.RateLimitedAt == nil ||
		!third.RateLimitedAt.Equal(rateLimited) || third.Contaminated {
		t.Fatalf("third window = %#v", third)
	}

	// Validation and cross-scope references.
	if _, err := alice.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID: quotaAcctAlice, LimitType: "session",
		ResetsAt: resetsAt, WindowStartAt: windowStart.Add(time.Second),
		WindowSeconds: 5 * 60 * 60,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("mismatched window start err = %v", err)
	}
	if _, err := alice.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID: quotaAcctAlice, LimitType: "session",
		ResetsAt: resetsAt, WindowStartAt: windowStart,
		WindowSeconds: 5 * 60 * 60, PeakUtilization: 101,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid utilization err = %v", err)
	}
	if _, err := bob.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID: quotaAcctAlice, LimitType: "session",
		ResetsAt: resetsAt, WindowStartAt: windowStart, WindowSeconds: 5 * 60 * 60,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user account err = %v", err)
	}
	if _, err := aliceWS.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID: quotaAcctWSPrivate, LimitType: "session",
		ResetsAt: resetsAt, WindowStartAt: windowStart, WindowSeconds: 5 * 60 * 60,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("private account err = %v", err)
	}
	if _, err := bobWS.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID: quotaAcctWSPrivate, LimitType: "session",
		ResetsAt: resetsAt, WindowStartAt: windowStart, WindowSeconds: 5 * 60 * 60,
		PeakUtilization: 10,
	}); err != nil {
		t.Fatalf("owner private account upsert: %v", err)
	}
	if _, err := aliceWS.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID: quotaAcctWSPublic, LimitType: "session",
		ResetsAt: resetsAt, WindowStartAt: windowStart, WindowSeconds: 5 * 60 * 60,
		PeakUtilization: 20,
	}); err != nil {
		t.Fatalf("workspace public account upsert: %v", err)
	}

	// Additional windows for list filters and ordering.
	resetsLater := resetsAt.Add(5 * time.Hour)
	if _, err := alice.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID: quotaAcctAlice, LimitType: "weekly_all", ScopeKey: "Fable",
		ResetsAt: resetsLater, WindowStartAt: resetsLater.Add(-7 * 24 * time.Hour),
		WindowSeconds: 7 * 24 * 60 * 60, PeakUtilization: 15,
	}); err != nil {
		t.Fatalf("weekly window: %v", err)
	}
	windows, total, err := alice.ListWindows(ctx, store.ListQuotaWindowsParams{AccountID: quotaAcctAlice})
	if err != nil || total != 2 || len(windows) != 2 {
		t.Fatalf("ListWindows all = %#v total=%d err=%v", windows, total, err)
	}
	if !windows[0].ResetsAt.Equal(resetsLater) || windows[1].LimitType != "session" {
		t.Fatalf("ListWindows order = %#v", windows)
	}
	sessionOnly := "session"
	filtered, total, err := alice.ListWindows(ctx, store.ListQuotaWindowsParams{
		AccountID: quotaAcctAlice, LimitType: &sessionOnly,
	})
	if err != nil || total != 1 || len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("ListWindows filter = %#v total=%d err=%v", filtered, total, err)
	}
	emptyScope := ""
	scoped, total, err := alice.ListWindows(ctx, store.ListQuotaWindowsParams{
		AccountID: quotaAcctAlice, ScopeKey: &emptyScope,
	})
	if err != nil || total != 1 || len(scoped) != 1 {
		t.Fatalf("ListWindows empty scope = %#v total=%d err=%v", scoped, total, err)
	}
	page, total, err := alice.ListWindows(ctx, store.ListQuotaWindowsParams{
		AccountID: quotaAcctAlice, Limit: 1, Offset: 1,
	})
	if err != nil || total != 2 || len(page) != 1 || page[0].ID != created.ID {
		t.Fatalf("ListWindows page = %#v total=%d err=%v", page, total, err)
	}
	rangeFiltered, total, err := alice.ListWindows(ctx, store.ListQuotaWindowsParams{
		AccountID: quotaAcctAlice, ResetsFrom: quotaTimePtr(resetsAt),
		ResetsTo: quotaTimePtr(resetsAt),
	})
	if err != nil || total != 1 || len(rangeFiltered) != 1 || rangeFiltered[0].ID != created.ID {
		t.Fatalf("ListWindows range = %#v total=%d err=%v", rangeFiltered, total, err)
	}
	if _, _, err := bob.ListWindows(ctx, store.ListQuotaWindowsParams{AccountID: quotaAcctAlice}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user ListWindows err = %v", err)
	}
	wsWindows, total, err := bobWS.ListWindows(ctx, store.ListQuotaWindowsParams{AccountID: quotaAcctWSPublic})
	if err != nil || total != 1 || len(wsWindows) != 1 || wsWindows[0].WorkspaceID == nil ||
		*wsWindows[0].WorkspaceID != wsOne {
		t.Fatalf("bobWS ListWindows = %#v total=%d err=%v", wsWindows, total, err)
	}
	if _, _, err := aliceWS2.ListWindows(ctx, store.ListQuotaWindowsParams{AccountID: quotaAcctWSPublic}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-workspace ListWindows err = %v", err)
	}

	// Snapshots.
	captured1 := clock.Add(-10 * time.Minute)
	captured2 := clock.Add(-5 * time.Minute)
	snap1, err := alice.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID:   quotaAcctAlice,
		DeviceID:    strPtr(quotaDevAlice),
		LimitType:   "session",
		ResetsAt:    quotaTimePtr(resetsAt),
		Utilization: 30,
		Severity:    strPtr("normal"),
		IsActive:    boolPtr(true),
		CapturedAt:  quotaTimePtr(captured1),
		Raw:         map[string]any{"kind": "session"},
	})
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	if snap1.ID == "" || snap1.AccountID != quotaAcctAlice || snap1.UserID != "alice" ||
		snap1.WorkspaceID != nil || snap1.DeviceID == nil || *snap1.DeviceID != quotaDevAlice ||
		snap1.LimitType != "session" || snap1.ScopeKey != "" ||
		snap1.ResetsAt == nil || !snap1.ResetsAt.Equal(resetsAt) ||
		snap1.Utilization != 30 || snap1.Severity == nil || *snap1.Severity != "normal" ||
		snap1.IsActive == nil || !*snap1.IsActive ||
		!snap1.CapturedAt.Equal(captured1) || snap1.Raw["kind"] != "session" ||
		!snap1.CreatedAt.Equal(clock) {
		t.Fatalf("snapshot = %#v", snap1)
	}
	snap2, err := alice.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID: quotaAcctAlice, LimitType: "session", Utilization: 70,
		CapturedAt: quotaTimePtr(captured2),
	})
	if err != nil {
		t.Fatalf("CreateSnapshot snap2: %v", err)
	}
	snap0, err := alice.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID: quotaAcctAlice, LimitType: "session", Utilization: 50,
		CapturedAt: quotaTimePtr(captured1.Add(-time.Minute)),
	})
	if err != nil {
		t.Fatalf("CreateSnapshot snap0: %v", err)
	}
	snapWeekly, err := alice.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID: quotaAcctAlice, LimitType: "weekly_all", ScopeKey: "Fable", Utilization: 10,
		CapturedAt: quotaTimePtr(captured2.Add(time.Second)),
	})
	if err != nil {
		t.Fatalf("CreateSnapshot weekly: %v", err)
	}
	snapshots, total, err := alice.ListSnapshots(ctx, store.ListQuotaSnapshotsParams{AccountID: quotaAcctAlice})
	if err != nil || total != 4 || len(snapshots) != 4 {
		t.Fatalf("ListSnapshots = %#v total=%d err=%v", snapshots, total, err)
	}
	if snapshots[0].ID != snap0.ID || snapshots[1].ID != snap1.ID || snapshots[2].ID != snap2.ID {
		t.Fatalf("ListSnapshots order = %#v", snapshots)
	}
	sessionSnapshots, total, err := alice.ListSnapshots(ctx, store.ListQuotaSnapshotsParams{
		AccountID: quotaAcctAlice, LimitType: &sessionOnly,
		CapturedFrom: quotaTimePtr(captured1), CapturedTo: quotaTimePtr(captured2),
	})
	if err != nil || total != 2 || len(sessionSnapshots) != 2 ||
		sessionSnapshots[0].ID != snap1.ID || sessionSnapshots[1].ID != snap2.ID {
		t.Fatalf("ListSnapshots filtered = %#v total=%d err=%v", sessionSnapshots, total, err)
	}
	pageSnapshots, total, err := alice.ListSnapshots(ctx, store.ListQuotaSnapshotsParams{
		AccountID: quotaAcctAlice, Limit: 1, Offset: 2,
	})
	if err != nil || total != 4 || len(pageSnapshots) != 1 || pageSnapshots[0].ID != snap2.ID {
		t.Fatalf("ListSnapshots page = %#v total=%d err=%v", pageSnapshots, total, err)
	}
	latest, err := alice.LatestSnapshots(ctx, store.LatestQuotaSnapshotsParams{AccountID: quotaAcctAlice})
	if err != nil || len(latest) != 2 {
		t.Fatalf("LatestSnapshots = %#v err=%v", latest, err)
	}
	if latest[0].LimitType != "session" || latest[0].ID != snap2.ID ||
		latest[1].LimitType != "weekly_all" || latest[1].ID != snapWeekly.ID {
		t.Fatalf("LatestSnapshots buckets = %#v", latest)
	}
	if latestSession, err := alice.LatestSnapshots(ctx, store.LatestQuotaSnapshotsParams{
		AccountID: quotaAcctAlice, LimitType: &sessionOnly,
	}); err != nil || len(latestSession) != 1 || latestSession[0].ID != snap2.ID {
		t.Fatalf("LatestSnapshots filtered = %#v err=%v", latestSession, err)
	}
	if _, err := bob.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID: quotaAcctAlice, LimitType: "session", Utilization: 10,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user CreateSnapshot err = %v", err)
	}
	if _, err := alice.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID: quotaAcctAlice, DeviceID: strPtr(quotaDevBob),
		LimitType: "session", Utilization: 10,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user device err = %v", err)
	}
	if _, err := alice.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID: quotaAcctAlice, LimitType: "session", Utilization: 101,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid snapshot utilization err = %v", err)
	}
	wsSnap, err := aliceWS.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID: quotaAcctWSPublic, DeviceID: strPtr(quotaDevWS),
		LimitType: "session", Utilization: 12,
	})
	if err != nil || wsSnap.WorkspaceID == nil || *wsSnap.WorkspaceID != wsOne ||
		wsSnap.DeviceID == nil || *wsSnap.DeviceID != quotaDevWS {
		t.Fatalf("workspace snapshot = %#v err=%v", wsSnap, err)
	}
}

func TestAgentQuotaStoreCalibrationsLedgerSummaryAndCascade(t *testing.T) {
	setupQuotaStoreScope(t)
	ctx := context.Background()
	clock := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return clock }
	alice := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{UserID: "alice", Clock: nowFn})
	bob := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{UserID: "bob", Clock: nowFn})
	aliceWS := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{
		UserID: "alice", WorkspaceID: strPtr(wsOne), Clock: nowFn,
	})
	bobWS := store.NewAgentQuotaStore(pgtest.DB, store.AgentQuotaStoreOptions{
		UserID: "bob", WorkspaceID: strPtr(wsOne), Clock: nowFn,
	})

	insertRawAgent(t, "agt_quota_alice", "alice", nil, "public", "quota-alice", false)
	insertRawAgent(t, "agt_quota_bob", "bob", nil, "public", "quota-bob", false)
	insertTopic(t, "tpc_quota_alice", "alice", nil, strPtr("agt_quota_alice"), strPtr("public"))
	insertTopic(t, "tpc_quota_bob", "bob", nil, strPtr("agt_quota_bob"), strPtr("public"))
	insertMessage(t, "msg_quota_alice", "alice", nil, strPtr("tpc_quota_alice"), strPtr("agt_quota_alice"))
	insertMessage(t, "msg_quota_bob", "bob", nil, strPtr("tpc_quota_bob"), strPtr("agt_quota_bob"))
	insertOperation(t, "op_quota_alice", "alice", nil)
	insertOperation(t, "op_quota_bob", "bob", nil)

	cal1, err := alice.CreateCalibration(ctx, store.QuotaCalibrationInput{
		AccountID:                quotaAcctAlice,
		LimitType:                "session",
		ScopeKey:                 "",
		CapacityUSD:              500,
		CapacityTokensEquivalent: quotaInt64Ptr(10_000_000),
		ModelMix:                 map[string]float64{"claude-sonnet": 0.8, "claude-opus": 0.2},
		SampleCount:              4,
		Confidence:               quotaFloatPtr(0.75),
		Method:                   strPtr("theil_sen"),
		WindowSeconds:            quotaIntPtr(5 * 60 * 60),
		CalibratedAt:             quotaTimePtr(clock.Add(-time.Hour)),
		Metadata:                 map[string]any{"note": "first"},
	})
	if err != nil {
		t.Fatalf("CreateCalibration: %v", err)
	}
	if cal1.ID == "" || cal1.AccountID != quotaAcctAlice || cal1.UserID != "alice" ||
		cal1.CapacityUSD != 500 || cal1.CapacityTokensEquivalent == nil ||
		*cal1.CapacityTokensEquivalent != 10_000_000 ||
		cal1.ModelMix["claude-sonnet"] != 0.8 || cal1.SampleCount != 4 ||
		cal1.Confidence == nil || *cal1.Confidence != 0.75 ||
		cal1.Method == nil || *cal1.Method != "theil_sen" ||
		cal1.WindowSeconds == nil || *cal1.WindowSeconds != 5*60*60 ||
		cal1.Metadata["note"] != "first" || !cal1.CreatedAt.Equal(clock) {
		t.Fatalf("calibration = %#v", cal1)
	}
	cal2, err := alice.CreateCalibration(ctx, store.QuotaCalibrationInput{
		AccountID: quotaAcctAlice, LimitType: "session", CapacityUSD: 520,
		SampleCount: 6, CalibratedAt: quotaTimePtr(clock),
	})
	if err != nil {
		t.Fatalf("CreateCalibration cal2: %v", err)
	}
	_, err = alice.CreateCalibration(ctx, store.QuotaCalibrationInput{
		AccountID: quotaAcctAlice, LimitType: "weekly_all", ScopeKey: "Fable",
		CapacityUSD: 1200, SampleCount: 3, CalibratedAt: quotaTimePtr(clock.Add(-2 * time.Hour)),
	})
	if err != nil {
		t.Fatalf("CreateCalibration weekly: %v", err)
	}
	latest, err := alice.LatestCalibration(ctx, store.LatestQuotaCalibrationParams{
		AccountID: quotaAcctAlice, LimitType: "session",
	})
	if err != nil || latest == nil || latest.ID != cal2.ID || latest.CapacityUSD != 520 {
		t.Fatalf("LatestCalibration = %#v err=%v", latest, err)
	}
	missing, err := alice.LatestCalibration(ctx, store.LatestQuotaCalibrationParams{
		AccountID: quotaAcctAlice, LimitType: "never",
	})
	if err != nil || missing != nil {
		t.Fatalf("missing calibration = %#v err=%v", missing, err)
	}
	calibrations, total, err := alice.ListCalibrations(ctx, store.ListQuotaCalibrationsParams{
		AccountID: quotaAcctAlice,
	})
	if err != nil || total != 3 || len(calibrations) != 3 || calibrations[0].ID != cal2.ID {
		t.Fatalf("ListCalibrations = %#v total=%d err=%v", calibrations, total, err)
	}
	sessionCalibrations, total, err := alice.ListCalibrations(ctx, store.ListQuotaCalibrationsParams{
		AccountID: quotaAcctAlice, LimitType: strPtr("session"),
		CalibratedFrom: quotaTimePtr(clock.Add(-2 * time.Hour)),
		CalibratedTo:   quotaTimePtr(clock),
	})
	if err != nil || total != 2 || len(sessionCalibrations) != 2 ||
		sessionCalibrations[0].ID != cal2.ID || sessionCalibrations[1].ID != cal1.ID {
		t.Fatalf("ListCalibrations filtered = %#v total=%d err=%v", sessionCalibrations, total, err)
	}
	pageCalibrations, total, err := alice.ListCalibrations(ctx, store.ListQuotaCalibrationsParams{
		AccountID: quotaAcctAlice, Limit: 1, Offset: 1,
	})
	if err != nil || total != 3 || len(pageCalibrations) != 1 || pageCalibrations[0].ID != cal1.ID {
		t.Fatalf("ListCalibrations page = %#v total=%d err=%v", pageCalibrations, total, err)
	}
	// Workspace-shared public account calibration is visible to members.
	if _, err := bobWS.CreateCalibration(ctx, store.QuotaCalibrationInput{
		AccountID: quotaAcctWSPublic, LimitType: "session", CapacityUSD: 800, SampleCount: 5,
	}); err != nil {
		t.Fatalf("bobWS CreateCalibration: %v", err)
	}
	wsLatest, err := aliceWS.LatestCalibration(ctx, store.LatestQuotaCalibrationParams{
		AccountID: quotaAcctWSPublic, LimitType: "session",
	})
	if err != nil || wsLatest == nil || wsLatest.CapacityUSD != 800 || wsLatest.UserID != "bob" {
		t.Fatalf("aliceWS LatestCalibration = %#v err=%v", wsLatest, err)
	}
	for _, bad := range []store.QuotaCalibrationInput{
		{AccountID: quotaAcctAlice, LimitType: "session", CapacityUSD: -1, SampleCount: 1},
		{AccountID: quotaAcctAlice, LimitType: "session", CapacityUSD: 1, SampleCount: -1},
		{AccountID: quotaAcctAlice, LimitType: "session", CapacityUSD: 1, SampleCount: 1, Confidence: quotaFloatPtr(1.5)},
	} {
		if _, err := alice.CreateCalibration(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid calibration %#v err = %v", bad, err)
		}
	}
	if _, err := bob.CreateCalibration(ctx, store.QuotaCalibrationInput{
		AccountID: quotaAcctAlice, LimitType: "session", CapacityUSD: 1, SampleCount: 1,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user calibration err = %v", err)
	}

	// Usage ledger.
	occurred1 := clock.Add(-2 * time.Hour)
	ledger1, created, err := alice.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		AccountID:       strPtr(quotaAcctAlice),
		Provider:        "claude-code",
		Model:           strPtr("claude-sonnet"),
		OccurredAt:      occurred1,
		InputTokens:     quotaIntPtr(100),
		OutputTokens:    quotaIntPtr(50),
		CacheReadTokens: quotaIntPtr(20),
		CostUSD:         quotaFloatPtr(0.75),
		CostSource:      strPtr("reported"),
		MessageID:       strPtr("msg_quota_alice"),
		OperationID:     strPtr("op_quota_alice"),
		TopicID:         strPtr("tpc_quota_alice"),
		AgentID:         strPtr("agt_quota_alice"),
		ExternalEventID: strPtr("evt-1"),
		Metadata:        map[string]any{"turn": float64(1)},
	})
	if err != nil || !created {
		t.Fatalf("CreateUsageLedger = %#v created=%v err=%v", ledger1, created, err)
	}
	if ledger1.ID == "" || ledger1.AccountID == nil || *ledger1.AccountID != quotaAcctAlice ||
		ledger1.UserID != "alice" || ledger1.WorkspaceID != nil ||
		ledger1.Provider != "claude-code" || ledger1.Model == nil || *ledger1.Model != "claude-sonnet" ||
		!ledger1.OccurredAt.Equal(occurred1) || ledger1.InputTokens == nil || *ledger1.InputTokens != 100 ||
		ledger1.OutputTokens == nil || *ledger1.OutputTokens != 50 ||
		ledger1.CacheReadTokens == nil || *ledger1.CacheReadTokens != 20 ||
		ledger1.CostUSD == nil || *ledger1.CostUSD != 0.75 ||
		ledger1.MessageID == nil || *ledger1.MessageID != "msg_quota_alice" ||
		ledger1.OperationID == nil || *ledger1.OperationID != "op_quota_alice" ||
		ledger1.TopicID == nil || *ledger1.TopicID != "tpc_quota_alice" ||
		ledger1.AgentID == nil || *ledger1.AgentID != "agt_quota_alice" ||
		ledger1.ExternalEventID == nil || *ledger1.ExternalEventID != "evt-1" ||
		ledger1.Metadata["turn"] != float64(1) || !ledger1.CreatedAt.Equal(clock) {
		t.Fatalf("ledger = %#v", ledger1)
	}
	replay, created, err := alice.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		Provider: "claude-code", OccurredAt: occurred1, ExternalEventID: strPtr("evt-1"),
	})
	if err != nil || created || replay.ID != ledger1.ID {
		t.Fatalf("idempotent ledger replay = %#v created=%v err=%v", replay, created, err)
	}
	if _, _, err := bob.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		Provider: "codex", OccurredAt: occurred1, ExternalEventID: strPtr("evt-1"),
	}); !errors.Is(err, store.ErrQuotaLedgerEventConflict) {
		t.Fatalf("cross-scope event conflict err = %v", err)
	}
	// Out-of-scope provenance links are stored as NULL.
	ledger2, created, err := alice.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		Provider:        "claude-code",
		OccurredAt:      clock.Add(-time.Hour),
		InputTokens:     quotaIntPtr(10),
		OutputTokens:    quotaIntPtr(5),
		CostUSD:         quotaFloatPtr(0.25),
		MessageID:       strPtr("msg_quota_bob"),
		OperationID:     strPtr("op_quota_bob"),
		TopicID:         strPtr("tpc_quota_bob"),
		AgentID:         strPtr("agt_quota_bob"),
		ExternalEventID: strPtr("evt-2"),
	})
	if err != nil || !created {
		t.Fatalf("CreateUsageLedger out-of-scope links = %#v created=%v err=%v", ledger2, created, err)
	}
	if ledger2.AccountID != nil || ledger2.MessageID != nil || ledger2.OperationID != nil ||
		ledger2.TopicID != nil || ledger2.AgentID != nil {
		t.Fatalf("out-of-scope links were kept: %#v", ledger2)
	}
	if _, _, err := alice.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		AccountID: strPtr(quotaAcctBob), Provider: "claude-code", OccurredAt: occurred1,
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user ledger account err = %v", err)
	}
	ledger3, _, err := alice.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		Provider: "codex", Model: strPtr("gpt-5"), OccurredAt: clock,
		InputTokens: quotaIntPtr(200), OutputTokens: quotaIntPtr(100), CostUSD: quotaFloatPtr(1.5),
		ExternalEventID: strPtr("evt-3"),
	})
	if err != nil {
		t.Fatalf("CreateUsageLedger ledger3: %v", err)
	}
	if _, _, err := bob.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		Provider: "codex", OccurredAt: clock, CostUSD: quotaFloatPtr(0.5),
		ExternalEventID: strPtr("evt-bob"),
	}); err != nil {
		t.Fatalf("bob CreateUsageLedger: %v", err)
	}
	for _, bad := range []store.QuotaUsageLedgerInput{
		{Provider: "", OccurredAt: clock},
		{Provider: "codex", OccurredAt: time.Time{}},
		{Provider: "codex", OccurredAt: clock, CostUSD: quotaFloatPtr(-1)},
		{Provider: "codex", OccurredAt: clock, InputTokens: quotaIntPtr(-1)},
	} {
		if _, _, err := alice.CreateUsageLedger(ctx, bad); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid ledger %#v err = %v", bad, err)
		}
	}
	ledgers, total, err := alice.ListUsageLedger(ctx, store.ListQuotaUsageLedgerParams{})
	if err != nil || total != 3 || len(ledgers) != 3 {
		t.Fatalf("ListUsageLedger = %#v total=%d err=%v", ledgers, total, err)
	}
	if ledgers[0].ID != ledger1.ID || ledgers[1].ID != ledger2.ID || ledgers[2].ID != ledger3.ID {
		t.Fatalf("ListUsageLedger order = %#v", ledgers)
	}
	filteredLedger, total, err := alice.ListUsageLedger(ctx, store.ListQuotaUsageLedgerParams{
		Provider: strPtr("claude-code"), AgentID: strPtr("agt_quota_alice"),
	})
	if err != nil || total != 1 || len(filteredLedger) != 1 || filteredLedger[0].ID != ledger1.ID {
		t.Fatalf("ListUsageLedger filtered = %#v total=%d err=%v", filteredLedger, total, err)
	}
	emptyAccount := ""
	unattributed, total, err := alice.ListUsageLedger(ctx, store.ListQuotaUsageLedgerParams{
		AccountID: &emptyAccount,
	})
	if err != nil || total != 2 || len(unattributed) != 2 {
		t.Fatalf("ListUsageLedger unattributed = %#v total=%d err=%v", unattributed, total, err)
	}
	pageLedgers, total, err := alice.ListUsageLedger(ctx, store.ListQuotaUsageLedgerParams{
		Limit: 1, Offset: 1,
	})
	if err != nil || total != 3 || len(pageLedgers) != 1 || pageLedgers[0].ID != ledger2.ID {
		t.Fatalf("ListUsageLedger page = %#v total=%d err=%v", pageLedgers, total, err)
	}
	occurredOnly, total, err := alice.ListUsageLedger(ctx, store.ListQuotaUsageLedgerParams{
		OccurredFrom: quotaTimePtr(occurred1), OccurredTo: quotaTimePtr(occurred1),
	})
	if err != nil || total != 1 || len(occurredOnly) != 1 || occurredOnly[0].ID != ledger1.ID {
		t.Fatalf("ListUsageLedger range = %#v total=%d err=%v", occurredOnly, total, err)
	}
	summary, err := alice.SummarizeUsage(ctx, store.QuotaUsageSummaryParams{})
	if err != nil {
		t.Fatalf("SummarizeUsage: %v", err)
	}
	if summary.EntryCount != 3 || math.Abs(summary.TotalCostUSD-2.5) > 1e-6 ||
		summary.InputTokens != 310 || summary.OutputTokens != 155 || summary.CacheReadTokens != 20 {
		t.Fatalf("summary = %#v", summary)
	}
	acctSummary, err := alice.SummarizeUsage(ctx, store.QuotaUsageSummaryParams{
		AccountID: strPtr(quotaAcctAlice),
	})
	if err != nil || acctSummary.EntryCount != 1 || math.Abs(acctSummary.TotalCostUSD-0.75) > 1e-6 {
		t.Fatalf("account summary = %#v err=%v", acctSummary, err)
	}
	providerSummary, err := alice.SummarizeUsage(ctx, store.QuotaUsageSummaryParams{
		Provider: strPtr("codex"),
	})
	if err != nil || providerSummary.EntryCount != 1 || math.Abs(providerSummary.TotalCostUSD-1.5) > 1e-6 {
		t.Fatalf("provider summary = %#v err=%v", providerSummary, err)
	}
	if _, err := bob.SummarizeUsage(ctx, store.QuotaUsageSummaryParams{
		AccountID: strPtr(quotaAcctAlice),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("cross-user summary err = %v", err)
	}
	// Workspace ledger visibility: a member must not see rows attached to
	// another member's private account or their unattributed rows.
	if _, _, err := bobWS.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		AccountID: strPtr(quotaAcctWSPrivate), Provider: "codex", OccurredAt: clock,
		CostUSD: quotaFloatPtr(0.4), ExternalEventID: strPtr("evt-ws-priv"),
	}); err != nil {
		t.Fatalf("bobWS private ledger: %v", err)
	}
	if _, _, err := aliceWS.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		AccountID: strPtr(quotaAcctWSPublic), Provider: "claude-code", OccurredAt: clock,
		CostUSD: quotaFloatPtr(0.6), ExternalEventID: strPtr("evt-ws-pub"),
	}); err != nil {
		t.Fatalf("aliceWS public ledger: %v", err)
	}
	if _, _, err := bobWS.CreateUsageLedger(ctx, store.QuotaUsageLedgerInput{
		Provider: "codex", OccurredAt: clock, CostUSD: quotaFloatPtr(0.1),
		ExternalEventID: strPtr("evt-ws-unattributed"),
	}); err != nil {
		t.Fatalf("bobWS unattributed ledger: %v", err)
	}
	aliceWsLedgers, total, err := aliceWS.ListUsageLedger(ctx, store.ListQuotaUsageLedgerParams{})
	if err != nil || total != 1 || len(aliceWsLedgers) != 1 ||
		aliceWsLedgers[0].ExternalEventID == nil || *aliceWsLedgers[0].ExternalEventID != "evt-ws-pub" {
		t.Fatalf("aliceWS ListUsageLedger = %#v total=%d err=%v", aliceWsLedgers, total, err)
	}
	bobWsLedgers, total, err := bobWS.ListUsageLedger(ctx, store.ListQuotaUsageLedgerParams{})
	if err != nil || total != 3 || len(bobWsLedgers) != 3 {
		t.Fatalf("bobWS ListUsageLedger = %#v total=%d err=%v", bobWsLedgers, total, err)
	}
	aliceWsSummary, err := aliceWS.SummarizeUsage(ctx, store.QuotaUsageSummaryParams{})
	if err != nil || aliceWsSummary.EntryCount != 1 ||
		math.Abs(aliceWsSummary.TotalCostUSD-0.6) > 1e-6 {
		t.Fatalf("aliceWS summary = %#v err=%v", aliceWsSummary, err)
	}
	bobWsSummary, err := bobWS.SummarizeUsage(ctx, store.QuotaUsageSummaryParams{})
	if err != nil || bobWsSummary.EntryCount != 3 ||
		math.Abs(bobWsSummary.TotalCostUSD-1.1) > 1e-6 {
		t.Fatalf("bobWS summary = %#v err=%v", bobWsSummary, err)
	}
	if _, _, err := aliceWS.ListUsageLedger(ctx, store.ListQuotaUsageLedgerParams{
		AccountID: strPtr(quotaAcctWSPrivate),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("aliceWS private ledger list err = %v", err)
	}

	// Cascade: account delete removes windows/snapshots/calibrations and
	// nulls ledger.account_id (ON DELETE SET NULL).
	resetsAt := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	if _, err := alice.UpsertWindow(ctx, store.QuotaWindowInput{
		AccountID: quotaAcctAlice, LimitType: "session",
		ResetsAt: resetsAt, WindowStartAt: resetsAt.Add(-5 * time.Hour), WindowSeconds: 5 * 60 * 60,
	}); err != nil {
		t.Fatalf("window before cascade: %v", err)
	}
	if _, err := alice.CreateSnapshot(ctx, store.QuotaSnapshotInput{
		AccountID: quotaAcctAlice, LimitType: "session", Utilization: 1,
	}); err != nil {
		t.Fatalf("snapshot before cascade: %v", err)
	}
	execSQL(t, `DELETE FROM agent_provider_accounts WHERE id = $1::uuid`, quotaAcctAlice)
	if count := countRows(t, `SELECT count(*) FROM agent_quota_windows WHERE account_id = $1::uuid`, quotaAcctAlice); count != 0 {
		t.Fatalf("windows after account delete = %d", count)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_quota_snapshots WHERE account_id = $1::uuid`, quotaAcctAlice); count != 0 {
		t.Fatalf("snapshots after account delete = %d", count)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_quota_calibrations WHERE account_id = $1::uuid`, quotaAcctAlice); count != 0 {
		t.Fatalf("calibrations after account delete = %d", count)
	}
	if count := countRows(t, `SELECT count(*) FROM agent_quota_usage_ledger WHERE external_event_id = 'evt-1' AND account_id IS NULL`); count != 1 {
		t.Fatalf("ledger account_id after delete = %d", count)
	}
	// User delete cascades remaining ledger/account rows.
	execSQL(t, `DELETE FROM users WHERE id = 'alice'`)
	if count := countRows(t, `SELECT count(*) FROM agent_quota_usage_ledger WHERE user_id = 'alice'`); count != 0 {
		t.Fatalf("alice ledger rows after user delete = %d", count)
	}
}
