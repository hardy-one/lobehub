package api_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	workspacev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/workspace/workspacev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/api"
	workspaceapp "github.com/hardy-one/lobehub-native/internal/domain/workspace/app"
	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type taskCommentTestServer struct {
	client workspacev1connect.TaskCommentServiceClient
}

type taskActivityTestServer struct {
	client workspacev1connect.TaskActivityServiceClient
}

func startTaskCommentServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	clock func() time.Time,
) taskCommentTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewTaskCommentHandler(db, workspaceapp.WithTaskClock(clock)).Mount(mux)
	server := startCollabHTTPServer(t, mux, actor)
	httpClient := newWorkspaceH2CClient(t)
	return taskCommentTestServer{
		client: workspacev1connect.NewTaskCommentServiceClient(httpClient, server.URL),
	}
}

func startTaskActivityServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	clock func() time.Time,
) taskActivityTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewTaskActivityHandler(db, workspaceapp.WithTaskClock(clock)).Mount(mux)
	server := startCollabHTTPServer(t, mux, actor)
	httpClient := newWorkspaceH2CClient(t)
	return taskActivityTestServer{
		client: workspacev1connect.NewTaskActivityServiceClient(httpClient, server.URL),
	}
}

func startCollabHTTPServer(
	t *testing.T,
	mux *http.ServeMux,
	actor *kernel.ActorContext,
) *httptest.Server {
	t.Helper()
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	return server
}

func apiAdvancingClock(start time.Time) func() time.Time {
	current := start
	return func() time.Time {
		current = current.Add(time.Second)
		return current
	}
}

func insertTaskCollabAgent(t *testing.T, id, workspaceID, userID, visibility string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO agents (id, user_id, workspace_id, visibility)
		VALUES ($1, $2, NULLIF($3, ''), $4)`,
		id, userID, workspaceID, visibility)
}

func insertTaskCollabBrief(t *testing.T, id, workspaceID, userID string) {
	t.Helper()
	execSQL(t, `
		INSERT INTO briefs (id, user_id, workspace_id, type, title, summary)
		VALUES ($1, $2, NULLIF($3, ''), 'result', 'Brief', 'Summary')`,
		id, userID, workspaceID)
}

func mustCreateCollabAPITask(
	t *testing.T,
	tasks *store.TaskStore,
	input store.CreateTaskInput,
) *store.TaskRecord {
	t.Helper()
	rec, err := tasks.Create(t.Context(), input)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	return rec
}

type taskCollabAPIFixtures struct {
	workspaceID         string
	otherWorkspaceID    string
	ownerID             string
	memberID            string
	member2ID           string
	viewerID            string
	pviewerID           string
	outsiderID          string
	owner2ID            string
	publicProjectID     string
	privateProjectID    string
	publicTaskID        string
	otherPublicTaskID   string
	privateTaskID       string
	hiddenProjectTaskID string
	demoteTaskID        string
	publicAgentID       string
	privateAgentID      string
	otherAgentID        string
	publicTopicID       string
	privateTopicID      string
	otherTopicID        string
	memberBriefID       string
	ownerBriefID        string
	clock               func() time.Time
}

func seedTaskCollabAPIFixtures(t *testing.T) taskCollabAPIFixtures {
	t.Helper()
	resetTaskDatabase(t)
	fixture := taskCollabAPIFixtures{
		workspaceID:      "ws_collab_a",
		otherWorkspaceID: "ws_collab_b",
		ownerID:          "collab_owner",
		memberID:         "collab_member",
		member2ID:        "collab_member2",
		viewerID:         "collab_viewer",
		pviewerID:        "collab_pviewer",
		outsiderID:       "collab_outsider",
		owner2ID:         "collab_owner2",
		publicProjectID:  "prj_collab_public",
		privateProjectID: "prj_collab_private",
		publicAgentID:    "agt_collab_api_public",
		privateAgentID:   "agt_collab_api_private",
		otherAgentID:     "agt_collab_api_other",
		publicTopicID:    "tpc_collab_api_public",
		privateTopicID:   "tpc_collab_api_private",
		otherTopicID:     "tpc_collab_api_other",
		memberBriefID:    "brf_collab_api_member",
		ownerBriefID:     "brf_collab_api_owner",
	}
	for _, userID := range []string{
		fixture.ownerID, fixture.memberID, fixture.member2ID, fixture.viewerID,
		fixture.pviewerID, fixture.outsiderID, fixture.owner2ID,
	} {
		insertUser(t, userID)
	}
	insertWorkspace(t, fixture.workspaceID, "collab-a", "Collab A", fixture.ownerID)
	insertWorkspaceMember(t, fixture.workspaceID, fixture.ownerID, "owner")
	insertWorkspaceMember(t, fixture.workspaceID, fixture.memberID, "member")
	insertWorkspaceMember(t, fixture.workspaceID, fixture.member2ID, "member")
	insertWorkspaceMember(t, fixture.workspaceID, fixture.viewerID, "viewer")
	insertWorkspaceMember(t, fixture.workspaceID, fixture.pviewerID, "member")
	insertWorkspace(t, fixture.otherWorkspaceID, "collab-b", "Collab B", fixture.owner2ID)
	insertWorkspaceMember(t, fixture.otherWorkspaceID, fixture.owner2ID, "owner")
	insertWorkspaceMember(t, fixture.otherWorkspaceID, fixture.outsiderID, "member")
	insertTaskProject(t, fixture.publicProjectID, fixture.workspaceID, fixture.ownerID, "public", "COL")
	insertTaskProject(t, fixture.privateProjectID, fixture.workspaceID, fixture.ownerID, "private", "PRICOL")
	insertTaskProjectMember(t, fixture.privateProjectID, fixture.workspaceID, fixture.pviewerID, "viewer")

	insertTaskCollabAgent(t, fixture.publicAgentID, fixture.workspaceID, fixture.ownerID, "public")
	insertTaskCollabAgent(t, fixture.privateAgentID, fixture.workspaceID, fixture.ownerID, "private")
	insertTaskCollabAgent(t, fixture.otherAgentID, fixture.otherWorkspaceID, fixture.owner2ID, "public")
	insertTaskTopic(t, fixture.publicTopicID, fixture.workspaceID, fixture.ownerID, "public")
	insertTaskTopic(t, fixture.privateTopicID, fixture.workspaceID, fixture.ownerID, "private")
	insertTaskTopic(t, fixture.otherTopicID, fixture.otherWorkspaceID, fixture.owner2ID, "public")
	insertTaskCollabBrief(t, fixture.memberBriefID, fixture.workspaceID, fixture.memberID)
	insertTaskCollabBrief(t, fixture.ownerBriefID, fixture.workspaceID, fixture.ownerID)

	fixture.clock = apiAdvancingClock(time.Date(2026, 8, 8, 9, 0, 0, 0, time.UTC))
	ownerTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: fixture.ownerID, WorkspaceID: strPtr(fixture.workspaceID), Clock: fixture.clock,
	})
	memberTasks := store.NewTaskStore(testDB, store.TaskStoreOptions{
		UserID: fixture.memberID, WorkspaceID: strPtr(fixture.workspaceID), Clock: fixture.clock,
	})
	fixture.publicTaskID = mustCreateCollabAPITask(t, ownerTasks, store.CreateTaskInput{
		Name: strPtr("Public task"), Instruction: "work", ProjectID: strPtr(fixture.publicProjectID),
	}).ID
	fixture.otherPublicTaskID = mustCreateCollabAPITask(t, ownerTasks, store.CreateTaskInput{
		Name: strPtr("Other public task"), Instruction: "work",
		ProjectID: strPtr(fixture.publicProjectID),
	}).ID
	fixture.privateTaskID = mustCreateCollabAPITask(t, memberTasks, store.CreateTaskInput{
		Name: strPtr("Private task"), Instruction: "work", Visibility: "private",
	}).ID
	fixture.hiddenProjectTaskID = mustCreateCollabAPITask(t, ownerTasks, store.CreateTaskInput{
		Name: strPtr("Hidden project task"), Instruction: "work",
		ProjectID: strPtr(fixture.privateProjectID),
	}).ID
	fixture.demoteTaskID = mustCreateCollabAPITask(t, ownerTasks, store.CreateTaskInput{
		Name: strPtr("Demote task"), Instruction: "work", Visibility: "public",
	}).ID
	return fixture
}
