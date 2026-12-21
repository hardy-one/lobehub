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

type taskTestServer struct {
	url    string
	client workspacev1connect.TaskServiceClient
}

func startTaskServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) taskTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewTaskHandler(db).Mount(mux)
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
	client := workspacev1connect.NewTaskServiceClient(httpClient, server.URL, opts...)
	return taskTestServer{url: server.URL, client: client}
}

func resetTaskDatabase(t *testing.T) {
	t.Helper()
	resetDatabase(t)
	execSQL(t, `TRUNCATE TABLE
		task_labels,
		task_dependencies,
		task_documents,
		task_external_links,
		task_label_links,
		task_topics,
		documents,
		topics
		RESTART IDENTITY CASCADE`)
}

func insertTaskProject(t *testing.T, id, workspaceID, userID, visibility, identifier string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO projects (id, name, user_id, workspace_id, visibility, identifier)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, NULLIF($6, ''))`,
		id, "Project "+id, userID, workspaceID, visibility, identifier)
}

func insertTaskProjectMember(t *testing.T, projectID, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO project_members (project_id, workspace_id, user_id, role)
		VALUES ($1, $2, $3, $4)`,
		projectID, workspaceID, userID, role)
}

func insertTaskDocument(t *testing.T, id, workspaceID, userID, visibility string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO documents (
			id, file_type, total_char_count, total_line_count, source_type,
			source, user_id, workspace_id, visibility
		) VALUES ($1, 'markdown', 0, 0, 'agent', 'agent', $2, NULLIF($3, ''), $4)`,
		id, userID, workspaceID, visibility)
}

func insertTaskTopic(t *testing.T, id, workspaceID, userID, visibility string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO topics (id, user_id, workspace_id, visibility)
		VALUES ($1, $2, NULLIF($3, ''), $4)`,
		id, userID, workspaceID, visibility)
}

