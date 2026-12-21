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

type workTestServer struct {
	url    string
	client workspacev1connect.WorkServiceClient
}

func startWorkServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...connect.ClientOption,
) workTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewWorkHandler(db).Mount(mux)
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
	client := workspacev1connect.NewWorkServiceClient(httpClient, server.URL, opts...)
	return workTestServer{url: server.URL, client: client}
}

func insertWorkProject(t *testing.T, id, workspaceID, userID, visibility string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO projects (id, name, user_id, workspace_id, visibility)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5)`,
		id, "Project "+id, userID, workspaceID, visibility)
}

func insertWorkProjectMember(t *testing.T, projectID, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO project_members (project_id, workspace_id, user_id, role)
		VALUES ($1, $2, $3, $4)`,
		projectID, workspaceID, userID, role)
}

func insertWorkKnowledgeBase(
	t *testing.T,
	id, workspaceID, userID, visibility string,
	kbType *string,
	trashed bool,
) {
	t.Helper()
	execSQL(t, `
		INSERT INTO knowledge_bases (
			id, name, user_id, workspace_id, visibility, type, is_deleted
		) VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, $7)`,
		id, "KB "+id, userID, workspaceID, visibility, strPtrOrNil(kbType), trashed)
}

func insertWorkTopic(t *testing.T, id, workspaceID, userID string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO topics (id, user_id, workspace_id, visibility)
		VALUES ($1, $2, NULLIF($3, ''), 'public')`,
		id, userID, workspaceID)
}

func strPtrOrNil(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}
