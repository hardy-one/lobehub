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

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type channelOpsTestServer struct {
	url    string
	client conversationv1connect.ChannelOpsServiceClient
	h2c    *http.Client
}

func startChannelOpsServer(t *testing.T, db *sql.DB, actor *kernel.ActorContext, opts ...connect.ClientOption) channelOpsTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewChannelOpsHandler(db).Mount(mux)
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
	client := conversationv1connect.NewChannelOpsServiceClient(httpClient, server.URL, opts...)
	return channelOpsTestServer{url: server.URL, client: client, h2c: httpClient}
}

func startChannelOpsServerForUser(t *testing.T, db *sql.DB, userID, workspaceID string, opts ...connect.ClientOption) conversationv1connect.ChannelOpsServiceClient {
	t.Helper()
	return startChannelOpsServer(t, db, testActor(t, userID, workspaceID), opts...).client
}

func insertAPIOpsFile(t *testing.T, id, userID string, workspaceID *string, name string) {
	t.Helper()
	var ws any
	if workspaceID != nil {
		ws = *workspaceID
	}
	execSQL(t, `INSERT INTO files (id, user_id, workspace_id, file_type, name, size, url, metadata)
		VALUES ($1, $2, $3, 'application/pdf', $4, 2048, $5, $6::jsonb)`,
		id, userID, ws, name, "https://files.example.test/"+id,
		`{"pages":4,"source":"api"}`)
}

func addAPIOpsUserMember(t *testing.T, client conversationv1connect.ChannelServiceClient, channelID, userID string, role conversationv1.ChannelMemberRole) *conversationv1.ChannelMember {
	t.Helper()
	roleValue := role
	resp, err := client.AddChannelMember(channelTestContext(t), connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: channelID,
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_USER,
		UserId:    strPtr(userID),
		Role:      &roleValue,
	}))
	if err != nil {
		t.Fatalf("AddChannelMember user %s: %v", userID, err)
	}
	return resp.Msg.GetMember()
}

func addAPIOpsAgentMember(t *testing.T, client conversationv1connect.ChannelServiceClient, channelID, agentID, name string) *conversationv1.ChannelMember {
	t.Helper()
	resp, err := client.AddChannelMember(channelTestContext(t), connect.NewRequest(&conversationv1.AddChannelMemberRequest{
		ChannelId: channelID,
		ActorType: conversationv1.ChannelMemberActorType_CHANNEL_MEMBER_ACTOR_TYPE_AGENT,
		AgentId:   strPtr(agentID),
		Name:      strPtr(name),
		Config:    mustStruct(t, map[string]any{"deviceId": "dev_default"}),
	}))
	if err != nil {
		t.Fatalf("AddChannelMember agent %s: %v", agentID, err)
	}
	return resp.Msg.GetMember()
}

func channelOpsTestContext(t *testing.T) context.Context {
	return channelTestContext(t)
}
