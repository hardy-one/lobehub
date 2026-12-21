package app

import "github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"

// AsyncTaskStatus mirrors AsyncTaskStatus in packages/types/src/asyncTask.ts.
type AsyncTaskStatus string

const (
	AsyncTaskStatusError      AsyncTaskStatus = "error"
	AsyncTaskStatusPending    AsyncTaskStatus = "pending"
	AsyncTaskStatusProcessing AsyncTaskStatus = "processing"
	AsyncTaskStatusSuccess    AsyncTaskStatus = "success"
)

// AsyncTaskType mirrors AsyncTaskType in packages/types/src/asyncTask.ts. The
// full enum is kept so future ports can reuse the exported contract.
type AsyncTaskType string

const (
	AsyncTaskTypeChunking                 AsyncTaskType = "chunk"
	AsyncTaskTypeDataExport               AsyncTaskType = "data_export"
	AsyncTaskTypeEmbedding                AsyncTaskType = "embedding"
	AsyncTaskTypeImageGeneration          AsyncTaskType = "image_generation"
	AsyncTaskTypeLinearIssueSync          AsyncTaskType = "linear_issue_sync"
	AsyncTaskTypeMusicGeneration          AsyncTaskType = "music_generation"
	AsyncTaskTypeUserMemoryExtractionHour AsyncTaskType = "user_memory_extraction:hourly"
	AsyncTaskTypeUserMemoryExtractionChat AsyncTaskType = "user_memory_extraction:chat_topic"
	AsyncTaskTypeVideoGeneration          AsyncTaskType = "video_generation"
)

// AsyncTaskErrorType mirrors AsyncTaskErrorType in
// packages/types/src/asyncTask.ts.
type AsyncTaskErrorType string

const (
	AsyncTaskErrorTypeEmbeddingError            AsyncTaskErrorType = "EmbeddingError"
	AsyncTaskErrorTypeEmbeddingQuotaExceeded    AsyncTaskErrorType = "EmbeddingQuotaExceeded"
	AsyncTaskErrorTypeFileTooLargeToParse       AsyncTaskErrorType = "FileTooLargeToParse"
	AsyncTaskErrorTypeFreePlanLimit             AsyncTaskErrorType = "FreePlanLimit"
	AsyncTaskErrorTypeInvalidProviderAPIKey     AsyncTaskErrorType = "InvalidProviderAPIKey"
	AsyncTaskErrorTypeModelAccessRestricted     AsyncTaskErrorType = "ModelAccessRestricted"
	AsyncTaskErrorTypeModelNotFound             AsyncTaskErrorType = "ModelNotFound"
	AsyncTaskErrorTypeNoChunkError              AsyncTaskErrorType = "NoChunkError"
	AsyncTaskErrorTypeProviderContentModeration AsyncTaskErrorType = "ProviderContentModeration"
	AsyncTaskErrorTypeServerError               AsyncTaskErrorType = "ServerError"
	AsyncTaskErrorTypeSubscriptionPlanLimit     AsyncTaskErrorType = "SubscriptionPlanLimit"
	AsyncTaskErrorTypeTaskCancelled             AsyncTaskErrorType = "TaskCancelled"
	AsyncTaskErrorTypeTaskTriggerError          AsyncTaskErrorType = "TaskTriggerError"
	AsyncTaskErrorTypeTimeout                   AsyncTaskErrorType = "TaskTimeout"
	AsyncTaskErrorTypeWorkspaceFrozenByAdmin    AsyncTaskErrorType = "WorkspaceFrozenByAdmin"
	AsyncTaskErrorTypeWorkspaceFrozenByRisk     AsyncTaskErrorType = "WorkspaceFrozenByRiskControl"
	AsyncTaskErrorTypeWorkspaceModelRestricted  AsyncTaskErrorType = "WorkspaceModelRestricted"
)

// AsyncTaskErrorBody mirrors AsyncTaskErrorBody in
// packages/types/src/asyncTask.ts (the detail field used by AsyncTaskError).
type AsyncTaskErrorBody struct {
	Detail string `json:"detail"`
}

// AsyncTaskError mirrors the AsyncTaskError class in
// packages/types/src/asyncTask.ts: `{ name, body: { detail } }`.
type AsyncTaskError struct {
	Name string             `json:"name"`
	Body AsyncTaskErrorBody `json:"body"`
}

// NewAsyncTaskError builds an AsyncTaskError with the baseline constructor
// `new AsyncTaskError(name, message)`.
func NewAsyncTaskError(errorType AsyncTaskErrorType, message string) *AsyncTaskError {
	return &AsyncTaskError{
		Name: string(errorType),
		Body: AsyncTaskErrorBody{Detail: message},
	}
}

// AsyncTaskRecord is the projection ChunkService reads from
// AsyncTaskModel.findById (id/status/error).
type AsyncTaskRecord struct {
	ID     string
	Status AsyncTaskStatus
	Type   AsyncTaskType
	Error  *AsyncTaskError
}

// AsyncTaskCreateParams mirrors AsyncTaskModel.create's
// Pick<NewAsyncTaskItem, 'type' | 'status' | 'metadata' | 'parentId'>.
type AsyncTaskCreateParams struct {
	Status   AsyncTaskStatus
	Type     AsyncTaskType
	Metadata map[string]any
	ParentID *string
}

// AsyncTaskUpdateParams mirrors the Partial<AsyncTaskSelectItem> update passed
// to AsyncTaskModel.update. Nil fields are not written; Error non-nil sets the
// jsonb error column, non-nil Metadata replaces the jsonb metadata object and
// non-nil Duration writes the duration column (milliseconds).
type AsyncTaskUpdateParams struct {
	Status   *AsyncTaskStatus
	Error    *AsyncTaskError
	Metadata map[string]any
	Duration *int
}

// ChunkFileRecord is the projection ChunkService reads from
// FileModel.findById: id, name, size and the chunk/embedding task ids.
// SQL NULL task ids are represented as "".
type ChunkFileRecord struct {
	ID              string
	Name            string
	Size            int64
	ChunkTaskID     string
	EmbeddingTaskID string
}

// ChunkFileUpdate mirrors the FileModel.update payloads ChunkService writes:
// `{ embeddingTaskId }` or `{ chunkTaskId }`. Non-nil fields are written.
type ChunkFileUpdate struct {
	ChunkTaskID     *string
	EmbeddingTaskID *string
}

// ChunkContentParams mirrors ChunkContentParams in
// apps/server/src/modules/ContentChunk/index.ts. Mode is kept for parity
// though the baseline ContentChunk does not read it.
type ChunkContentParams struct {
	Content  []byte
	Filename string
	FileType string
	Mode     string
}

// EmbeddingChunksTriggerParams mirrors the async caller invocation
// `file.embeddingChunks({ fileId, taskId, workspaceId })`. UserID carries the
// createAsyncCaller({ userId }) identity; WorkspaceID is "" when absent.
type EmbeddingChunksTriggerParams struct {
	UserID      string
	FileID      string
	TaskID      string
	WorkspaceID string
}

// ParseFileToChunksTriggerParams mirrors the async caller invocation
// `file.parseFileToChunks({ fileId, taskId, workspaceId })`.
type ParseFileToChunksTriggerParams struct {
	UserID      string
	FileID      string
	TaskID      string
	WorkspaceID string
}

// ChunkServiceConfig is the injected dependency set of ChunkService,
// equivalent to the baseline constructor `(serverDB, userId, workspaceId)`.
// Ports are expected to be bound to the caller's user/workspace scope in the
// same way FileModel/AsyncTaskModel are constructed with userId/workspaceId.
type ChunkServiceConfig struct {
	UserID      string
	WorkspaceID string
	Files       ChunkFileStore
	AsyncTasks  AsyncTaskStore
	Chunker     ContentChunker
	Trigger     AsyncTaskTrigger
}

// TaskTriggerErrorMessage is the baseline TaskTriggerError detail shared by
// both ChunkService trigger failure paths.
const TaskTriggerErrorMessage = "trigger chunk embedding async task error. Please make sure the APP_URL is available from your server. You can check the proxy config or WAF blocking"

// Core aliases keep the exported chunk content result easy to consume from
// callers of this package without a second import for the common case.
type ChunkResult = core.ChunkResult
type NewChunkItem = core.NewChunkItem
