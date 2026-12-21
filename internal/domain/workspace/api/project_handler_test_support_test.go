package api_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type projectTestServer struct {
	url       string
	project   workspacev1connect.ProjectServiceClient
	directory workspacev1connect.ProjectWorkingDirectoryServiceClient
	h2c       *http.Client
}

func startProjectServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) projectTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewProjectHandler(db).Mount(mux)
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
	return projectTestServer{
		url:       server.URL,
		project:   workspacev1connect.NewProjectServiceClient(httpClient, server.URL, opts...),
		directory: workspacev1connect.NewProjectWorkingDirectoryServiceClient(httpClient, server.URL, opts...),
		h2c:       httpClient,
	}
}

func projectTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func insertProjectAgent(t *testing.T, id, userID, workspaceID, visibility string) {
	t.Helper()
	var ws any
	if workspaceID != "" {
		ws = workspaceID
	}
	execSQL(t, `INSERT INTO agents (id, user_id, workspace_id, visibility) VALUES ($1, $2, $3, $4)`,
		id, userID, ws, visibility)
}

func insertProjectDevice(t *testing.T, id, userID, workspaceID, visibility string) {
	t.Helper()
	var ws any
	if workspaceID != "" {
		ws = workspaceID
	}
	execSQL(t, `
		INSERT INTO devices (id, user_id, device_id, identity_source, workspace_id, visibility)
		VALUES ($1::uuid, $2, $3, 'test', $4, $5)`,
		id, userID, "dev-"+id[:8], ws, visibility)
}

func insertProjectEnvironment(t *testing.T, id, userID, workspaceID, projectID, visibility string) {
	t.Helper()
	var ws, project any
	if workspaceID != "" {
		ws = workspaceID
	}
	if projectID != "" {
		project = projectID
	}
	execSQL(t, `
		INSERT INTO environments (id, user_id, workspace_id, project_id, name, configuration, visibility)
		VALUES ($1::uuid, $2, $3, $4, $5, '{}'::jsonb, $6)`,
		id, userID, ws, project, "env-"+id[:8], visibility)
}

func insertProjectInstance(t *testing.T, id, environmentID, deviceID, workingDirectory string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO environment_instances (
			id, environment_id, name, kind, device_id, working_directory, configuration_snapshot
		) VALUES ($1::uuid, $2::uuid, $3, 'device', $4::uuid, $5, '{}'::jsonb)`,
		id, environmentID, "instance-"+id[:8], deviceID, workingDirectory)
}

func insertProjectRow(
	t *testing.T,
	id, slug, name, userID, workspaceID, visibility, status string,
) {
	t.Helper()
	var ws any
	if workspaceID != "" {
		ws = workspaceID
	}
	execSQL(t, `
		INSERT INTO projects (id, slug, name, user_id, workspace_id, visibility, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, slug, name, userID, ws, visibility, status)
}

func insertCompletedProjectRow(t *testing.T, id, slug, name, userID, workspaceID string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO projects (
			id, slug, name, user_id, workspace_id, visibility, status,
			completed_review_id, completed_at, started_at
		) VALUES ($1, $2, $3, $4, $5, 'public', 'completed',
			'aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', $6, $6)`,
		id, slug, name, userID, workspaceID, time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC))
}

func boolPtr(value bool) *bool    { return &value }
func int32Ptr(value int32) *int32 { return &value }
