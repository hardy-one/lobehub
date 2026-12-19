package wiring

import (
	"database/sql"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

// NewChunkService builds the production ChunkService wiring over PostgreSQL
// and the Rust worker client, mirroring the baseline ChunkService constructor
// `(serverDB, userId, workspaceId)`.
//
// The returned service uses:
//   - ChunkFileStore and AsyncTaskStore with the caller's actor scope;
//   - app.ContentChunk configured with rules (FILE_TYPE_CHUNKING_RULES) and a
//     ContentChunkWorker backed by workerClient.ChunkDocument;
//   - the caller-provided AsyncTaskTrigger (the actual background execution /
//     River workflow is outside this task).
//
// A nil db, worker client or trigger still produces a non-nil service; calls
// surface the corresponding adapter/config error at call time.
func NewChunkService(
	db *sql.DB,
	actor app.Actor,
	rules string,
	workerClient *workerclient.Client,
	trigger app.AsyncTaskTrigger,
) *app.ChunkService {
	worker := NewContentChunkWorker(workerClient)
	return app.NewChunkService(app.ChunkServiceConfig{
		UserID:      actor.UserID,
		WorkspaceID: actor.WorkspaceID,
		Files:       NewChunkFileStore(db, actor),
		AsyncTasks:  NewAsyncTaskStore(db, actor),
		Chunker:     app.NewContentChunk(rules, worker),
		Trigger:     trigger,
	})
}
