package api_test

import (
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

type projectOpsTestServer struct {
	url       string
	review    workspacev1connect.ProjectReviewServiceClient
	site      workspacev1connect.ProjectSiteServiceClient
	agent     workspacev1connect.ProjectAgentServiceClient
	chatGroup workspacev1connect.ProjectChatGroupServiceClient
}

func startProjectOpsServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) projectOpsTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewProjectOpsHandler(db).Mount(mux)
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
	return projectOpsTestServer{
		url:       server.URL,
		review:    workspacev1connect.NewProjectReviewServiceClient(httpClient, server.URL, opts...),
		site:      workspacev1connect.NewProjectSiteServiceClient(httpClient, server.URL, opts...),
		agent:     workspacev1connect.NewProjectAgentServiceClient(httpClient, server.URL, opts...),
		chatGroup: workspacev1connect.NewProjectChatGroupServiceClient(httpClient, server.URL, opts...),
	}
}

func insertProjectOpsAcceptance(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	projectID *string,
	visibility string,
	subjectType string,
	subjectID string,
) {
	t.Helper()
	execSQL(t, `
		INSERT INTO acceptances (
			id, user_id, workspace_id, project_id, visibility,
			subject_type, subject_id, status
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, 'delivered')`,
		id, userID, nullableArg(workspaceID), nullableArg(projectID),
		visibility, subjectType, subjectID,
	)
}

func insertProjectOpsAgent(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	visibility string,
	title string,
	deleted bool,
) {
	t.Helper()
	var deletedAt any
	if deleted {
		deletedAt = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	}
	execSQL(t, `
		INSERT INTO agents (
			id, user_id, workspace_id, visibility, title, name,
			deleted_at, is_deleted
		) VALUES ($1, $2, $3, $4, $5, $5, $6, $7)`,
		id, userID, nullableArg(workspaceID), visibility, title, deletedAt, deleted,
	)
}

func insertProjectOpsChatGroup(
	t *testing.T,
	id string,
	userID string,
	workspaceID *string,
	visibility string,
	title string,
	deleted bool,
) {
	t.Helper()
	var deletedAt any
	if deleted {
		deletedAt = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	}
	execSQL(t, `
		INSERT INTO chat_groups (
			id, user_id, workspace_id, visibility, title, deleted_at, is_deleted
		) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, userID, nullableArg(workspaceID), visibility, title, deletedAt, deleted,
	)
}

func insertProjectOpsProject(
	t *testing.T,
	id string,
	workspaceID *string,
	userID string,
	visibility string,
	status string,
	coordinatorAgentID *string,
) {
	t.Helper()
	execSQL(t, `
		INSERT INTO projects (
			id, slug, name, user_id, workspace_id, visibility, status,
			coordinator_agent_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, "slug-"+id, "Project "+id, userID, nullableArg(workspaceID),
		visibility, status, nullableArg(coordinatorAgentID),
	)
}

func insertProjectOpsProjectMember(
	t *testing.T,
	projectID string,
	workspaceID string,
	userID string,
	role string,
) {
	t.Helper()
	execSQL(t, `
		INSERT INTO project_members (project_id, workspace_id, user_id, role)
		VALUES ($1, $2, $3, $4)`,
		projectID, workspaceID, userID, role,
	)
}

func nullableArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}
