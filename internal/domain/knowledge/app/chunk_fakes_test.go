package app_test

import (
	"context"
	"sync"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

type chunkCallLog struct {
	mu    sync.Mutex
	calls []string
}

func (l *chunkCallLog) add(call string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)
}

func (l *chunkCallLog) snapshot() []string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

type chunkFileUpdateCapture struct {
	FileID          string
	ChunkTaskID     *string
	EmbeddingTaskID *string
}

type fakeChunkFileStore struct {
	mu        sync.Mutex
	log       *chunkCallLog
	files     map[string]*app.ChunkFileRecord
	findCalls []string
	updates   []chunkFileUpdateCapture
	findErr   error
	updateErr error
}

func (f *fakeChunkFileStore) FindByID(_ context.Context, fileID string) (*app.ChunkFileRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log != nil {
		f.log.add("Files.FindByID:" + fileID)
	}
	f.findCalls = append(f.findCalls, fileID)
	if f.findErr != nil {
		return nil, f.findErr
	}
	record, ok := f.files[fileID]
	if !ok || record == nil {
		return nil, nil
	}
	copied := *record
	return &copied, nil
}

func (f *fakeChunkFileStore) Update(_ context.Context, fileID string, update app.ChunkFileUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log != nil {
		f.log.add("Files.Update:" + fileID)
	}
	capture := chunkFileUpdateCapture{FileID: fileID}
	if update.ChunkTaskID != nil {
		value := *update.ChunkTaskID
		capture.ChunkTaskID = &value
	}
	if update.EmbeddingTaskID != nil {
		value := *update.EmbeddingTaskID
		capture.EmbeddingTaskID = &value
	}
	f.updates = append(f.updates, capture)
	return f.updateErr
}

type chunkAsyncUpdateCapture struct {
	TaskID string
	Params app.AsyncTaskUpdateParams
}

type fakeChunkAsyncTaskStore struct {
	mu          sync.Mutex
	log         *chunkCallLog
	createID    string
	createCalls []app.AsyncTaskCreateParams
	findCalls   []string
	updateCalls []chunkAsyncUpdateCapture
	findResult  *app.AsyncTaskRecord
	createErr   error
	findErr     error
	updateErr   error
}

func (f *fakeChunkAsyncTaskStore) Create(_ context.Context, params app.AsyncTaskCreateParams) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log != nil {
		f.log.add("AsyncTasks.Create")
	}
	f.createCalls = append(f.createCalls, params)
	if f.createErr != nil {
		return "", f.createErr
	}
	if f.createID != "" {
		return f.createID, nil
	}
	return "task-1", nil
}

func (f *fakeChunkAsyncTaskStore) FindByID(_ context.Context, taskID string) (*app.AsyncTaskRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log != nil {
		f.log.add("AsyncTasks.FindByID:" + taskID)
	}
	f.findCalls = append(f.findCalls, taskID)
	if f.findErr != nil {
		return nil, f.findErr
	}
	if f.findResult == nil {
		return nil, nil
	}
	copied := *f.findResult
	return &copied, nil
}

func (f *fakeChunkAsyncTaskStore) Update(_ context.Context, taskID string, params app.AsyncTaskUpdateParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log != nil {
		f.log.add("AsyncTasks.Update:" + taskID)
	}
	f.updateCalls = append(f.updateCalls, chunkAsyncUpdateCapture{TaskID: taskID, Params: params})
	return f.updateErr
}

type fakeChunkTrigger struct {
	mu             sync.Mutex
	log            *chunkCallLog
	embeddingCalls []app.EmbeddingChunksTriggerParams
	parseCalls     []app.ParseFileToChunksTriggerParams
	embeddingErr   error
	parseErr       error
}

func (f *fakeChunkTrigger) TriggerEmbeddingChunks(
	ctx context.Context,
	params app.EmbeddingChunksTriggerParams,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log != nil {
		f.log.add("Trigger.Embedding:" + params.FileID + ":" + params.TaskID)
	}
	f.embeddingCalls = append(f.embeddingCalls, params)
	return f.embeddingErr
}

func (f *fakeChunkTrigger) TriggerParseFileToChunks(
	ctx context.Context,
	params app.ParseFileToChunksTriggerParams,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.log != nil {
		f.log.add("Trigger.Parse:" + params.FileID + ":" + params.TaskID)
	}
	f.parseCalls = append(f.parseCalls, params)
	return f.parseErr
}

type fakeChunkContentWorker struct {
	mu       sync.Mutex
	log      *chunkCallLog
	calls    int
	filename []string
	contents [][]byte
	handler  func(call int, filename string, content []byte) ([]core.DocumentChunk, error)
}

func (f *fakeChunkContentWorker) ChunkContentInWorker(
	ctx context.Context,
	filename string,
	content []byte,
) ([]core.DocumentChunk, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	call := f.calls
	f.calls++
	f.filename = append(f.filename, filename)
	f.contents = append(f.contents, append([]byte(nil), content...))
	handler := f.handler
	if f.log != nil {
		f.log.add("Worker.ChunkContentInWorker:" + filename)
	}
	f.mu.Unlock()
	if handler != nil {
		return handler(call, filename, content)
	}
	return nil, nil
}

func (f *fakeChunkContentWorker) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeContentChunker struct {
	mu     sync.Mutex
	calls  []app.ChunkContentParams
	result core.ChunkResult
	err    error
}

func (f *fakeContentChunker) ChunkContent(
	ctx context.Context,
	params app.ChunkContentParams,
) (core.ChunkResult, error) {
	if err := ctx.Err(); err != nil {
		return core.ChunkResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := params
	copied.Content = append([]byte(nil), params.Content...)
	f.calls = append(f.calls, copied)
	if f.err != nil {
		return core.ChunkResult{}, f.err
	}
	return f.result, nil
}

func chunkStringPtr(value string) *string { return &value }

func chunkStringValue(value *string) string {
	if value == nil {
		return "<nil>"
	}
	return *value
}
