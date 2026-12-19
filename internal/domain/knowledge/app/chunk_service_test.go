package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

type chunkServiceFixture struct {
	service *app.ChunkService
	files   *fakeChunkFileStore
	tasks   *fakeChunkAsyncTaskStore
	trigger *fakeChunkTrigger
	chunker *fakeContentChunker
	log     *chunkCallLog
}

func newChunkServiceFixture() *chunkServiceFixture {
	return newChunkServiceFixtureWithWorkspace("")
}

func newChunkServiceFixtureWithWorkspace(workspaceID string) *chunkServiceFixture {
	log := &chunkCallLog{}
	files := &fakeChunkFileStore{
		log: log,
		files: map[string]*app.ChunkFileRecord{
			"file-1":     {ID: "file-1", Name: "file-1.pdf", Size: 1024},
			"large-file": {ID: "large-file", Name: "large-file.pdf", Size: core.MaxFileParseSize + 1},
			"edge-file":  {ID: "edge-file", Name: "edge.pdf", Size: core.MaxFileParseSize},
			"dwg-file":   {ID: "dwg-file", Name: "floor-plan.dwg", Size: 1024},
			"png-file":   {ID: "png-file", Name: "photo.png", Size: 1024},
			"skip-file":  {ID: "skip-file", Name: "skip.pdf", Size: 1024, ChunkTaskID: "existing-task"},
		},
	}
	tasks := &fakeChunkAsyncTaskStore{log: log, createID: "task-1"}
	trigger := &fakeChunkTrigger{log: log}
	chunker := &fakeContentChunker{}
	service := app.NewChunkService(app.ChunkServiceConfig{
		UserID:      "test-user-id",
		WorkspaceID: workspaceID,
		Files:       files,
		AsyncTasks:  tasks,
		Chunker:     chunker,
		Trigger:     trigger,
	})
	return &chunkServiceFixture{
		service: service,
		files:   files,
		tasks:   tasks,
		trigger: trigger,
		chunker: chunker,
		log:     log,
	}
}

func assertTaskResult(t *testing.T, got *string, want string) {
	t.Helper()
	if got == nil || *got != want {
		t.Fatalf("task id = %s, want %q", chunkStringValue(got), want)
	}
}

func assertTaskError(t *testing.T, update chunkAsyncUpdateCapture, wantStatus app.AsyncTaskStatus, wantName app.AsyncTaskErrorType, wantDetail string) {
	t.Helper()
	if update.Params.Status == nil || *update.Params.Status != wantStatus {
		t.Fatalf("update status = %v, want %q", update.Params.Status, wantStatus)
	}
	if update.Params.Error == nil {
		t.Fatalf("update error is nil, want %q", wantName)
	}
	if update.Params.Error.Name != string(wantName) {
		t.Fatalf("update error name = %q, want %q", update.Params.Error.Name, wantName)
	}
	if update.Params.Error.Body.Detail != wantDetail {
		t.Fatalf("update error detail = %q, want %q", update.Params.Error.Body.Detail, wantDetail)
	}
}

func TestChunkServiceChunkContentDelegates(t *testing.T) {
	fixture := newChunkServiceFixture()
	fixture.chunker.result = core.ChunkResult{
		Chunks: []core.NewChunkItem{{ID: "chunk-1", Index: 0, Text: "chunk", Type: core.ChunkItemTypeDocumentChunk}},
	}
	params := app.ChunkContentParams{
		Content:  []byte{1, 2, 3},
		Filename: "test.md",
		FileType: "text/markdown",
	}

	result, err := fixture.service.ChunkContent(context.Background(), params)
	if err != nil {
		t.Fatalf("ChunkContent error: %v", err)
	}
	if len(fixture.chunker.calls) != 1 {
		t.Fatalf("chunker calls = %d, want 1", len(fixture.chunker.calls))
	}
	if fixture.chunker.calls[0].Filename != "test.md" ||
		fixture.chunker.calls[0].FileType != "text/markdown" ||
		!reflect.DeepEqual(fixture.chunker.calls[0].Content, params.Content) {
		t.Fatalf("chunker params = %#v", fixture.chunker.calls[0])
	}
	want := core.ChunkResult{
		Chunks: []core.NewChunkItem{{ID: "chunk-1", Index: 0, Text: "chunk", Type: core.ChunkItemTypeDocumentChunk}},
	}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}

	t.Run("ports errors propagate unchanged", func(t *testing.T) {
		chunkErr := errors.New("chunk failed")
		fx := newChunkServiceFixture()
		fx.chunker.err = chunkErr
		_, err := fx.service.ChunkContent(context.Background(), params)
		if err != chunkErr {
			t.Fatalf("err = %v, want %v", err, chunkErr)
		}
	})

	t.Run("nil chunker returns config error", func(t *testing.T) {
		svc := app.NewChunkService(app.ChunkServiceConfig{})
		_, err := svc.ChunkContent(context.Background(), params)
		if !errors.Is(err, app.ErrContentChunkerRequired) || !app.IsInternal(err) {
			t.Fatalf("err = %v, want INTERNAL ErrContentChunkerRequired", err)
		}
	})

	t.Run("canceled context short circuits", func(t *testing.T) {
		fx := newChunkServiceFixture()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := fx.service.ChunkContent(ctx, params)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if len(fx.chunker.calls) != 0 {
			t.Fatalf("chunker calls = %d, want 0", len(fx.chunker.calls))
		}
	})
}

func TestChunkServiceAsyncEmbeddingFileChunks(t *testing.T) {
	t.Run("returns no task when file is not found", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "missing-file")
		if err != nil || taskID != nil {
			t.Fatalf("result = (%v, %v), want (nil, nil)", taskID, err)
		}
		if len(fixture.tasks.createCalls) != 0 || len(fixture.files.updates) != 0 ||
			len(fixture.trigger.embeddingCalls) != 0 || len(fixture.tasks.findCalls) != 0 {
			t.Fatalf("unexpected calls: create=%d fileUpdate=%d trigger=%d find=%d",
				len(fixture.tasks.createCalls), len(fixture.files.updates),
				len(fixture.trigger.embeddingCalls), len(fixture.tasks.findCalls))
		}
	})

	t.Run("creates pending task, updates file and triggers embedding", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1")
		if err != nil {
			t.Fatalf("AsyncEmbeddingFileChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")

		if len(fixture.tasks.createCalls) != 1 {
			t.Fatalf("create calls = %d, want 1", len(fixture.tasks.createCalls))
		}
		create := fixture.tasks.createCalls[0]
		if create.Status != app.AsyncTaskStatusPending || create.Type != app.AsyncTaskTypeEmbedding {
			t.Fatalf("create params = %#v", create)
		}
		if len(fixture.files.updates) != 1 {
			t.Fatalf("file updates = %d, want 1", len(fixture.files.updates))
		}
		update := fixture.files.updates[0]
		if update.FileID != "file-1" || update.ChunkTaskID != nil ||
			chunkStringValue(update.EmbeddingTaskID) != "task-1" {
			t.Fatalf("file update = %#v", update)
		}
		if len(fixture.trigger.embeddingCalls) != 1 {
			t.Fatalf("embedding trigger calls = %d, want 1", len(fixture.trigger.embeddingCalls))
		}
		wantTrigger := app.EmbeddingChunksTriggerParams{
			UserID: "test-user-id", FileID: "file-1", TaskID: "task-1",
		}
		if fixture.trigger.embeddingCalls[0] != wantTrigger {
			t.Fatalf("trigger params = %#v, want %#v", fixture.trigger.embeddingCalls[0], wantTrigger)
		}
		if len(fixture.tasks.findCalls) != 0 || len(fixture.tasks.updateCalls) != 0 {
			t.Fatalf("task find=%d update=%d, want 0/0", len(fixture.tasks.findCalls), len(fixture.tasks.updateCalls))
		}
		wantOrder := []string{
			"Files.FindByID:file-1",
			"AsyncTasks.Create",
			"Files.Update:file-1",
			"Trigger.Embedding:file-1:task-1",
		}
		if got := fixture.log.snapshot(); !reflect.DeepEqual(got, wantOrder) {
			t.Fatalf("call order = %v, want %v", got, wantOrder)
		}
	})

	t.Run("forwards workspace id to trigger when configured", func(t *testing.T) {
		fixture := newChunkServiceFixtureWithWorkspace("workspace-1")
		if _, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1"); err != nil {
			t.Fatalf("AsyncEmbeddingFileChunks error: %v", err)
		}
		want := app.EmbeddingChunksTriggerParams{
			UserID: "test-user-id", FileID: "file-1", TaskID: "task-1", WorkspaceID: "workspace-1",
		}
		if len(fixture.trigger.embeddingCalls) != 1 || fixture.trigger.embeddingCalls[0] != want {
			t.Fatalf("trigger params = %#v, want %#v", fixture.trigger.embeddingCalls, want)
		}
	})

	t.Run("marks task TaskTriggerError when trigger fails", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		fixture.trigger.embeddingErr = errors.New("embedding trigger failed")
		taskID, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1")
		if err != nil {
			t.Fatalf("AsyncEmbeddingFileChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if len(fixture.tasks.findCalls) != 1 || fixture.tasks.findCalls[0] != "task-1" {
			t.Fatalf("find calls = %v, want [task-1]", fixture.tasks.findCalls)
		}
		if len(fixture.tasks.updateCalls) != 1 {
			t.Fatalf("update calls = %d, want 1", len(fixture.tasks.updateCalls))
		}
		update := fixture.tasks.updateCalls[0]
		if update.TaskID != "task-1" {
			t.Fatalf("update task id = %q", update.TaskID)
		}
		assertTaskError(t, update, app.AsyncTaskStatusError, app.AsyncTaskErrorTypeTaskTriggerError, app.TaskTriggerErrorMessage)
	})

	t.Run("keeps error the async procedure already recorded", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		fixture.trigger.embeddingErr = errors.New("embedding storage is beyond the plan limit")
		fixture.tasks.findResult = &app.AsyncTaskRecord{
			ID:     "task-1",
			Status: app.AsyncTaskStatusError,
			Error:  app.NewAsyncTaskError(app.AsyncTaskErrorTypeEmbeddingQuotaExceeded, "quota is full"),
		}
		taskID, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1")
		if err != nil {
			t.Fatalf("AsyncEmbeddingFileChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if len(fixture.tasks.findCalls) != 1 {
			t.Fatalf("find calls = %d, want 1", len(fixture.tasks.findCalls))
		}
		if len(fixture.tasks.updateCalls) != 0 {
			t.Fatalf("update calls = %d, want 0", len(fixture.tasks.updateCalls))
		}
		if fixture.tasks.findResult.Error == nil ||
			fixture.tasks.findResult.Error.Name != string(app.AsyncTaskErrorTypeEmbeddingQuotaExceeded) {
			t.Fatalf("recorded error mutated: %#v", fixture.tasks.findResult.Error)
		}
	})

	t.Run("propagates task lookup error on trigger failure", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		lookupErr := errors.New("task lookup failed")
		fixture.trigger.embeddingErr = errors.New("trigger failed")
		fixture.tasks.findErr = lookupErr
		taskID, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1")
		if taskID != nil || err != lookupErr {
			t.Fatalf("result = (%v, %v), want (nil, lookupErr)", taskID, err)
		}
		if len(fixture.tasks.updateCalls) != 0 {
			t.Fatalf("update calls = %d, want 0", len(fixture.tasks.updateCalls))
		}
	})

	t.Run("propagates task update error on trigger failure", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		updateErr := errors.New("task update failed")
		fixture.trigger.embeddingErr = errors.New("trigger failed")
		fixture.tasks.updateErr = updateErr
		taskID, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1")
		if taskID != nil || err != updateErr {
			t.Fatalf("result = (%v, %v), want (nil, updateErr)", taskID, err)
		}
	})

	t.Run("propagates port errors", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		createErr := errors.New("create failed")
		fixture.tasks.createErr = createErr
		if _, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1"); err != createErr {
			t.Fatalf("create err = %v, want %v", err, createErr)
		}
		if len(fixture.files.updates) != 0 || len(fixture.trigger.embeddingCalls) != 0 {
			t.Fatalf("unexpected follow-up calls")
		}

		fixture = newChunkServiceFixture()
		fileUpdateErr := errors.New("file update failed")
		fixture.files.updateErr = fileUpdateErr
		if _, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1"); err != fileUpdateErr {
			t.Fatalf("file update err = %v, want %v", err, fileUpdateErr)
		}
		if len(fixture.trigger.embeddingCalls) != 0 {
			t.Fatalf("unexpected trigger call")
		}

		fixture = newChunkServiceFixture()
		findErr := errors.New("find failed")
		fixture.files.findErr = findErr
		if _, err := fixture.service.AsyncEmbeddingFileChunks(context.Background(), "file-1"); err != findErr {
			t.Fatalf("find err = %v, want %v", err, findErr)
		}
		if len(fixture.tasks.createCalls) != 0 {
			t.Fatalf("unexpected create call")
		}
	})

	t.Run("missing dependencies return config errors", func(t *testing.T) {
		svc := app.NewChunkService(app.ChunkServiceConfig{})
		if _, err := svc.AsyncEmbeddingFileChunks(context.Background(), "file-1"); !errors.Is(err, app.ErrChunkFileStoreRequired) {
			t.Fatalf("err = %v, want ErrChunkFileStoreRequired", err)
		}

		files := &fakeChunkFileStore{files: map[string]*app.ChunkFileRecord{
			"file-1": {ID: "file-1", Name: "file-1.pdf"},
		}}
		svc = app.NewChunkService(app.ChunkServiceConfig{Files: files})
		if _, err := svc.AsyncEmbeddingFileChunks(context.Background(), "file-1"); !errors.Is(err, app.ErrAsyncTaskStoreRequired) {
			t.Fatalf("err = %v, want ErrAsyncTaskStoreRequired", err)
		}

		fixture := newChunkServiceFixture()
		svc = app.NewChunkService(app.ChunkServiceConfig{
			Files: fixture.files, AsyncTasks: fixture.tasks,
		})
		if _, err := svc.AsyncEmbeddingFileChunks(context.Background(), "file-1"); !errors.Is(err, app.ErrAsyncTaskTriggerRequired) {
			t.Fatalf("err = %v, want ErrAsyncTaskTriggerRequired", err)
		}
	})

	t.Run("canceled context short circuits and nil context works", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		taskID, err := fixture.service.AsyncEmbeddingFileChunks(ctx, "file-1")
		if taskID != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("result = (%v, %v), want (nil, context.Canceled)", taskID, err)
		}
		if len(fixture.files.findCalls) != 0 {
			t.Fatalf("file find calls = %d, want 0", len(fixture.files.findCalls))
		}

		fixture = newChunkServiceFixture()
		if taskID, err := fixture.service.AsyncEmbeddingFileChunks(nil, "file-1"); err != nil {
			t.Fatalf("nil ctx error: %v", err)
		} else {
			assertTaskResult(t, taskID, "task-1")
		}
	})
}

func TestChunkServiceAsyncParseFileToChunks(t *testing.T) {
	t.Run("returns no task when file is not found", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "missing-file", false)
		if err != nil || taskID != nil {
			t.Fatalf("result = (%v, %v), want (nil, nil)", taskID, err)
		}
		if len(fixture.tasks.createCalls) != 0 || len(fixture.files.updates) != 0 ||
			len(fixture.trigger.parseCalls) != 0 {
			t.Fatalf("unexpected task/file/trigger calls")
		}
	})

	t.Run("does not create a task when no loader supports the format", func(t *testing.T) {
		for _, fileID := range []string{"dwg-file", "png-file"} {
			fixture := newChunkServiceFixture()
			taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), fileID, false)
			if err != nil || taskID != nil {
				t.Fatalf("%s: result = (%v, %v), want (nil, nil)", fileID, taskID, err)
			}
			if len(fixture.tasks.createCalls) != 0 || len(fixture.files.updates) != 0 ||
				len(fixture.trigger.parseCalls) != 0 {
				t.Fatalf("%s: unexpected task/file/trigger calls", fileID)
			}
		}
	})

	t.Run("skipExist skips when chunk task id already exists", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "skip-file", true)
		if err != nil || taskID != nil {
			t.Fatalf("result = (%v, %v), want (nil, nil)", taskID, err)
		}
		if len(fixture.tasks.createCalls) != 0 || len(fixture.files.updates) != 0 ||
			len(fixture.trigger.parseCalls) != 0 {
			t.Fatalf("unexpected task/file/trigger calls")
		}
	})

	t.Run("skipExist still creates when no chunk task id exists", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", true)
		if err != nil {
			t.Fatalf("AsyncParseFileToChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if len(fixture.tasks.createCalls) != 1 || len(fixture.trigger.parseCalls) != 1 {
			t.Fatalf("create=%d trigger=%d, want 1/1", len(fixture.tasks.createCalls), len(fixture.trigger.parseCalls))
		}
	})

	t.Run("skipExist false creates a new task even when chunk task id exists", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "skip-file", false)
		if err != nil {
			t.Fatalf("AsyncParseFileToChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if len(fixture.tasks.createCalls) != 1 || len(fixture.trigger.parseCalls) != 1 {
			t.Fatalf("create=%d trigger=%d, want 1/1", len(fixture.tasks.createCalls), len(fixture.trigger.parseCalls))
		}
	})

	t.Run("creates error task for oversized file", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "large-file", false)
		if err != nil {
			t.Fatalf("AsyncParseFileToChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if len(fixture.tasks.createCalls) != 1 {
			t.Fatalf("create calls = %d, want 1", len(fixture.tasks.createCalls))
		}
		create := fixture.tasks.createCalls[0]
		if create.Status != app.AsyncTaskStatusError || create.Type != app.AsyncTaskTypeChunking {
			t.Fatalf("create params = %#v", create)
		}
		if len(fixture.files.updates) != 1 {
			t.Fatalf("file updates = %d, want 1", len(fixture.files.updates))
		}
		fileUpdate := fixture.files.updates[0]
		if fileUpdate.FileID != "large-file" || chunkStringValue(fileUpdate.ChunkTaskID) != "task-1" ||
			fileUpdate.EmbeddingTaskID != nil {
			t.Fatalf("file update = %#v", fileUpdate)
		}
		if len(fixture.tasks.updateCalls) != 1 {
			t.Fatalf("task updates = %d, want 1", len(fixture.tasks.updateCalls))
		}
		assertTaskError(t, fixture.tasks.updateCalls[0], app.AsyncTaskStatusError,
			app.AsyncTaskErrorTypeFileTooLargeToParse, core.FileParseSizeLimitErrorMessage)
		if len(fixture.trigger.parseCalls) != 0 {
			t.Fatalf("parse trigger calls = %d, want 0", len(fixture.trigger.parseCalls))
		}
	})

	t.Run("size equal to limit is still parseable", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "edge-file", false)
		if err != nil {
			t.Fatalf("AsyncParseFileToChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if fixture.tasks.createCalls[0].Status != app.AsyncTaskStatusProcessing {
			t.Fatalf("create status = %q, want processing", fixture.tasks.createCalls[0].Status)
		}
		if len(fixture.tasks.updateCalls) != 0 || len(fixture.trigger.parseCalls) != 1 {
			t.Fatalf("task updates=%d trigger=%d, want 0/1", len(fixture.tasks.updateCalls), len(fixture.trigger.parseCalls))
		}
	})

	t.Run("creates processing task, updates file and triggers parse", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", false)
		if err != nil {
			t.Fatalf("AsyncParseFileToChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if len(fixture.tasks.createCalls) != 1 {
			t.Fatalf("create calls = %d, want 1", len(fixture.tasks.createCalls))
		}
		create := fixture.tasks.createCalls[0]
		if create.Status != app.AsyncTaskStatusProcessing || create.Type != app.AsyncTaskTypeChunking {
			t.Fatalf("create params = %#v", create)
		}
		if len(fixture.files.updates) != 1 {
			t.Fatalf("file updates = %d, want 1", len(fixture.files.updates))
		}
		fileUpdate := fixture.files.updates[0]
		if fileUpdate.FileID != "file-1" || chunkStringValue(fileUpdate.ChunkTaskID) != "task-1" ||
			fileUpdate.EmbeddingTaskID != nil {
			t.Fatalf("file update = %#v", fileUpdate)
		}
		if len(fixture.trigger.parseCalls) != 1 {
			t.Fatalf("parse trigger calls = %d, want 1", len(fixture.trigger.parseCalls))
		}
		wantTrigger := app.ParseFileToChunksTriggerParams{
			UserID: "test-user-id", FileID: "file-1", TaskID: "task-1",
		}
		if fixture.trigger.parseCalls[0] != wantTrigger {
			t.Fatalf("trigger params = %#v, want %#v", fixture.trigger.parseCalls[0], wantTrigger)
		}
		if len(fixture.tasks.findCalls) != 0 || len(fixture.tasks.updateCalls) != 0 {
			t.Fatalf("task find=%d update=%d, want 0/0", len(fixture.tasks.findCalls), len(fixture.tasks.updateCalls))
		}
		wantOrder := []string{
			"Files.FindByID:file-1",
			"AsyncTasks.Create",
			"Files.Update:file-1",
			"Trigger.Parse:file-1:task-1",
		}
		if got := fixture.log.snapshot(); !reflect.DeepEqual(got, wantOrder) {
			t.Fatalf("call order = %v, want %v", got, wantOrder)
		}
	})

	t.Run("forwards workspace id to trigger when configured", func(t *testing.T) {
		fixture := newChunkServiceFixtureWithWorkspace("workspace-1")
		if _, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", false); err != nil {
			t.Fatalf("AsyncParseFileToChunks error: %v", err)
		}
		want := app.ParseFileToChunksTriggerParams{
			UserID: "test-user-id", FileID: "file-1", TaskID: "task-1", WorkspaceID: "workspace-1",
		}
		if len(fixture.trigger.parseCalls) != 1 || fixture.trigger.parseCalls[0] != want {
			t.Fatalf("trigger params = %#v, want %#v", fixture.trigger.parseCalls, want)
		}
	})

	t.Run("marks task TaskTriggerError when parse trigger fails", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		fixture.trigger.parseErr = errors.New("parse trigger failed")
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", false)
		if err != nil {
			t.Fatalf("AsyncParseFileToChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if len(fixture.tasks.updateCalls) != 1 {
			t.Fatalf("task updates = %d, want 1", len(fixture.tasks.updateCalls))
		}
		update := fixture.tasks.updateCalls[0]
		if update.TaskID != "task-1" {
			t.Fatalf("update task id = %q", update.TaskID)
		}
		assertTaskError(t, update, app.AsyncTaskStatusError, app.AsyncTaskErrorTypeTaskTriggerError, app.TaskTriggerErrorMessage)
		if len(fixture.tasks.findCalls) != 0 {
			t.Fatalf("parse trigger failure should not query task, got %v", fixture.tasks.findCalls)
		}
	})

	t.Run("parse trigger failure updates even when task was already Error", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		fixture.trigger.parseErr = errors.New("parse trigger failed")
		fixture.tasks.findResult = &app.AsyncTaskRecord{
			ID:     "task-1",
			Status: app.AsyncTaskStatusError,
			Error:  app.NewAsyncTaskError(app.AsyncTaskErrorTypeNoChunkError, "no chunk"),
		}
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", false)
		if err != nil {
			t.Fatalf("AsyncParseFileToChunks error: %v", err)
		}
		assertTaskResult(t, taskID, "task-1")
		if len(fixture.tasks.findCalls) != 0 {
			t.Fatalf("parse trigger failure should not query task, got %v", fixture.tasks.findCalls)
		}
		if len(fixture.tasks.updateCalls) != 1 {
			t.Fatalf("task updates = %d, want 1", len(fixture.tasks.updateCalls))
		}
		assertTaskError(t, fixture.tasks.updateCalls[0], app.AsyncTaskStatusError,
			app.AsyncTaskErrorTypeTaskTriggerError, app.TaskTriggerErrorMessage)
	})

	t.Run("propagates port errors", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		createErr := errors.New("create failed")
		fixture.tasks.createErr = createErr
		if _, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", false); err != createErr {
			t.Fatalf("create err = %v, want %v", err, createErr)
		}
		if len(fixture.files.updates) != 0 || len(fixture.trigger.parseCalls) != 0 {
			t.Fatalf("unexpected follow-up calls")
		}

		fixture = newChunkServiceFixture()
		fileUpdateErr := errors.New("file update failed")
		fixture.files.updateErr = fileUpdateErr
		if _, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", false); err != fileUpdateErr {
			t.Fatalf("file update err = %v, want %v", err, fileUpdateErr)
		}
		if len(fixture.trigger.parseCalls) != 0 {
			t.Fatalf("unexpected trigger call")
		}

		fixture = newChunkServiceFixture()
		fixture.trigger.parseErr = errors.New("parse trigger failed")
		taskUpdateErr := errors.New("task update failed")
		fixture.tasks.updateErr = taskUpdateErr
		if _, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", false); err != taskUpdateErr {
			t.Fatalf("task update err = %v, want %v", err, taskUpdateErr)
		}

		fixture = newChunkServiceFixture()
		findErr := errors.New("find failed")
		fixture.files.findErr = findErr
		if _, err := fixture.service.AsyncParseFileToChunks(context.Background(), "file-1", false); err != findErr {
			t.Fatalf("find err = %v, want %v", err, findErr)
		}
		if len(fixture.tasks.createCalls) != 0 {
			t.Fatalf("unexpected create call")
		}
	})

	t.Run("oversized task update error propagates", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		updateErr := errors.New("update failed")
		fixture.tasks.updateErr = updateErr
		taskID, err := fixture.service.AsyncParseFileToChunks(context.Background(), "large-file", false)
		if taskID != nil || err != updateErr {
			t.Fatalf("result = (%v, %v), want (nil, updateErr)", taskID, err)
		}
	})

	t.Run("missing dependencies return config errors", func(t *testing.T) {
		svc := app.NewChunkService(app.ChunkServiceConfig{})
		if _, err := svc.AsyncParseFileToChunks(context.Background(), "file-1", false); !errors.Is(err, app.ErrChunkFileStoreRequired) {
			t.Fatalf("err = %v, want ErrChunkFileStoreRequired", err)
		}

		files := &fakeChunkFileStore{files: map[string]*app.ChunkFileRecord{
			"file-1": {ID: "file-1", Name: "file-1.pdf"},
		}}
		svc = app.NewChunkService(app.ChunkServiceConfig{Files: files})
		if _, err := svc.AsyncParseFileToChunks(context.Background(), "file-1", false); !errors.Is(err, app.ErrAsyncTaskStoreRequired) {
			t.Fatalf("err = %v, want ErrAsyncTaskStoreRequired", err)
		}

		fixture := newChunkServiceFixture()
		svc = app.NewChunkService(app.ChunkServiceConfig{
			Files: fixture.files, AsyncTasks: fixture.tasks,
		})
		if _, err := svc.AsyncParseFileToChunks(context.Background(), "file-1", false); !errors.Is(err, app.ErrAsyncTaskTriggerRequired) {
			t.Fatalf("err = %v, want ErrAsyncTaskTriggerRequired", err)
		}
	})

	t.Run("canceled context short circuits and nil context works", func(t *testing.T) {
		fixture := newChunkServiceFixture()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		taskID, err := fixture.service.AsyncParseFileToChunks(ctx, "file-1", false)
		if taskID != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("result = (%v, %v), want (nil, context.Canceled)", taskID, err)
		}
		if len(fixture.files.findCalls) != 0 {
			t.Fatalf("file find calls = %d, want 0", len(fixture.files.findCalls))
		}

		fixture = newChunkServiceFixture()
		if taskID, err := fixture.service.AsyncParseFileToChunks(nil, "file-1", false); err != nil {
			t.Fatalf("nil ctx error: %v", err)
		} else {
			assertTaskResult(t, taskID, "task-1")
		}
	})
}
