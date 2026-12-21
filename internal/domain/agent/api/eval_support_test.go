package api_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
	"google.golang.org/protobuf/types/known/structpb"

	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type evalAPIServer struct {
	client agentv1connect.AgentEvalServiceClient
}

func startAgentEvalAPIServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...api.HandlerOption,
) evalAPIServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewAgentEvalHandler(db, opts...).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newTestH2CClient(t)
	return evalAPIServer{
		client: agentv1connect.NewAgentEvalServiceClient(httpClient, server.URL),
	}
}

func insertEvalAPIThread(t *testing.T, id, topicID, userID string, workspaceID *string) {
	t.Helper()
	execSQL(t, `INSERT INTO threads (id, type, topic_id, user_id, workspace_id)
		VALUES ($1, 'subagent', $2, $3, $4)`,
		id, topicID, userID, workspaceID)
}

func evalFloat64Slice(value float64, size int) []float64 {
	values := make([]float64, size)
	values[0] = value
	return values
}

func evalValueMap(t *testing.T, value *structpb.Value) map[string]any {
	t.Helper()
	if value == nil {
		t.Fatalf("expected JSON object value, got nil")
	}
	object, ok := value.AsInterface().(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object value, got %#v", value.AsInterface())
	}
	return object
}
