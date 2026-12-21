package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestGoalStoreSharesSubscriptionsAndTraces(t *testing.T) {
	at, ws1, ws2 := seedGoalUserAndWorkspaces(t)
	ctx := context.Background()
	clock := advancingClock(at)
	owner := goalStoreForTest("owner", ws1, clock)
	member := goalStoreForTest("member", ws1, clock)
	viewer := goalStoreForTest("viewer", ws1, clock)
	outsider := goalStoreForTest("outsider", ws2, clock)

	seedGoalWork(t, "wk_goal_1", ws1, "owner", "public", "Unrelated work")
	goal := mustCreateGoal(t, owner, store.CreateGoalInput{Title: "Shareable"})
	memberGoal := mustCreateGoal(t, member, store.CreateGoalInput{Title: "Member public"})

	// ---- Shares ----
	if _, err := viewer.CreateShare(ctx, goal.ID, "link"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer share err = %v", err)
	}
	if _, err := member.CreateShare(ctx, goal.ID, "link"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member share owner goal err = %v", err)
	}
	if _, err := outsider.CreateShare(ctx, goal.ID, "link"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatalf("outsider share err = %v", err)
	}
	if _, err := owner.CreateShare(ctx, goal.ID, "weird"); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad share visibility err = %v", err)
	}
	share, err := owner.CreateShare(ctx, goal.ID, "private")
	if err != nil {
		t.Fatalf("create share: %v", err)
	}
	if len(share.ID) != 22 || share.GoalID != goal.ID || share.UserID != "owner" ||
		share.Visibility != "private" || share.PageViewCount != 0 ||
		share.WorkspaceID == nil || *share.WorkspaceID != ws1 {
		t.Fatalf("created share = %+v", share)
	}
	// Re-enable with link updates visibility but keeps the same row and id.
	reused, err := owner.CreateShare(ctx, goal.ID, "link")
	if err != nil || reused.ID != share.ID || reused.Visibility != "link" {
		t.Fatalf("reused share = %+v err=%v", reused, err)
	}
	// Workspace owner can share a member-created public goal; creator stays share owner.
	memberShare, err := owner.CreateShare(ctx, memberGoal.ID, "link")
	if err != nil || memberShare.UserID != "member" {
		t.Fatalf("owner share member goal = %+v err=%v", memberShare, err)
	}
	if got, err := owner.GetShareByGoal(ctx, goal.ID); err != nil || got == nil || got.ID != share.ID {
		t.Fatalf("get share = %+v err=%v", got, err)
	}
	if _, err := member.GetShareByGoal(ctx, goal.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member get owner share err = %v", err)
	}
	if _, err := owner.GetShareByGoal(ctx, memberGoal.ID); err != nil {
		t.Fatalf("owner get member goal share: %v", err)
	}
	noShare := mustCreateGoal(t, owner, store.CreateGoalInput{Title: "No share"})
	if got, err := owner.GetShareByGoal(ctx, noShare.ID); err != nil || got != nil {
		t.Fatalf("unshared goal = %+v err=%v", got, err)
	}
	updatedShare, err := owner.UpdateShareVisibility(ctx, goal.ID, "private")
	if err != nil || updatedShare.Visibility != "private" {
		t.Fatalf("update share visibility = %+v err=%v", updatedShare, err)
	}
	if _, err := owner.UpdateShareVisibility(ctx, noShare.ID, "link"); !errors.Is(err, store.ErrGoalShareNotFound) {
		t.Fatalf("update missing share err = %v", err)
	}
	if _, err := viewer.UpdateShareVisibility(ctx, goal.ID, "link"); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update share err = %v", err)
	}

	// Private share is denied to non-owner, readable by its owner.
	if _, err := member.GetSharedGoal(ctx, share.ID, "member"); !errors.Is(err, store.ErrGoalSharePrivate) {
		t.Fatalf("member private share err = %v", err)
	}
	if view, err := owner.GetSharedGoal(ctx, share.ID, "owner"); err != nil || !view.IsOwner || view.Visibility != "private" {
		t.Fatalf("owner private view = %+v err=%v", view, err)
	}
	if _, err := owner.UpdateShareVisibility(ctx, goal.ID, "link"); err != nil {
		t.Fatalf("set link visibility: %v", err)
	}
	// Public link read by a non-owner increments page views.
	before, err := owner.GetShareByGoal(ctx, goal.ID)
	if err != nil {
		t.Fatalf("get share: %v", err)
	}
	view, err := outsider.GetSharedGoal(ctx, share.ID, "outsider")
	if err != nil || view.IsOwner || view.Visibility != "link" || len(view.Graph.Nodes) == 0 {
		t.Fatalf("outsider link view = %+v err=%v", view, err)
	}
	after, err := owner.GetShareByGoal(ctx, goal.ID)
	if err != nil {
		t.Fatalf("get share after view: %v", err)
	}
	if after.PageViewCount != before.PageViewCount+1 {
		t.Fatalf("page view count = %d -> %d", before.PageViewCount, after.PageViewCount)
	}
	ownerView, err := owner.GetSharedGoal(ctx, share.ID, "owner")
	if err != nil || !ownerView.IsOwner {
		t.Fatalf("owner view = %+v err=%v", ownerView, err)
	}
	afterOwner, err := owner.GetShareByGoal(ctx, goal.ID)
	if err != nil || afterOwner.PageViewCount != after.PageViewCount {
		t.Fatalf("owner view incremented page count: %+v err=%v", afterOwner, err)
	}
	if _, err := owner.GetSharedGoal(ctx, "missing-share", "owner"); !errors.Is(err, store.ErrGoalShareNotFound) {
		t.Fatalf("missing share err = %v", err)
	}
	// Trashed goal is hidden even while its share row remains.
	trashed := mustCreateGoal(t, owner, store.CreateGoalInput{Title: "Trashed"})
	trashedShare, err := owner.CreateShare(ctx, trashed.ID, "link")
	if err != nil {
		t.Fatalf("share trashed goal: %v", err)
	}
	if _, err := testDB.ExecContext(ctx, `UPDATE goals SET is_deleted = true WHERE id = $1`, trashed.ID); err != nil {
		t.Fatalf("trash goal: %v", err)
	}
	if _, err := owner.GetSharedGoal(ctx, trashedShare.ID, "owner"); !errors.Is(err, store.ErrGoalShareNotFound) {
		t.Fatalf("trashed shared goal err = %v", err)
	}
	deleted, err := owner.DeleteShareByGoal(ctx, goal.ID)
	if err != nil || !deleted {
		t.Fatalf("delete share = %v err=%v", deleted, err)
	}
	if deleted, err := owner.DeleteShareByGoal(ctx, goal.ID); err != nil || deleted {
		t.Fatalf("delete share second time = %v err=%v", deleted, err)
	}

	// ---- Subscriptions ----
	widgetID := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	versionID := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	metricID := "mtr_goal_1"
	seedGoalSubscriptionSource(t, ws1, "owner", widgetID, versionID, metricID, "hash-1")
	binding := map[string]any{
		"semanticsHash": "hash-1",
		"criterionKey":  "followers",
		"metric":        map[string]any{"key": "followers", "kind": "gauge", "unit": "count"},
	}
	wake := map[string]any{"type": "threshold", "op": "gte", "target": 100.0}
	freshness := map[string]any{"maxAgeMs": 60000.0, "maxFutureSkewMs": 0.0}
	if _, err := viewer.BindSubscription(ctx, store.BindGoalSubscriptionInput{
		GoalID: goal.ID, WidgetID: widgetID, MetricID: goalStrPtr(metricID),
		ConfirmedVersionID: versionID, Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer bind subscription err = %v", err)
	}
	if _, err := member.BindSubscription(ctx, store.BindGoalSubscriptionInput{
		GoalID: goal.ID, WidgetID: widgetID, MetricID: goalStrPtr(metricID),
		ConfirmedVersionID: versionID, Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member bind owner goal subscription err = %v", err)
	}
	// Invalid policies and mismatched sources.
	badWake := map[string]any{"type": "threshold", "op": "neq", "target": 1.0}
	if _, err := owner.BindSubscription(ctx, store.BindGoalSubscriptionInput{
		GoalID: goal.ID, WidgetID: widgetID, MetricID: goalStrPtr(metricID),
		ConfirmedVersionID: versionID, Binding: binding, WakeCondition: badWake, FreshnessPolicy: freshness,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad wake err = %v", err)
	}
	badFreshness := map[string]any{"maxAgeMs": 0.0, "maxFutureSkewMs": 0.0}
	if _, err := owner.BindSubscription(ctx, store.BindGoalSubscriptionInput{
		GoalID: goal.ID, WidgetID: widgetID, MetricID: goalStrPtr(metricID),
		ConfirmedVersionID: versionID, Binding: binding, WakeCondition: wake, FreshnessPolicy: badFreshness,
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad freshness err = %v", err)
	}
	wrongHashBinding := map[string]any{
		"semanticsHash": "hash-wrong",
		"criterionKey":  "followers",
		"metric":        map[string]any{"key": "followers", "kind": "gauge", "unit": "count"},
	}
	if _, err := owner.BindSubscription(ctx, store.BindGoalSubscriptionInput{
		GoalID: goal.ID, WidgetID: widgetID, MetricID: goalStrPtr(metricID),
		ConfirmedVersionID: versionID, Binding: wrongHashBinding, WakeCondition: wake, FreshnessPolicy: freshness,
	}); !errors.Is(err, store.ErrGoalSubscriptionSourceNotFound) {
		t.Fatalf("mismatched semantics hash err = %v", err)
	}
	unknownVersion := "cccccccc-cccc-cccc-cccc-cccccccccccc"
	if _, err := owner.BindSubscription(ctx, store.BindGoalSubscriptionInput{
		GoalID: goal.ID, WidgetID: widgetID, MetricID: goalStrPtr(metricID),
		ConfirmedVersionID: unknownVersion, Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	}); !errors.Is(err, store.ErrGoalSubscriptionSourceNotFound) {
		t.Fatalf("missing version err = %v", err)
	}
	sub, err := owner.BindSubscription(ctx, store.BindGoalSubscriptionInput{
		GoalID: goal.ID, WidgetID: widgetID, MetricID: goalStrPtr(metricID),
		ConfirmedVersionID: versionID, Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	})
	if err != nil {
		t.Fatalf("bind subscription: %v", err)
	}
	if sub.GoalID != goal.ID || sub.WidgetID != widgetID || sub.MetricID == nil || *sub.MetricID != metricID ||
		sub.UserID != "owner" || sub.WorkspaceID == nil || *sub.WorkspaceID != ws1 ||
		sub.Enabled || sub.BindingRevision != 1 || sub.ConfirmedVersionID != versionID ||
		sub.Binding["semanticsHash"] != "hash-1" || sub.Cursor["lastWakeAt"] == nil {
		t.Fatalf("bound subscription = %+v", sub)
	}
	if _, err := owner.BindSubscription(ctx, store.BindGoalSubscriptionInput{
		GoalID: goal.ID, WidgetID: widgetID, MetricID: goalStrPtr(metricID),
		ConfirmedVersionID: versionID, Binding: binding, WakeCondition: wake, FreshnessPolicy: freshness,
	}); !errors.Is(err, store.ErrGoalSubscriptionConflict) {
		t.Fatalf("duplicate subscription err = %v", err)
	}
	listed, err := owner.ListSubscriptions(ctx, goal.ID)
	if err != nil || len(listed) != 1 || listed[0].ID != sub.ID {
		t.Fatalf("list subscriptions = %+v err=%v", listed, err)
	}
	if _, err := member.ListSubscriptions(ctx, goal.ID); err != nil {
		t.Fatalf("member list subscriptions: %v", err)
	}
	if _, err := outsider.ListSubscriptions(ctx, goal.ID); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatalf("outsider list subscriptions err = %v", err)
	}
	// Revision fence and enable/disable.
	if _, err := owner.UpdateSubscription(ctx, store.UpdateGoalSubscriptionInput{
		ID: sub.ID, BindingRevision: 2, Enabled: true, WakeCondition: wake, FreshnessPolicy: freshness,
	}); !errors.Is(err, store.ErrGoalSubscriptionRevision) {
		t.Fatalf("stale revision err = %v", err)
	}
	enabledSub, err := owner.UpdateSubscription(ctx, store.UpdateGoalSubscriptionInput{
		ID: sub.ID, BindingRevision: 1, Enabled: true, WakeCondition: wake, FreshnessPolicy: freshness,
	})
	if err != nil || !enabledSub.Enabled || enabledSub.BindingRevision != 2 {
		t.Fatalf("enable subscription = %+v err=%v", enabledSub, err)
	}
	disabledSub, err := owner.UpdateSubscription(ctx, store.UpdateGoalSubscriptionInput{
		ID: sub.ID, BindingRevision: 2, Enabled: false, WakeCondition: wake, FreshnessPolicy: freshness,
	})
	if err != nil || disabledSub.Enabled || disabledSub.BindingRevision != 3 {
		t.Fatalf("disable subscription = %+v err=%v", disabledSub, err)
	}
	if _, err := owner.UpdateSubscription(ctx, store.UpdateGoalSubscriptionInput{
		ID: "dddddddd-dddd-dddd-dddd-dddddddddddd", BindingRevision: 1, Enabled: false,
		WakeCondition: wake, FreshnessPolicy: freshness,
	}); !errors.Is(err, store.ErrGoalSubscriptionNotFound) {
		t.Fatalf("missing subscription err = %v", err)
	}

	// ---- Traces ----
	startedAt := at.Add(time.Hour)
	completedAt := at.Add(2 * time.Hour)
	trace, err := owner.UpsertTrace(ctx, store.UpsertGoalTraceInput{
		GoalID:            goal.ID,
		TraceS3Key:        goalStrPtr("traces/goal.json"),
		StartedAt:         &startedAt,
		CompletedAt:       &completedAt,
		FinalStatus:       goalStrPtr("achieved"),
		AdvancesTotal:     goalInt32Ptr(5),
		TicksTotal:        goalInt32Ptr(7),
		AdvancesByTrigger: map[string]any{"create": 1.0, "sweep": 4.0},
		AdvancesByOutcome: map[string]any{"settle": 5.0},
		TicksByBranch:     map[string]any{"dispatch": 2.0},
		TotalCost:         goalStrPtr("1.25"),
		WorkOperations:    goalInt32Ptr(3),
		NodesTotal:        goalInt32Ptr(4),
		WorkResolved:      goalInt32Ptr(2),
		WorkRetired:       goalInt32Ptr(1),
		FindingsTotal:     goalInt32Ptr(2),
		GatesOpened:       goalInt32Ptr(1),
		GatesResolved:     goalInt32Ptr(1),
		HumanWaitingMs:    goalInt32Ptr(500),
	})
	if err != nil {
		t.Fatalf("upsert trace: %v", err)
	}
	if trace.GoalID != goal.ID || trace.Title == nil || *trace.Title != "Shareable" ||
		trace.TotalCost == nil || !strings.HasPrefix(*trace.TotalCost, "1.25") ||
		trace.FinalStatus == nil || *trace.FinalStatus != "achieved" ||
		trace.AdvancesByTrigger["sweep"] == nil || trace.AdvancesTotal == nil || *trace.AdvancesTotal != 5 {
		t.Fatalf("upserted trace = %+v", trace)
	}
	if _, err := member.UpsertTrace(ctx, store.UpsertGoalTraceInput{GoalID: goal.ID}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("member upsert trace err = %v", err)
	}
	if _, err := outsider.UpsertTrace(ctx, store.UpsertGoalTraceInput{GoalID: goal.ID}); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatalf("outsider upsert trace err = %v", err)
	}
	gotTrace, err := owner.GetTrace(ctx, goal.ID)
	if err != nil || gotTrace == nil || gotTrace.GoalID != goal.ID || gotTrace.Title == nil || *gotTrace.Title != "Shareable" {
		t.Fatalf("get trace = %+v err=%v", gotTrace, err)
	}
	if gotTrace, err := member.GetTrace(ctx, goal.ID); err != nil || gotTrace == nil {
		t.Fatalf("member get public trace = %+v err=%v", gotTrace, err)
	}
	if gotTrace, err := outsider.GetTrace(ctx, goal.ID); err != nil || gotTrace != nil {
		t.Fatalf("outsider get trace = %+v err=%v", gotTrace, err)
	}
	if gotTrace, err := owner.GetTrace(ctx, noShare.ID); err != nil || gotTrace != nil {
		t.Fatalf("missing trace = %+v err=%v", gotTrace, err)
	}
	// Second goal with a later start; list orders newest first and scopes visibility.
	second := mustCreateGoal(t, owner, store.CreateGoalInput{Title: "Second trace"})
	later := at.Add(3 * time.Hour)
	if _, err := owner.UpsertTrace(ctx, store.UpsertGoalTraceInput{
		GoalID: second.ID, StartedAt: &later, FinalStatus: goalStrPtr("canceled"),
	}); err != nil {
		t.Fatalf("upsert second trace: %v", err)
	}
	// Upsert replaces the same row.
	updatedTrace, err := owner.UpsertTrace(ctx, store.UpsertGoalTraceInput{
		GoalID: goal.ID, StartedAt: &startedAt, FinalStatus: goalStrPtr("failed"),
	})
	if err != nil || updatedTrace.FinalStatus == nil || *updatedTrace.FinalStatus != "failed" {
		t.Fatalf("upsert replace trace = %+v err=%v", updatedTrace, err)
	}
	if count := countRows(t, "goal_traces", "goal_id = $1", goal.ID); count != 1 {
		t.Fatalf("trace rows after upsert = %d", count)
	}
	traces, err := owner.ListTraces(ctx, 10)
	if err != nil || len(traces) != 2 || traces[0].GoalID != second.ID || traces[1].GoalID != goal.ID {
		t.Fatalf("list traces = %+v err=%v", traces, err)
	}
	if traces[1].Title == nil || *traces[1].Title != "Shareable" {
		t.Fatalf("trace title = %+v", traces[1].Title)
	}
	if _, err := outsider.ListTraces(ctx, 10); err != nil {
		t.Fatalf("outsider list traces: %v", err)
	} else if got, err := outsider.ListTraces(ctx, 10); err != nil || len(got) != 0 {
		t.Fatalf("outsider traces = %+v err=%v", got, err)
	}
	// Deleting the goal cascades subscriptions and traces; works remain.
	if _, err := owner.Delete(ctx, goal.ID); err != nil {
		t.Fatalf("delete goal: %v", err)
	}
	if count := countRows(t, "goal_subscriptions", "goal_id = $1", goal.ID); count != 0 {
		t.Fatalf("subscriptions after delete = %d", count)
	}
	if count := countRows(t, "goal_traces", "goal_id = $1", goal.ID); count != 0 {
		t.Fatalf("traces after delete = %d", count)
	}
	if count := countRows(t, "works", "id = $1", "wk_goal_1"); count != 1 {
		t.Fatalf("works rows after goal delete = %d", count)
	}
}
