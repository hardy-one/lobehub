package wiring

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/platform/storage"
	"github.com/hardy-one/lobehub-native/internal/platform/workerclient"
)

const (
	ingestTaskUpdateTimeout = 5 * time.Second

	// IngestNoChunkErrorMessage mirrors the NoChunkError detail in
	// apps/server/src/routers/async/file.ts.
	IngestNoChunkErrorMessage = "No chunk found in this file. it may due to current chunking method can not parse file accurately"
	// IngestInlineDocumentMessage mirrors the inline custom/document skip detail
	// in apps/server/src/routers/async/file.ts.
	IngestInlineDocumentMessage = "Inline documents (custom/document) do not require chunking; content is searched via BM25."
	// IngestMissingContentMessage mirrors the NoSuchKey failure detail in
	// apps/server/src/routers/async/file.ts.
	IngestMissingContentMessage = "File content unavailable in storage. Verify storage access or re-upload."
)

var (
	// ErrIngestActorRequired reports a missing actor on an ingest call.
	ErrIngestActorRequired = errors.New("knowledge/wiring: ingest actor is required")
	// ErrIngestEmbeddingTriggerUnavailable reports that the ingest service does
	// not execute embedding triggers (auto-embedding is outside this wiring).
	ErrIngestEmbeddingTriggerUnavailable = errors.New(
		"knowledge/wiring: embedding trigger is not configured for ingest",
	)
)

// FileContentReader supplies the bytes of a settled file to the parse-to-chunks
// pipeline, replacing FileService.getFileByteArray. Implementations own
// object-storage access and may return storage.ErrObjectNotFound.
type FileContentReader interface {
	ReadFileContent(ctx context.Context, file *store.FileRecord) ([]byte, error)
}

// FileContentReaderFunc adapts a function to FileContentReader.
type FileContentReaderFunc func(
	ctx context.Context,
	file *store.FileRecord,
) ([]byte, error)

// ReadFileContent implements FileContentReader.
func (f FileContentReaderFunc) ReadFileContent(
	ctx context.Context,
	file *store.FileRecord,
) ([]byte, error) {
	if f == nil {
		return nil, errors.New("knowledge/wiring: file content reader is nil")
	}
	return f(ctx, file)
}

// DocumentContentParser replaces DocumentService.parseFile's ParseDocument
// worker call: it parses a file into the document body stored on documents.
type DocumentContentParser interface {
	ParseFileContent(
		ctx context.Context,
		filename string,
		content []byte,
	) (core.ParsedFileDocument, error)
}

// DocumentContentParserFunc adapts a function to DocumentContentParser.
type DocumentContentParserFunc func(
	ctx context.Context,
	filename string,
	content []byte,
) (core.ParsedFileDocument, error)

// ParseFileContent implements DocumentContentParser.
func (f DocumentContentParserFunc) ParseFileContent(
	ctx context.Context,
	filename string,
	content []byte,
) (core.ParsedFileDocument, error) {
	if f == nil {
		return core.ParsedFileDocument{}, errors.New(
			"knowledge/wiring: document content parser is nil",
		)
	}
	return f(ctx, filename, content)
}

type knowledgeIngestConfig struct {
	chunkWorker    app.ContentChunkWorker
	documentParser DocumentContentParser
	fileReader     FileContentReader
	chunkingRules  string
	now            func() time.Time

	embedding             app.SearchEmbeddingGenerator
	autoEmbedding         *bool
	embeddingWriter       app.ChunkEmbeddingWriter
	embeddingBatchSize    int
	embeddingConcurrency  int
	userSettings          app.UserSettingsReader
	deploymentFilesConfig app.DeploymentFilesConfigReader
}

// KnowledgeIngestOption customizes KnowledgeIngestService.
type KnowledgeIngestOption func(*knowledgeIngestConfig)

// WithIngestChunkWorker injects the chunk worker used by ContentChunk.
func WithIngestChunkWorker(worker app.ContentChunkWorker) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if worker != nil {
			config.chunkWorker = worker
		}
	}
}

// WithIngestWorkerClient builds ContentChunkWorker over client. A nil client
// keeps the chunk pipeline unconfigured.
func WithIngestWorkerClient(client *workerclient.Client) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if client != nil {
			config.chunkWorker = NewContentChunkWorker(client)
		}
	}
}

// WithIngestDocumentParser injects the optional ParseDocument worker adapter.
// Without it the file-backed document is created with its file metadata and
// no parsed body; chunking still runs.
func WithIngestDocumentParser(parser DocumentContentParser) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if parser != nil {
			config.documentParser = parser
		}
	}
}

// WithIngestFileContentReader injects the file bytes reader used before
// chunking.
func WithIngestFileContentReader(reader FileContentReader) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if reader != nil {
			config.fileReader = reader
		}
	}
}

// WithIngestChunkingRules overrides FILE_TYPE_CHUNKING_RULES for ContentChunk.
func WithIngestChunkingRules(rules string) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		config.chunkingRules = rules
	}
}

// WithIngestClock overrides the timestamp source used by stores created for
// one ingest call.
func WithIngestClock(clock func() time.Time) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if clock != nil {
			config.now = clock
		}
	}
}

// WithIngestEmbeddingGenerator injects the chunk embedding generator used
// after parse-to-chunks succeeds. Injecting a generator enables auto-embedding
// unless WithIngestAutoEmbedding(false) also disables it.
func WithIngestEmbeddingGenerator(
	generator app.SearchEmbeddingGenerator,
) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		config.embedding = generator
	}
}

// WithIngestAutoEmbedding explicitly enables or disables automatic chunk
// embedding after parse-to-chunks. With auto-embedding disabled (or without an
// injected generator) the ingest pipeline keeps the previous behavior: no
// embedding task is created and TriggerEmbeddingChunks reports
// ErrIngestEmbeddingTriggerUnavailable.
func WithIngestAutoEmbedding(enabled bool) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		value := enabled
		config.autoEmbedding = &value
	}
}

// WithIngestEmbeddingWriter injects the embedding persistence port. The
// default writes to the request-scoped store.EmbeddingStore.
func WithIngestEmbeddingWriter(writer app.ChunkEmbeddingWriter) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if writer != nil {
			config.embeddingWriter = writer
		}
	}
}

// WithIngestEmbeddingBatchSize overrides EMBEDDING_BATCH_SIZE for chunk
// embedding. Non-positive values keep the default (50).
func WithIngestEmbeddingBatchSize(size int) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if size > 0 {
			config.embeddingBatchSize = size
		}
	}
}

// WithIngestEmbeddingConcurrency overrides EMBEDDING_CONCURRENCY for chunk
// embedding. Non-positive values keep the default (10).
func WithIngestEmbeddingConcurrency(concurrency int) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if concurrency > 0 {
			config.embeddingConcurrency = concurrency
		}
	}
}

// WithIngestUserSettingsReader overrides the personal
// user_settings.system_agent reader used to resolve the file embedding model.
func WithIngestUserSettingsReader(reader app.UserSettingsReader) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if reader != nil {
			config.userSettings = reader
		}
	}
}

// WithIngestDeploymentFilesConfigReader overrides the deployment
// DEFAULT_FILES_CONFIG reader used to resolve the file embedding model.
func WithIngestDeploymentFilesConfigReader(
	reader app.DeploymentFilesConfigReader,
) KnowledgeIngestOption {
	return func(config *knowledgeIngestConfig) {
		if reader != nil {
			config.deploymentFilesConfig = reader
		}
	}
}

// KnowledgeIngestService connects settled file uploads to file-backed
// documents and the parse-to-chunks pipeline.
//
// A service is immutable after construction and safe for concurrent use. Each
// IngestUploadedFile call builds request-scoped stores from the supplied actor
// so caller/workspace scope never leaks between requests.
//
// The service creates at most one document per file through
// DocumentStore.FindOrCreateByFileID (advisory-locked by file id, matching the
// baseline parseFile cache). When a chunk worker is configured, it drives the
// existing app.ChunkService.AsyncParseFileToChunks flow and persists the
// worker's mapped chunks through ChunkStore.ReplaceByDocumentID, which writes
// chunks and the document_chunks bridge in one transaction and replaces any
// previous chunks on retry. When a SearchEmbeddingGenerator is injected (and
// auto-embedding is not disabled), a successful chunk run also executes the
// embedding task and upserts validated vectors into the embedding store.
type KnowledgeIngestService struct {
	db             *sql.DB
	chunkWorker    app.ContentChunkWorker
	documentParser DocumentContentParser
	fileReader     FileContentReader
	chunkingRules  string
	now            func() time.Time

	embedding             app.SearchEmbeddingGenerator
	autoEmbedding         *bool
	embeddingWriter       app.ChunkEmbeddingWriter
	embeddingBatchSize    int
	embeddingConcurrency  int
	userSettings          app.UserSettingsReader
	deploymentFilesConfig app.DeploymentFilesConfigReader
}

// IngestFileOptions controls one ingest call.
type IngestFileOptions struct {
	// Retry creates a new chunking async task even when files.chunk_task_id is
	// already set. The default skips existing tasks, matching the baseline
	// skipExist behavior used by repeated upload completion.
	Retry bool
}

// IngestResult summarizes the document/task state produced for a file.
// EmbeddingTaskID/EmbeddingTaskStatus are populated when auto-embedding ran;
// embedding failures are reported on that task while the chunk task remains
// successful.
type IngestResult struct {
	Document            *store.DocumentRecord
	TaskID              *string
	TaskStatus          app.AsyncTaskStatus
	EmbeddingTaskID     *string
	EmbeddingTaskStatus app.AsyncTaskStatus
	Skipped             bool
}

// NewKnowledgeIngestService builds an ingest service over db.
func NewKnowledgeIngestService(
	db *sql.DB,
	options ...KnowledgeIngestOption,
) *KnowledgeIngestService {
	config := knowledgeIngestConfig{
		now:                  time.Now,
		embeddingBatchSize:   app.DefaultEmbeddingBatchSize,
		embeddingConcurrency: app.DefaultEmbeddingConcurrency,
	}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	if config.userSettings == nil {
		config.userSettings = NewUserSettingsStore(db)
	}
	if config.deploymentFilesConfig == nil {
		config.deploymentFilesConfig = NewEnvDeploymentFilesConfigReader()
	}
	return &KnowledgeIngestService{
		db:                    db,
		chunkWorker:           config.chunkWorker,
		documentParser:        config.documentParser,
		fileReader:            config.fileReader,
		chunkingRules:         config.chunkingRules,
		now:                   config.now,
		embedding:             config.embedding,
		autoEmbedding:         config.autoEmbedding,
		embeddingWriter:       config.embeddingWriter,
		embeddingBatchSize:    config.embeddingBatchSize,
		embeddingConcurrency:  config.embeddingConcurrency,
		userSettings:          config.userSettings,
		deploymentFilesConfig: config.deploymentFilesConfig,
	}
}

// IngestUploadedFile creates or reuses the file-backed document for fileID and
// optionally runs parse-to-chunks.
//
// Files without a chunking loader are reported as Skipped and receive neither a
// document nor a task, matching ChunkService.AsyncParseFileToChunks and the
// baseline parseFile behavior for unsupported types.
func (s *KnowledgeIngestService) IngestUploadedFile(
	ctx context.Context,
	actor app.Actor,
	fileID string,
	options IngestFileOptions,
) (*IngestResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrIngestActorRequired
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, store.ErrFileNotFound
	}

	fileStore := s.fileStore(actor)
	file, err := fileStore.FindByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, store.ErrFileNotFound
	}
	if core.ChunkingLoaderType(file.Name) == "" {
		return &IngestResult{Skipped: true}, nil
	}

	document, err := s.ensureDocument(ctx, actor, file)
	if err != nil {
		return nil, err
	}
	result := &IngestResult{Document: document}
	if s.chunkWorker == nil {
		return result, nil
	}

	chunker := app.NewContentChunk(s.chunkingRules, s.chunkWorker)
	asyncTasks := NewAsyncTaskStore(s.db, actor)
	trigger := &ingestParseTrigger{
		service:    s,
		actor:      actor,
		documentID: document.ID,
		chunker:    chunker,
		chunks:     s.chunkStore(actor),
		tasks:      asyncTasks,
		files:      fileStore,
		documents:  s.documentStore(actor),
	}
	service := app.NewChunkService(app.ChunkServiceConfig{
		UserID:      actor.UserID,
		WorkspaceID: actor.WorkspaceID,
		Files:       NewChunkFileStore(s.db, actor),
		AsyncTasks:  asyncTasks,
		Chunker:     chunker,
		Trigger:     trigger,
	})
	trigger.chunkService = service

	taskID, err := service.AsyncParseFileToChunks(ctx, file.ID, !options.Retry)
	if err != nil {
		return result, err
	}
	if taskID == nil && file.ChunkTaskID != "" {
		existing := file.ChunkTaskID
		taskID = &existing
	}
	result.TaskID = taskID
	if taskID != nil {
		task, findErr := asyncTasks.FindByID(ctx, *taskID)
		if findErr != nil {
			return result, findErr
		}
		if task != nil {
			result.TaskStatus = task.Status
		}
	}
	if trigger.embeddingTaskID != nil {
		embeddingTaskID := *trigger.embeddingTaskID
		result.EmbeddingTaskID = &embeddingTaskID
		task, findErr := asyncTasks.FindByID(ctx, embeddingTaskID)
		if findErr != nil {
			return result, findErr
		}
		if task != nil {
			result.EmbeddingTaskStatus = task.Status
		}
	}
	return result, nil
}

// RetryParseFileToChunks forces a new chunking task for fileID while reusing
// the existing document and replacing any previously stored chunks.
func (s *KnowledgeIngestService) RetryParseFileToChunks(
	ctx context.Context,
	actor app.Actor,
	fileID string,
) (*IngestResult, error) {
	return s.IngestUploadedFile(ctx, actor, fileID, IngestFileOptions{Retry: true})
}

// EmbedFileChunks runs the baseline file.embeddingChunks stage for fileID: it
// creates a new embedding async task, links files.embedding_task_id and
// executes it synchronously with the configured generator. It can retry a
// failed embedding run without re-chunking; repeated runs upsert by chunk id.
// Embedding failures are recorded on the returned task (status error) while
// DB/trigger failures return an error; a canceled context propagates the
// context error. When auto-embedding is disabled it returns
// ErrIngestEmbeddingTriggerUnavailable.
func (s *KnowledgeIngestService) EmbedFileChunks(
	ctx context.Context,
	actor app.Actor,
	fileID string,
) (*string, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, store.ErrNilDB
	}
	if strings.TrimSpace(actor.UserID) == "" {
		return nil, ErrIngestActorRequired
	}
	if !s.embeddingEnabled() {
		return nil, ErrIngestEmbeddingTriggerUnavailable
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, store.ErrFileNotFound
	}
	files := s.fileStore(actor)
	file, err := files.FindByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, store.ErrFileNotFound
	}
	asyncTasks := NewAsyncTaskStore(s.db, actor)
	trigger := &ingestParseTrigger{
		service: s,
		actor:   actor,
		files:   files,
		tasks:   asyncTasks,
		chunks:  s.chunkStore(actor),
	}
	service := app.NewChunkService(app.ChunkServiceConfig{
		UserID:      actor.UserID,
		WorkspaceID: actor.WorkspaceID,
		Files:       NewChunkFileStore(s.db, actor),
		AsyncTasks:  asyncTasks,
		Trigger:     trigger,
	})
	return service.AsyncEmbeddingFileChunks(ctx, file.ID)
}

func (s *KnowledgeIngestService) fileStore(actor app.Actor) *store.FileStore {
	return store.NewFileStore(s.db, store.FileStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
	})
}

func (s *KnowledgeIngestService) documentStore(actor app.Actor) *store.DocumentStore {
	return newDocumentStore(s.db, actor, "")
}

func (s *KnowledgeIngestService) chunkStore(actor app.Actor) *store.ChunkStore {
	return store.NewChunkStore(s.db, store.ChunkStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *KnowledgeIngestService) ensureDocument(
	ctx context.Context,
	actor app.Actor,
	file *store.FileRecord,
) (*store.DocumentRecord, error) {
	fileID := file.ID
	title := ingestDocumentTitle(file)
	var parentID *string
	if trimmed := strings.TrimSpace(file.ParentID); trimmed != "" {
		parentID = &trimmed
	}
	document, _, err := s.documentStore(actor).FindOrCreateByFileID(
		ctx,
		store.CreateDocumentRecord{
			FileID:     &fileID,
			FileType:   core.CustomDocumentFileType,
			Title:      &title,
			Filename:   &title,
			ParentID:   parentID,
			Source:     file.URL,
			SourceType: "file",
			Metadata:   sanitizeDocumentMetadata(file.Metadata),
		},
	)
	if err != nil {
		return nil, err
	}
	if document == nil {
		return nil, errors.New("knowledge/wiring: ingest created no document")
	}
	return document, nil
}

func ingestDocumentTitle(file *store.FileRecord) string {
	if title, ok := file.Metadata["title"].(string); ok {
		if trimmed := strings.TrimSpace(title); trimmed != "" {
			return trimmed
		}
	}
	name := file.Name
	lower := strings.ToLower(name)
	for _, suffix := range []string{".markdown", ".docx", ".pdf", ".doc", ".md"} {
		if strings.HasSuffix(lower, suffix) {
			name = name[:len(name)-len(suffix)]
			break
		}
	}
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	return "Untitled"
}

type ingestParseTrigger struct {
	service         *KnowledgeIngestService
	actor           app.Actor
	documentID      string
	chunker         app.ContentChunker
	chunks          *store.ChunkStore
	tasks           *AsyncTaskStore
	files           *store.FileStore
	documents       *store.DocumentStore
	chunkService    *app.ChunkService
	embeddingTaskID *string
}

var _ app.AsyncTaskTrigger = (*ingestParseTrigger)(nil)

// TriggerParseFileToChunks executes the baseline parseFileToChunks flow
// synchronously: read file bytes, optionally parse the document body, run
// ContentChunk (worker-backed), persist chunks + document_chunks atomically
// through ChunkStore, and update async_tasks status/error.
//
// Worker and parse failures are recorded as async task errors and return nil
// (the async procedure was accepted; the failure state is visible). Database
// and context failures propagate. On cancellation before chunk persistence,
// the task is marked TaskCancelled/Timeout with a detached context and the
// original context error is returned to the caller.
func (t *ingestParseTrigger) TriggerParseFileToChunks(
	ctx context.Context,
	params app.ParseFileToChunksTriggerParams,
) error {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if t == nil || t.service == nil || t.service.db == nil {
		return store.ErrNilDB
	}

	file, err := t.files.FindByID(ctx, params.FileID)
	if err != nil {
		return err
	}
	if file == nil {
		return t.recordFailure(
			ctx, params.TaskID, app.AsyncTaskErrorTypeTaskTriggerError, "File not found",
		)
	}
	task, err := t.tasks.FindByID(ctx, params.TaskID)
	if err != nil {
		return err
	}
	if task == nil {
		return store.ErrAsyncTaskNotFound
	}

	status := app.AsyncTaskStatusProcessing
	if err := t.tasks.Update(ctx, params.TaskID, app.AsyncTaskUpdateParams{
		Status: &status,
	}); err != nil {
		return err
	}

	if int64(file.Size) > core.MaxFileParseSize {
		return t.recordFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeFileTooLargeToParse,
			core.FileParseSizeLimitErrorMessage,
		)
	}
	if strings.HasPrefix(file.URL, "internal://") {
		return t.recordFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeTaskTriggerError,
			IngestInlineDocumentMessage,
		)
	}

	if t.service.fileReader == nil {
		return t.recordFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeTaskTriggerError,
			"File content reader is not configured",
		)
	}
	content, err := t.service.fileReader.ReadFileContent(ctx, file)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return t.failCanceled(ctx, params.TaskID, ctxErr)
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return t.failCanceled(ctx, params.TaskID, err)
		}
		detail := "Failed to fetch file content: " + err.Error()
		if errors.Is(err, storage.ErrObjectNotFound) {
			detail = IngestMissingContentMessage
		}
		return t.recordFailure(
			ctx, params.TaskID, app.AsyncTaskErrorTypeTaskTriggerError, detail,
		)
	}
	if err := ctx.Err(); err != nil {
		return t.failCanceled(ctx, params.TaskID, err)
	}

	var taskMetadata map[string]any
	if t.service.documentParser != nil {
		parsed, parseErr := t.service.documentParser.ParseFileContent(ctx, file.Name, content)
		if parseErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return t.failCanceled(ctx, params.TaskID, ctxErr)
			}
			if errors.Is(parseErr, context.Canceled) ||
				errors.Is(parseErr, context.DeadlineExceeded) {
				return t.failCanceled(ctx, params.TaskID, parseErr)
			}
			if core.IsSharedLimitFailure(parseErr) {
				return t.recordFailure(
					ctx,
					params.TaskID,
					app.AsyncTaskErrorTypeFileTooLargeToParse,
					parseErr.Error(),
				)
			}
			// Baseline parseFileToChunks logs and continues chunking when the
			// document-view parser fails for a non-shared reason. Keep the
			// error visible on the task instead of silently dropping it.
			taskMetadata = map[string]any{"documentParseError": parseErr.Error()}
		} else {
			if err := t.updateDocument(ctx, parsed); err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return t.failCanceled(ctx, params.TaskID, ctxErr)
				}
				return t.recordFailure(
					ctx, params.TaskID, app.AsyncTaskErrorTypeServerError, err.Error(),
				)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return t.failCanceled(ctx, params.TaskID, err)
	}

	result, err := t.chunker.ChunkContent(ctx, app.ChunkContentParams{
		Content:  content,
		Filename: file.Name,
		FileType: file.FileType,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return t.failCanceled(ctx, params.TaskID, ctxErr)
		}
		return t.recordFailure(
			ctx, params.TaskID, chunkErrorType(err), err.Error(),
		)
	}
	if err := ctx.Err(); err != nil {
		return t.failCanceled(ctx, params.TaskID, err)
	}
	if len(result.Chunks) == 0 {
		return t.recordFailure(
			ctx,
			params.TaskID,
			app.AsyncTaskErrorTypeNoChunkError,
			IngestNoChunkErrorMessage,
		)
	}

	inputs := buildDocumentChunkInputs(result.Chunks)
	if _, err := t.chunks.ReplaceByDocumentID(ctx, t.documentID, inputs); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return t.failCanceled(ctx, params.TaskID, ctxErr)
		}
		return t.recordFailure(
			ctx, params.TaskID, app.AsyncTaskErrorTypeServerError, err.Error(),
		)
	}
	if err := ctx.Err(); err != nil {
		return t.failCanceled(ctx, params.TaskID, err)
	}

	success := app.AsyncTaskStatusSuccess
	update := app.AsyncTaskUpdateParams{Status: &success}
	if len(taskMetadata) > 0 {
		update.Metadata = taskMetadata
	}
	if err := t.tasks.Update(ctx, params.TaskID, update); err != nil {
		return err
	}

	// Mirror parseFileToChunks: once chunks are persisted and the chunk task is
	// successful, auto-embedding (when enabled) creates and runs the embedding
	// task. Embedding failures stay on the embedding task; caller cancellation
	// propagates to the caller.
	if t.service.embeddingEnabled() && t.chunkService != nil {
		embeddingTaskID, err := t.chunkService.AsyncEmbeddingFileChunks(ctx, params.FileID)
		if err != nil {
			return err
		}
		t.embeddingTaskID = embeddingTaskID
	}
	return nil
}

func (t *ingestParseTrigger) updateDocument(
	ctx context.Context,
	parsed core.ParsedFileDocument,
) error {
	content := parsed.Content
	update := store.DocumentUpdate{
		Content:        store.SetOptional(&content),
		TotalCharCount: store.SetOptional(parsed.TotalCharCount),
		TotalLineCount: store.SetOptional(parsed.TotalLineCount),
	}
	if parsed.Metadata != nil {
		update.Metadata = store.SetOptional(parsed.Metadata)
	}
	if parsed.Pages != nil {
		update.Pages = store.SetOptionalAny(parsed.Pages)
	}
	updatedAt, err := t.documents.Update(ctx, t.documentID, update)
	if err != nil {
		return err
	}
	if updatedAt == nil {
		return errors.New("knowledge/wiring: ingested document not found")
	}
	return nil
}

func (t *ingestParseTrigger) recordFailure(
	ctx context.Context,
	taskID string,
	errorType app.AsyncTaskErrorType,
	detail string,
) error {
	status := app.AsyncTaskStatusError
	return t.tasks.Update(ctx, taskID, app.AsyncTaskUpdateParams{
		Status: &status,
		Error:  app.NewAsyncTaskError(errorType, detail),
	})
}

func (t *ingestParseTrigger) failCanceled(
	ctx context.Context,
	taskID string,
	cancelErr error,
) error {
	errorType := app.AsyncTaskErrorTypeTaskCancelled
	if errors.Is(cancelErr, context.DeadlineExceeded) ||
		errors.Is(cancelErr, workerclient.ErrDeadlineExceeded) {
		errorType = app.AsyncTaskErrorTypeTimeout
	}
	updateCtx, cancel := context.WithTimeout(
		context.WithoutCancel(normalizeContext(ctx)), ingestTaskUpdateTimeout,
	)
	defer cancel()
	recordErr := t.recordFailure(updateCtx, taskID, errorType, cancelErr.Error())
	if recordErr != nil {
		return errors.Join(cancelErr, recordErr)
	}
	return cancelErr
}

func chunkErrorType(err error) app.AsyncTaskErrorType {
	if errors.Is(err, context.Canceled) || errors.Is(err, workerclient.ErrCanceled) {
		return app.AsyncTaskErrorTypeTaskCancelled
	}
	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, workerclient.ErrDeadlineExceeded) {
		return app.AsyncTaskErrorTypeTimeout
	}
	if core.IsSharedLimitFailure(err) {
		return app.AsyncTaskErrorTypeFileTooLargeToParse
	}
	var budgetErr *core.FileParseBudgetError
	if errors.As(err, &budgetErr) {
		return app.AsyncTaskErrorTypeFileTooLargeToParse
	}
	var parseErr *core.FileParseError
	if errors.As(err, &parseErr) {
		switch parseErr.Code {
		case core.FileParseErrorCodeInputTooLarge,
			core.FileParseErrorCodeOutOfMemory,
			core.FileParseErrorCodeOutputTooLarge:
			return app.AsyncTaskErrorTypeFileTooLargeToParse
		case core.FileParseErrorCodeTimeout:
			return app.AsyncTaskErrorTypeTimeout
		}
	}
	return app.AsyncTaskErrorTypeServerError
}

func buildDocumentChunkInputs(items []core.NewChunkItem) []store.DocumentChunkInput {
	inputs := make([]store.DocumentChunkInput, 0, len(items))
	for _, item := range items {
		text := strings.ToValidUTF8(item.Text, "")
		index := item.Index
		chunkType := item.Type
		if chunkType == "" {
			chunkType = core.ChunkItemTypeDocumentChunk
		}
		inputs = append(inputs, store.DocumentChunkInput{
			Chunk: store.ChunkInput{
				ID:       item.ID,
				Text:     &text,
				Metadata: item.Metadata,
				Index:    &index,
				Type:     &chunkType,
			},
			PageIndex: chunkPageIndex(item.Metadata),
		})
	}
	return inputs
}

func chunkPageIndex(metadata map[string]any) *int {
	if metadata == nil {
		return nil
	}
	location, ok := metadata["location"].(map[string]any)
	if !ok {
		return nil
	}
	for _, key := range []string{"page", "slide", "index"} {
		if value, ok := intValue(location[key]); ok {
			page := value
			return &page
		}
	}
	return nil
}

func intValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	case uint:
		return int(typed), true
	case uint32:
		return int(typed), true
	case uint64:
		return int(typed), true
	case float32:
		return int(typed), true
	case float64:
		return int(typed), true
	default:
		return 0, false
	}
}
