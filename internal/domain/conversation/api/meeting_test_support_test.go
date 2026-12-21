package api_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type meetingTestServer struct {
	url    string
	client conversationv1connect.MeetingServiceClient
	h2c    *http.Client
}

func startMeetingServer(t *testing.T, db *sql.DB, actor *kernel.ActorContext, opts ...connect.ClientOption) meetingTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewMeetingHandler(db).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTopicH2CClient(t)
	client := conversationv1connect.NewMeetingServiceClient(httpClient, server.URL, opts...)
	return meetingTestServer{url: server.URL, client: client, h2c: httpClient}
}

func startMeetingServerForUser(
	t *testing.T, db *sql.DB, userID, workspaceID string, opts ...connect.ClientOption,
) conversationv1connect.MeetingServiceClient {
	t.Helper()
	return startMeetingServer(t, db, testActor(t, userID, workspaceID), opts...).client
}

func meetingTestContext(t *testing.T) context.Context {
	return topicTestContext(t)
}

func insertMeetingAPIMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func insertMeetingAPIFile(t *testing.T, id, userID string, workspaceID *string, fileType string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url)
		VALUES ($1, $2, $3, $4, 'recording.webm', 2048, $5)`,
		id, userID, ws, fileType, "meetings/"+id+".webm")
}
