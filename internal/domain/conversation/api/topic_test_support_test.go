package api_test

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation"
	conversationv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/conversation/conversationv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/conversation/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type topicTestServer struct {
	url    string
	client conversationv1connect.ConversationServiceClient
	h2c    *http.Client
}

func newTopicH2CClient(t *testing.T) *http.Client {
	t.Helper()
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

func startTopicServer(t *testing.T, db *sql.DB, actor *kernel.ActorContext, opts ...connect.ClientOption) topicTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewTopicHandler(db).Mount(mux)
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
	client := conversationv1connect.NewConversationServiceClient(httpClient, server.URL, opts...)
	return topicTestServer{url: server.URL, client: client, h2c: httpClient}
}

func topicTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func testActor(t *testing.T, userID, workspaceID string) *kernel.ActorContext {
	t.Helper()
	principal, err := kernel.NewBrowserSessionPrincipal(userID, workspaceID)
	if err != nil {
		t.Fatalf("NewBrowserSessionPrincipal: %v", err)
	}
	actor, err := kernel.NewActorContext(principal)
	if err != nil {
		t.Fatalf("NewActorContext: %v", err)
	}
	return actor
}

func requireCode(t *testing.T, err error, want connect.Code) *connect.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Connect error %s, got nil", want)
	}
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		t.Fatalf("expected *connect.Error, got %T: %v", err, err)
	}
	if connectErr.Code() != want {
		t.Fatalf("code = %s, want %s (message: %q)", connectErr.Code(), want, connectErr.Message())
	}
	return connectErr
}

func requireGenericInternal(t *testing.T, err error) {
	t.Helper()
	connectErr := requireCode(t, err, connect.CodeInternal)
	if connectErr.Message() != "internal error" {
		t.Fatalf("internal message = %q, want generic message", connectErr.Message())
	}
}

func strPtr(value string) *string     { return &value }
func boolPtr(value bool) *bool        { return &value }
func floatPtr(value float64) *float64 { return &value }
func int64Ptr(value int64) *int64     { return &value }
func int32Ptr(value int32) *int32     { return &value }

func mustStruct(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	converted, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return converted
}

func mustValue(t *testing.T, value any) *structpb.Value {
	t.Helper()
	converted, err := structpb.NewValue(value)
	if err != nil {
		t.Fatalf("structpb.NewValue: %v", err)
	}
	return converted
}

func topicStatusPtr(value conversationv1.TopicStatus) *conversationv1.TopicStatus {
	return &value
}

func topicVisibilityPtr(value conversationv1.TopicVisibility) *conversationv1.TopicVisibility {
	return &value
}

func topicSortByPtr(value conversationv1.TopicQuerySortBy) *conversationv1.TopicQuerySortBy {
	return &value
}

func protoTime(value time.Time) *timestamppb.Timestamp {
	return timestamppb.New(value)
}

func createTopicForTest(t *testing.T, client conversationv1connect.ConversationServiceClient, input *conversationv1.TopicCreateInput) *conversationv1.Topic {
	t.Helper()
	resp, err := client.CreateTopic(topicTestContext(t), connect.NewRequest(&conversationv1.CreateTopicRequest{Input: input}))
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}
	if resp.Msg.Topic == nil {
		t.Fatal("CreateTopic returned nil topic")
	}
	return resp.Msg.Topic
}
