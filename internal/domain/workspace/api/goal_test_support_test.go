package api_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type goalTestServer struct {
	url    string
	client workspacev1connect.GoalServiceClient
}

func startGoalServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) goalTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewGoalHandler(db).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newWorkspaceH2CClient(t)
	client := workspacev1connect.NewGoalServiceClient(httpClient, server.URL, opts...)
	return goalTestServer{url: server.URL, client: client}
}

func resetGoalDatabase(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		goal_traces,
		goal_subscriptions,
		goal_shares,
		goal_events,
		goal_node_decisions,
		goal_node_work_versions,
		goal_edges,
		goal_nodes,
		goals,
		work_versions,
		works,
		briefs,
		acceptances,
		widgets,
		widget_versions,
		metrics,
		project_environments,
		project_working_directories,
		project_members,
		projects,
		agents,
		workspace_team_members,
		workspace_teams,
		workspace_user_settings,
		workspace_invitations,
		workspace_members,
		workspace_audit_logs,
		tasks,
		resource_permissions,
		devices,
		agent_history_jobs,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func seedGoalAPIUsersWorkspaces(t *testing.T) {
	t.Helper()
	resetGoalDatabase(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws-goal-a", "goal-a", "Goal Workspace A", "owner")
	insertWorkspace(t, "ws-goal-b", "goal-b", "Goal Workspace B", "outsider")
	insertWorkspaceMember(t, "ws-goal-a", "owner", "owner")
	insertWorkspaceMember(t, "ws-goal-a", "member", "member")
	insertWorkspaceMember(t, "ws-goal-a", "viewer", "viewer")
	insertWorkspaceMember(t, "ws-goal-b", "outsider", "owner")
}

func insertGoalWorkAPI(t *testing.T, workID, workVersionID, workspaceID, userID, visibility string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO works (
			id, type, resource_type, title, identifier, tool_name, tool_identifier,
			user_id, workspace_id, visibility
		) VALUES ($1, 'document', 'document', 'Goal API work', $1, 'work', 'work', $2, NULLIF($3, ''), $4)`,
		workID, userID, workspaceID, visibility)
	execSQL(t, `
		INSERT INTO work_versions (
			id, work_id, version, title, status, change_type, tool_name, tool_identifier
		) VALUES ($1, $2, 1, 'Goal API version', 'active', 'create', 'work', 'work')`,
		workVersionID, workID)
}

func insertGoalSubscriptionSourceAPI(
	t *testing.T,
	workspaceID, userID, widgetID, versionID, metricID, contentHash string,
) {
	t.Helper()
	var ws any
	if workspaceID != "" {
		ws = workspaceID
	}
	execSQL(t, `INSERT INTO widgets (id, user_id, workspace_id, title) VALUES ($1, $2, $3, 'Widget')`,
		widgetID, userID, ws)
	execSQL(t, `
		INSERT INTO widget_versions (
			id, widget_id, user_id, workspace_id, version, runtime, script,
			content_hash, output_type, source_type
		) VALUES ($1, $2, $3, $4, 1, 'js', 'return 1', $5, 'json', 'user')`,
		versionID, widgetID, userID, ws, contentHash)
	execSQL(t, `UPDATE widgets SET published_version_id = $1 WHERE id = $2`, versionID, widgetID)
	execSQL(t, `
		INSERT INTO metrics (
			id, user_id, workspace_id, subject_type, subject_id, key, title,
			kind, unit, metadata
		) VALUES ($1, $2, $3, 'widget', $4, 'followers', 'Followers', 'gauge', 'count',
			jsonb_build_object('widgetContentHash', $5::text))`,
		metricID, userID, ws, widgetID, contentHash)
}
