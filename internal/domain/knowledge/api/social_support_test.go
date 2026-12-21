package api_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	knowledgev1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/knowledge/knowledgev1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/api"
	"github.com/hardy-one/lobehub-native/internal/kernel"
	"google.golang.org/protobuf/types/known/structpb"
)

type socialServer struct {
	comments   knowledgev1connect.DocumentCommentServiceClient
	likes      knowledgev1connect.DocumentLikeServiceClient
	docShares  knowledgev1connect.DocumentShareServiceClient
	fileShares knowledgev1connect.FileShareServiceClient
}

func startSocialServer(
	t *testing.T,
	db *sql.DB,
	actor *kernel.ActorContext,
	opts ...api.SocialOption,
) socialServer {
	t.Helper()
	mux := http.NewServeMux()
	api.NewDocumentCommentHandler(db, opts...).Mount(mux)
	api.NewDocumentLikeHandler(db, opts...).Mount(mux)
	api.NewDocumentShareHandler(db, opts...).Mount(mux)
	api.NewFileShareHandler(db, opts...).Mount(mux)
	var root http.Handler = mux
	if actor != nil {
		root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := kernel.WithActorContext(r.Context(), actor)
			mux.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	server := httptest.NewServer(h2c.NewHandler(root, &http2.Server{}))
	t.Cleanup(server.Close)
	httpClient := newH2CClient(t)
	return socialServer{
		comments:   knowledgev1connect.NewDocumentCommentServiceClient(httpClient, server.URL),
		likes:      knowledgev1connect.NewDocumentLikeServiceClient(httpClient, server.URL),
		docShares:  knowledgev1connect.NewDocumentShareServiceClient(httpClient, server.URL),
		fileShares: knowledgev1connect.NewFileShareServiceClient(httpClient, server.URL),
	}
}

func resetSocialDB(t *testing.T) {
	t.Helper()
	execSQL(t, `TRUNCATE TABLE
		document_comment_mentions,
		document_comments,
		document_likes,
		document_shares,
		file_shares,
		resource_permissions,
		knowledge_base_files,
		documents,
		files,
		knowledge_bases,
		workspace_members,
		workspaces,
		users
		RESTART IDENTITY CASCADE`)
}

func socialInsertUser(t *testing.T, id, username, fullName, avatar string) {
	t.Helper()
	execSQL(t, `INSERT INTO users (id, username, full_name, avatar) VALUES ($1, $2, $3, $4)`,
		id, username, fullName, avatar)
}

func socialInsertMember(t *testing.T, workspaceID, userID, role string) {
	t.Helper()
	execSQL(t, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, $3)`,
		workspaceID, userID, role)
}

func socialInsertFile(
	t *testing.T,
	id, ownerID, workspaceID, visibility, fileType, name string,
	size int,
	metadata any,
	deleted bool,
) {
	t.Helper()
	var ws sql.NullString
	if workspaceID != "" {
		ws = sql.NullString{String: workspaceID, Valid: true}
	}
	var isDeleted sql.NullBool
	var deletedAt sql.NullTime
	if deleted {
		isDeleted = sql.NullBool{Bool: true, Valid: true}
		now := time.Now().UTC()
		deletedAt = sql.NullTime{Time: now, Valid: true}
	}
	execSQL(t, `INSERT INTO files
		(id, user_id, workspace_id, visibility, file_type, name, size, url, metadata, is_deleted, deleted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11)`,
		id, ownerID, ws, visibility, fileType, name, size, "files/"+id, docJSONB(t, metadata), isDeleted, deletedAt)
}

func socialValue(t *testing.T, value any) *structpb.Value {
	t.Helper()
	mapped, err := structpb.NewValue(value)
	if err != nil {
		t.Fatalf("structpb.NewValue: %v", err)
	}
	return mapped
}

func socialStruct(t *testing.T, value map[string]any) *structpb.Struct {
	t.Helper()
	mapped, err := structpb.NewStruct(value)
	if err != nil {
		t.Fatalf("structpb.NewStruct: %v", err)
	}
	return mapped
}

func socialEditorWithMentions(ids ...string) map[string]any {
	children := make([]any, 0, len(ids))
	for _, id := range ids {
		children = append(children, map[string]any{
			"type":     "mention",
			"metadata": map[string]any{"type": "member", "id": id},
		})
	}
	return map[string]any{
		"root": map[string]any{"type": "root", "children": children},
	}
}
