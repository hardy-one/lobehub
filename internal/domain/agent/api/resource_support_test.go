package api_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	agentv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/agent/agentv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/api"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

type resourceTestServer struct {
	documents agentv1connect.AgentDocumentServiceClient
	shares    agentv1connect.AgentShareServiceClient
	labels    agentv1connect.AgentLabelServiceClient
}

func startResourceServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...api.HandlerOption,
) resourceTestServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewDocumentHandler(db, opts...).Mount(mux)
	api.NewShareHandler(db, opts...).Mount(mux)
	api.NewLabelHandler(db, opts...).Mount(mux)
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
	return resourceTestServer{
		documents: agentv1connect.NewAgentDocumentServiceClient(httpClient, server.URL),
		shares:    agentv1connect.NewAgentShareServiceClient(httpClient, server.URL),
		labels:    agentv1connect.NewAgentLabelServiceClient(httpClient, server.URL),
	}
}

func insertRawDocumentAPI(t *testing.T, id, userID string, workspaceID *string, visibility, sourceType string) {
	t.Helper()
	execSQL(t, `INSERT INTO documents (
		id, title, content, file_type, filename, total_char_count, total_line_count,
		source_type, source, user_id, workspace_id, visibility, created_at, updated_at, accessed_at
	) VALUES ($1, $2, $3, 'article', $4, 4, 1, $5, $6, $7, $8, $9, now(), now(), now())`,
		id, "Existing "+id, "body", id+".html", sourceType, "https://example.com/"+id, userID, workspaceID, visibility)
}

func countRowsAPI(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := pgtest.DB.QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count query: %v\nquery: %s", err, query)
	}
	return count
}
