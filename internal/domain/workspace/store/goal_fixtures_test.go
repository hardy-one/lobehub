package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func resetGoalTestTables(t *testing.T) {
	t.Helper()
	_, err := testDB.ExecContext(context.Background(), `
		DELETE FROM goal_traces;
		DELETE FROM goal_subscriptions;
		DELETE FROM goal_shares;
		DELETE FROM goal_events;
		DELETE FROM goal_node_decisions;
		DELETE FROM goal_node_work_versions;
		DELETE FROM goal_edges;
		DELETE FROM goal_nodes;
		DELETE FROM goals;
		DELETE FROM work_versions;
		DELETE FROM works;
		DELETE FROM briefs;
		DELETE FROM acceptances;
		DELETE FROM widgets;
		DELETE FROM widget_versions;
		DELETE FROM metrics;`)
	if err != nil {
		t.Fatalf("reset goal tables: %v", err)
	}
	resetWorkspaceTables(t)
}

func goalStoreForTest(userID, workspaceID string, clock func() time.Time) *store.GoalStore {
	var pin *string
	if workspaceID != "" {
		pin = &workspaceID
	}
	return store.NewGoalStore(testDB, store.GoalStoreOptions{
		UserID:      userID,
		WorkspaceID: pin,
		Clock:       clock,
	})
}

func goalStrPtr(value string) *string { return &value }

func goalInt32Ptr(value int32) *int32 { return &value }

func mustCreateGoal(t *testing.T, gs *store.GoalStore, input store.CreateGoalInput) *store.GoalRecord {
	t.Helper()
	rec, err := gs.Create(context.Background(), input)
	if err != nil {
		t.Fatalf("create goal: %v", err)
	}
	return rec
}

func seedGoalUserAndWorkspaces(t *testing.T) (time.Time, string, string) {
	t.Helper()
	resetGoalTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider"} {
		mustInsertUser(t, id)
	}
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws1", "owner", "Workspace One", "ws-one", at)
	seedMember(t, "ws1", "member", "member", at)
	seedMember(t, "ws1", "viewer", "viewer", at)
	seedWorkspace(t, "ws2", "outsider", "Workspace Two", "ws-two", at)
	return at, "ws1", "ws2"
}

func seedGoalWork(t *testing.T, workID, workspaceID, userID, visibility, title string) (string, string) {
	t.Helper()
	workVersionID := "11111111-1111-1111-1111-11111111111" + workID[len(workID)-1:]
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO works (
			id, type, resource_type, title, identifier, tool_name, tool_identifier,
			user_id, workspace_id, visibility
		) VALUES ($1, 'document', 'document', $2, $1, 'work', 'work', $3, NULLIF($4, ''), $5)`,
		workID, title, userID, workspaceID, visibility,
	); err != nil {
		t.Fatalf("seed work %s: %v", workID, err)
	}
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO work_versions (
			id, work_id, version, title, status, change_type, tool_name, tool_identifier
		) VALUES ($1, $2, 1, $3, 'active', 'create', 'work', 'work')`,
		workVersionID, workID, title,
	); err != nil {
		t.Fatalf("seed work version %s: %v", workVersionID, err)
	}
	return workID, workVersionID
}

func seedGoalSubscriptionSource(
	t *testing.T,
	workspaceID, userID, widgetID, versionID, metricID, contentHash string,
) {
	t.Helper()
	var wsArg any
	if workspaceID != "" {
		wsArg = workspaceID
	}
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO widgets (id, user_id, workspace_id, title)
		VALUES ($1, $2, $3, 'Goal widget')`, widgetID, userID, wsArg); err != nil {
		t.Fatalf("seed widget %s: %v", widgetID, err)
	}
	if _, err := testDB.ExecContext(context.Background(), `
		INSERT INTO widget_versions (
			id, widget_id, user_id, workspace_id, version, runtime, script,
			content_hash, output_type, source_type
		) VALUES ($1, $2, $3, $4, 1, 'js', 'return 1', $5, 'json', 'user')`,
		versionID, widgetID, userID, wsArg, contentHash); err != nil {
		t.Fatalf("seed widget version %s: %v", versionID, err)
	}
	if _, err := testDB.ExecContext(context.Background(), `
		UPDATE widgets SET published_version_id = $1 WHERE id = $2`,
		versionID, widgetID); err != nil {
		t.Fatalf("publish widget version: %v", err)
	}
	if metricID != "" {
		if _, err := testDB.ExecContext(context.Background(), `
			INSERT INTO metrics (
				id, user_id, workspace_id, subject_type, subject_id, key, title,
				kind, unit, metadata
			) VALUES ($1, $2, $3, 'widget', $4, 'followers', 'Followers', 'gauge', 'count',
				jsonb_build_object('widgetContentHash', $5::text))`,
			metricID, userID, wsArg, widgetID, contentHash); err != nil {
			t.Fatalf("seed metric %s: %v", metricID, err)
		}
	}
}
