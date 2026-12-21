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

type channelTestServer struct {
	url    string
	client conversationv1connect.ChannelServiceClient
	h2c    *http.Client
}

func startChannelServer(t *testing.T, db *sql.DB, actor *kernel.ActorContext, opts ...connect.ClientOption) channelTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewChannelHandler(db).Mount(mux)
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
	client := conversationv1connect.NewChannelServiceClient(httpClient, server.URL, opts...)
	return channelTestServer{url: server.URL, client: client, h2c: httpClient}
}

func startChannelServerForUser(t *testing.T, db *sql.DB, userID, workspaceID string, opts ...connect.ClientOption) conversationv1connect.ChannelServiceClient {
	t.Helper()
	return startChannelServer(t, db, testActor(t, userID, workspaceID), opts...).client
}

func channelTestContext(t *testing.T) context.Context {
	return topicTestContext(t)
}

func createChannelForTest(
	t *testing.T,
	client conversationv1connect.ChannelServiceClient,
	input *conversationv1.ChannelCreateInput,
) *conversationv1.Channel {
	t.Helper()
	resp, err := client.CreateChannel(channelTestContext(t), connect.NewRequest(&conversationv1.CreateChannelRequest{Input: input}))
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	if resp.Msg.Channel == nil {
		t.Fatal("CreateChannel returned nil channel")
	}
	return resp.Msg.Channel
}
