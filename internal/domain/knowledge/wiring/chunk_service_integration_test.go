package wiring_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring"
)

type chunkTestTrigger struct {
	mu             sync.Mutex
	parseCalls     []app.ParseFileToChunksTriggerParams
	embeddingCalls []app.EmbeddingChunksTriggerParams
	parseErr       error
	embeddingErr   error
	onParse        func(context.Context, app.ParseFileToChunksTriggerParams) error
	onEmbedding    func(context.Context, app.EmbeddingChunksTriggerParams) error
}

func (t *chunkTestTrigger) TriggerParseFileToChunks(
	ctx context.Context,
	params app.ParseFileToChunksTriggerParams,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.mu.Lock()
	t.parseCalls = append(t.parseCalls, params)
	hook := t.onParse
	err := t.parseErr
	t.mu.Unlock()
	if hook != nil {
		return hook(ctx, params)
	}
	return err
}

func (t *chunkTestTrigger) TriggerEmbeddingChunks(
	ctx context.Context,
	params app.EmbeddingChunksTriggerParams,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.mu.Lock()
	t.embeddingCalls = append(t.embeddingCalls, params)
	hook := t.onEmbedding
	err := t.embeddingErr
	t.mu.Unlock()
	if hook != nil {
		return hook(ctx, params)
	}
	return err
}

func (t *chunkTestTrigger) setParseError(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.parseErr = err
}

func (t *chunkTestTrigger) setEmbeddingError(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.embeddingErr = err
}

func (t *chunkTestTrigger) setEmbeddingHook(
	hook func(context.Context, app.EmbeddingChunksTriggerParams) error,
) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onEmbedding = hook
}

func (t *chunkTestTrigger) parseSnapshot() []app.ParseFileToChunksTriggerParams {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]app.ParseFileToChunksTriggerParams(nil), t.parseCalls...)
}

func (t *chunkTestTrigger) embeddingSnapshot() []app.EmbeddingChunksTriggerParams {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]app.EmbeddingChunksTriggerParams(nil), t.embeddingCalls...)
}

func requireChunkTaskID(t *testing.T, taskID *string) string {
	t.Helper()
	if taskID == nil || *taskID == "" {
		t.Fatalf("task id = %v, want non-empty uuid", taskID)
	}
	if _, err := uuid.Parse(*taskID); err != nil {
		t.Fatalf("task id %q is not a uuid: %v", *taskID, err)
	}
	return *taskID
}

func requireNilChunkTaskID(t *testing.T, taskID *string) {
	t.Helper()
	if taskID != nil {
		t.Fatalf("task id = %q, want nil", *taskID)
	}
}

func requireChunkTaskRow(
	t *testing.T,
	taskID string,
	wantUserID string,
	wantWorkspaceID string,
	wantType string,
	wantStatus string,
) *chunkTaskRow {
	t.Helper()
	row := loadChunkTestTask(t, taskID)
	if row.ID != taskID || row.UserID != wantUserID ||
		row.WorkspaceID != wantWorkspaceID || row.Type != wantType ||
		row.Status != wantStatus {
		t.Fatalf("task row = %+v, want user=%q ws=%q type=%q status=%q",
			row, wantUserID, wantWorkspaceID, wantType, wantStatus)
	}
	return row
}

func requireChunkTaskNoError(t *testing.T, row *chunkTaskRow) {
	t.Helper()
	if len(row.ErrorRaw) != 0 {
		t.Fatalf("task %s error = %s, want SQL NULL", row.ID, row.ErrorRaw)
	}
}

func requireChunkTaskError(
	t *testing.T,
	row *chunkTaskRow,
	wantName string,
	wantDetail string,
) {
	t.Helper()
	if len(row.ErrorRaw) == 0 {
		t.Fatalf("task %s error is NULL, want %s", row.ID, wantName)
	}
	var object map[string]any
	if err := json.Unmarshal(row.ErrorRaw, &object); err != nil {
		t.Fatalf("decode task error %s: %v", row.ErrorRaw, err)
	}
	if object["name"] != wantName {
		t.Fatalf("task error name = %#v, want %q (raw=%s)", object["name"], wantName, row.ErrorRaw)
	}
	body, ok := object["body"].(map[string]any)
	if !ok {
		t.Fatalf("task error body = %#v, want object", object["body"])
	}
	if body["detail"] != wantDetail {
		t.Fatalf("task error detail = %#v, want %q", body["detail"], wantDetail)
	}
}

func TestChunkServiceAsyncParseFileToChunksWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ok", UserID: "alice", Name: "report.pdf", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_skip", UserID: "alice", Name: "skip.pdf", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_dwg", UserID: "alice", Name: "floor-plan.dwg", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_large", UserID: "alice", Name: "giant.pdf",
		Size: int(core.MaxFileParseSize) + 1,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_edge", UserID: "alice", Name: "edge.pdf",
		Size: int(core.MaxFileParseSize),
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_fail", UserID: "alice", Name: "trigger-fail.pdf", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ws", UserID: "alice", WorkspaceID: "ws_1", Name: "workspace.pdf", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_bob", UserID: "bob", Name: "bob.pdf", Size: 2048,
	})

	ctx := testContext(t)
	trigger := &chunkTestTrigger{}
	service := wiring.NewChunkService(
		testDB, app.Actor{UserID: "alice"}, "", nil, trigger,
	)

	t.Run("normal parse creates Processing task and links file", func(t *testing.T) {
		taskIDPtr, err := service.AsyncParseFileToChunks(ctx, "file_ok", false)
		requireNoError(t, err)
		taskID := requireChunkTaskID(t, taskIDPtr)
		row := requireChunkTaskRow(t, taskID, "alice", "", "chunk", "processing")
		requireChunkTaskNoError(t, row)
		if row.ParentID != "" {
			t.Fatalf("parent id = %q, want empty", row.ParentID)
		}
		if fileRow := loadChunkTestFileTaskIDs(t, "file_ok"); fileRow.ChunkTaskID != taskID ||
			fileRow.EmbeddingTaskID != "" {
			t.Fatalf("file task ids = %+v", fileRow)
		}
		calls := trigger.parseSnapshot()
		if len(calls) != 1 {
			t.Fatalf("parse trigger calls = %+v, want 1", calls)
		}
		want := app.ParseFileToChunksTriggerParams{
			UserID: "alice", FileID: "file_ok", TaskID: taskID, WorkspaceID: "",
		}
		if calls[0] != want {
			t.Fatalf("parse trigger params = %+v, want %+v", calls[0], want)
		}
	})

	t.Run("skipExist skips existing task and false rebuilds", func(t *testing.T) {
		countBefore := countChunkTestTasks(t)
		triggerBefore := len(trigger.parseSnapshot())

		firstPtr, err := service.AsyncParseFileToChunks(ctx, "file_skip", true)
		requireNoError(t, err)
		firstTaskID := requireChunkTaskID(t, firstPtr)
		if got := countChunkTestTasks(t); got != countBefore+1 {
			t.Fatalf("task count = %d, want %d", got, countBefore+1)
		}
		if got := len(trigger.parseSnapshot()); got != triggerBefore+1 {
			t.Fatalf("trigger calls = %d, want %d", got, triggerBefore+1)
		}

		skippedPtr, err := service.AsyncParseFileToChunks(ctx, "file_skip", true)
		requireNoError(t, err)
		requireNilChunkTaskID(t, skippedPtr)
		if got := countChunkTestTasks(t); got != countBefore+1 {
			t.Fatalf("task count after skip = %d, want %d", got, countBefore+1)
		}
		if got := len(trigger.parseSnapshot()); got != triggerBefore+1 {
			t.Fatalf("trigger calls after skip = %d, want %d", got, triggerBefore+1)
		}
		if fileRow := loadChunkTestFileTaskIDs(t, "file_skip"); fileRow.ChunkTaskID != firstTaskID {
			t.Fatalf("file chunk task id after skip = %q, want %q", fileRow.ChunkTaskID, firstTaskID)
		}

		secondPtr, err := service.AsyncParseFileToChunks(ctx, "file_skip", false)
		requireNoError(t, err)
		secondTaskID := requireChunkTaskID(t, secondPtr)
		if secondTaskID == firstTaskID {
			t.Fatalf("forced rebuild reused task id %q", secondTaskID)
		}
		if got := countChunkTestTasks(t); got != countBefore+2 {
			t.Fatalf("task count after rebuild = %d, want %d", got, countBefore+2)
		}
		if fileRow := loadChunkTestFileTaskIDs(t, "file_skip"); fileRow.ChunkTaskID != secondTaskID {
			t.Fatalf("file chunk task id after rebuild = %q, want %q", fileRow.ChunkTaskID, secondTaskID)
		}
	})

	t.Run("missing loader and missing file create no task", func(t *testing.T) {
		countBefore := countChunkTestTasks(t)
		triggerBefore := len(trigger.parseSnapshot())

		for _, fileID := range []string{"file_dwg", "missing"} {
			taskIDPtr, err := service.AsyncParseFileToChunks(ctx, fileID, false)
			requireNoError(t, err)
			requireNilChunkTaskID(t, taskIDPtr)
		}
		if got := countChunkTestTasks(t); got != countBefore {
			t.Fatalf("task count = %d, want %d", got, countBefore)
		}
		if got := len(trigger.parseSnapshot()); got != triggerBefore {
			t.Fatalf("trigger calls = %d, want %d", got, triggerBefore)
		}
		if fileRow := loadChunkTestFileTaskIDs(t, "file_dwg"); fileRow.ChunkTaskID != "" {
			t.Fatalf("dwg file got chunk task: %+v", fileRow)
		}
		if fileRow := loadChunkTestFileTaskIDs(t, "file_ok"); fileRow.ChunkTaskID == "" {
			t.Fatal("existing file_ok task id cleared unexpectedly")
		}
	})

	t.Run("oversized file creates Error task without trigger", func(t *testing.T) {
		triggerBefore := len(trigger.parseSnapshot())
		taskIDPtr, err := service.AsyncParseFileToChunks(ctx, "file_large", false)
		requireNoError(t, err)
		taskID := requireChunkTaskID(t, taskIDPtr)
		row := requireChunkTaskRow(t, taskID, "alice", "", "chunk", "error")
		requireChunkTaskError(
			t, row,
			string(app.AsyncTaskErrorTypeFileTooLargeToParse),
			core.FileParseSizeLimitErrorMessage,
		)
		if fileRow := loadChunkTestFileTaskIDs(t, "file_large"); fileRow.ChunkTaskID != taskID {
			t.Fatalf("file chunk task id = %+v, want %q", fileRow, taskID)
		}
		if got := len(trigger.parseSnapshot()); got != triggerBefore {
			t.Fatalf("oversized file triggered parse: calls = %d, want %d", got, triggerBefore)
		}
	})

	t.Run("size equal to limit still creates Processing task", func(t *testing.T) {
		taskIDPtr, err := service.AsyncParseFileToChunks(ctx, "file_edge", false)
		requireNoError(t, err)
		taskID := requireChunkTaskID(t, taskIDPtr)
		row := requireChunkTaskRow(t, taskID, "alice", "", "chunk", "processing")
		requireChunkTaskNoError(t, row)
	})

	t.Run("trigger failure marks TaskTriggerError and returns task id", func(t *testing.T) {
		trigger.setParseError(errors.New("trigger rejected"))
		defer trigger.setParseError(nil)
		triggerBefore := len(trigger.parseSnapshot())
		taskIDPtr, err := service.AsyncParseFileToChunks(ctx, "file_fail", false)
		requireNoError(t, err)
		taskID := requireChunkTaskID(t, taskIDPtr)
		row := requireChunkTaskRow(t, taskID, "alice", "", "chunk", "error")
		requireChunkTaskError(
			t, row,
			string(app.AsyncTaskErrorTypeTaskTriggerError),
			app.TaskTriggerErrorMessage,
		)
		if fileRow := loadChunkTestFileTaskIDs(t, "file_fail"); fileRow.ChunkTaskID != taskID {
			t.Fatalf("file chunk task id = %+v, want %q", fileRow, taskID)
		}
		if got := len(trigger.parseSnapshot()); got != triggerBefore+1 {
			t.Fatalf("trigger calls = %d, want %d", got, triggerBefore+1)
		}
	})

	t.Run("cross user and cross workspace isolation", func(t *testing.T) {
		bobTrigger := &chunkTestTrigger{}
		bobService := wiring.NewChunkService(
			testDB, app.Actor{UserID: "bob"}, "", nil, bobTrigger,
		)
		countBefore := countChunkTestTasks(t)
		taskIDPtr, err := bobService.AsyncParseFileToChunks(ctx, "file_ok", false)
		requireNoError(t, err)
		requireNilChunkTaskID(t, taskIDPtr)
		if got := countChunkTestTasks(t); got != countBefore {
			t.Fatalf("cross-user task count = %d, want %d", got, countBefore)
		}
		if got := len(bobTrigger.parseSnapshot()); got != 0 {
			t.Fatalf("cross-user trigger calls = %d, want 0", got)
		}

		ws2Trigger := &chunkTestTrigger{}
		ws2Service := wiring.NewChunkService(
			testDB, app.Actor{UserID: "carol", WorkspaceID: "ws_2"}, "", nil, ws2Trigger,
		)
		taskIDPtr, err = ws2Service.AsyncParseFileToChunks(ctx, "file_ws", false)
		requireNoError(t, err)
		requireNilChunkTaskID(t, taskIDPtr)
		if got := countChunkTestTasks(t); got != countBefore {
			t.Fatalf("cross-workspace task count = %d, want %d", got, countBefore)
		}
		if got := len(ws2Trigger.parseSnapshot()); got != 0 {
			t.Fatalf("cross-workspace trigger calls = %d, want 0", got)
		}

		workspaceTrigger := &chunkTestTrigger{}
		workspaceService := wiring.NewChunkService(
			testDB, app.Actor{UserID: "alice", WorkspaceID: "ws_1"}, "", nil, workspaceTrigger,
		)
		taskIDPtr, err = workspaceService.AsyncParseFileToChunks(ctx, "file_ws", false)
		requireNoError(t, err)
		workspaceTaskID := requireChunkTaskID(t, taskIDPtr)
		requireChunkTaskRow(t, workspaceTaskID, "alice", "ws_1", "chunk", "processing")
		if fileRow := loadChunkTestFileTaskIDs(t, "file_ws"); fileRow.ChunkTaskID != workspaceTaskID {
			t.Fatalf("workspace file chunk task id = %+v, want %q", fileRow, workspaceTaskID)
		}
		calls := workspaceTrigger.parseSnapshot()
		want := app.ParseFileToChunksTriggerParams{
			UserID: "alice", FileID: "file_ws", TaskID: workspaceTaskID, WorkspaceID: "ws_1",
		}
		if len(calls) != 1 || calls[0] != want {
			t.Fatalf("workspace parse trigger = %+v, want [%+v]", calls, want)
		}

		// Personal scope cannot see the workspace file.
		personalTask, err := service.AsyncParseFileToChunks(ctx, "file_ws", false)
		requireNoError(t, err)
		requireNilChunkTaskID(t, personalTask)

		// Another user's personal file stays invisible to bob.
		bobOnOwnTask, err := bobService.AsyncParseFileToChunks(ctx, "file_bob", false)
		requireNoError(t, err)
		requireChunkTaskID(t, bobOnOwnTask)
	})
}

func TestChunkServiceAsyncEmbeddingFileChunksWithRealPG(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")
	insertUser(t, "carol")
	insertWorkspace(t, "ws_1", "alice")
	insertWorkspace(t, "ws_2", "carol")

	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ok", UserID: "alice", Name: "report.pdf", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_fail", UserID: "alice", Name: "fail.pdf", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_biz", UserID: "alice", Name: "biz.pdf", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_ws", UserID: "alice", WorkspaceID: "ws_1", Name: "workspace.pdf", Size: 2048,
	})
	insertChunkTestFile(t, chunkFileFixture{
		ID: "file_bob", UserID: "bob", Name: "bob.pdf", Size: 2048,
	})

	ctx := testContext(t)
	trigger := &chunkTestTrigger{}
	service := wiring.NewChunkService(
		testDB, app.Actor{UserID: "alice"}, "", nil, trigger,
	)

	t.Run("normal embedding creates Pending task and links file", func(t *testing.T) {
		taskIDPtr, err := service.AsyncEmbeddingFileChunks(ctx, "file_ok")
		requireNoError(t, err)
		taskID := requireChunkTaskID(t, taskIDPtr)
		row := requireChunkTaskRow(t, taskID, "alice", "", "embedding", "pending")
		requireChunkTaskNoError(t, row)
		if fileRow := loadChunkTestFileTaskIDs(t, "file_ok"); fileRow.EmbeddingTaskID != taskID ||
			fileRow.ChunkTaskID != "" {
			t.Fatalf("file task ids = %+v", fileRow)
		}
		calls := trigger.embeddingSnapshot()
		want := app.EmbeddingChunksTriggerParams{
			UserID: "alice", FileID: "file_ok", TaskID: taskID, WorkspaceID: "",
		}
		if len(calls) != 1 || calls[0] != want {
			t.Fatalf("embedding trigger = %+v, want [%+v]", calls, want)
		}
	})

	t.Run("missing file returns nil without creating task", func(t *testing.T) {
		countBefore := countChunkTestTasks(t)
		triggerBefore := len(trigger.embeddingSnapshot())
		taskIDPtr, err := service.AsyncEmbeddingFileChunks(ctx, "missing")
		requireNoError(t, err)
		requireNilChunkTaskID(t, taskIDPtr)
		if got := countChunkTestTasks(t); got != countBefore {
			t.Fatalf("task count = %d, want %d", got, countBefore)
		}
		if got := len(trigger.embeddingSnapshot()); got != triggerBefore {
			t.Fatalf("trigger calls = %d, want %d", got, triggerBefore)
		}
	})

	t.Run("trigger failure marks TaskTriggerError", func(t *testing.T) {
		trigger.setEmbeddingError(errors.New("trigger rejected"))
		defer trigger.setEmbeddingError(nil)
		taskIDPtr, err := service.AsyncEmbeddingFileChunks(ctx, "file_fail")
		requireNoError(t, err)
		taskID := requireChunkTaskID(t, taskIDPtr)
		row := requireChunkTaskRow(t, taskID, "alice", "", "embedding", "error")
		requireChunkTaskError(
			t, row,
			string(app.AsyncTaskErrorTypeTaskTriggerError),
			app.TaskTriggerErrorMessage,
		)
		if fileRow := loadChunkTestFileTaskIDs(t, "file_fail"); fileRow.EmbeddingTaskID != taskID {
			t.Fatalf("file embedding task id = %+v, want %q", fileRow, taskID)
		}
	})

	t.Run("business error recorded by procedure is preserved", func(t *testing.T) {
		trigger.setEmbeddingHook(func(
			hookCtx context.Context,
			params app.EmbeddingChunksTriggerParams,
		) error {
			tasks := wiring.NewAsyncTaskStore(testDB, app.Actor{
				UserID: params.UserID, WorkspaceID: params.WorkspaceID,
			})
			status := app.AsyncTaskStatusError
			if err := tasks.Update(hookCtx, params.TaskID, app.AsyncTaskUpdateParams{
				Status: &status,
				Error: app.NewAsyncTaskError(
					app.AsyncTaskErrorTypeEmbeddingError,
					"vector quota full",
				),
			}); err != nil {
				return err
			}
			return errors.New("async procedure rejected after marking task")
		})
		defer trigger.setEmbeddingHook(nil)
		taskIDPtr, err := service.AsyncEmbeddingFileChunks(ctx, "file_biz")
		requireNoError(t, err)
		taskID := requireChunkTaskID(t, taskIDPtr)
		row := requireChunkTaskRow(t, taskID, "alice", "", "embedding", "error")
		requireChunkTaskError(
			t, row,
			string(app.AsyncTaskErrorTypeEmbeddingError),
			"vector quota full",
		)
		if fileRow := loadChunkTestFileTaskIDs(t, "file_biz"); fileRow.EmbeddingTaskID != taskID {
			t.Fatalf("file embedding task id = %+v, want %q", fileRow, taskID)
		}
	})

	t.Run("workspace and cross user/workspace isolation", func(t *testing.T) {
		bobTrigger := &chunkTestTrigger{}
		bobService := wiring.NewChunkService(
			testDB, app.Actor{UserID: "bob"}, "", nil, bobTrigger,
		)
		countBefore := countChunkTestTasks(t)
		taskIDPtr, err := bobService.AsyncEmbeddingFileChunks(ctx, "file_ok")
		requireNoError(t, err)
		requireNilChunkTaskID(t, taskIDPtr)
		if got := countChunkTestTasks(t); got != countBefore {
			t.Fatalf("cross-user task count = %d, want %d", got, countBefore)
		}
		if got := len(bobTrigger.embeddingSnapshot()); got != 0 {
			t.Fatalf("cross-user trigger calls = %d, want 0", got)
		}
		// Bob still sees his own personal file.
		ownTask, err := bobService.AsyncEmbeddingFileChunks(ctx, "file_bob")
		requireNoError(t, err)
		bobTaskID := requireChunkTaskID(t, ownTask)
		requireChunkTaskRow(t, bobTaskID, "bob", "", "embedding", "pending")

		ws2Trigger := &chunkTestTrigger{}
		ws2Service := wiring.NewChunkService(
			testDB, app.Actor{UserID: "carol", WorkspaceID: "ws_2"}, "", nil, ws2Trigger,
		)
		taskIDPtr, err = ws2Service.AsyncEmbeddingFileChunks(ctx, "file_ws")
		requireNoError(t, err)
		requireNilChunkTaskID(t, taskIDPtr)
		if got := len(ws2Trigger.embeddingSnapshot()); got != 0 {
			t.Fatalf("cross-workspace trigger calls = %d, want 0", got)
		}

		workspaceTrigger := &chunkTestTrigger{}
		workspaceService := wiring.NewChunkService(
			testDB, app.Actor{UserID: "alice", WorkspaceID: "ws_1"}, "", nil, workspaceTrigger,
		)
		taskIDPtr, err = workspaceService.AsyncEmbeddingFileChunks(ctx, "file_ws")
		requireNoError(t, err)
		workspaceTaskID := requireChunkTaskID(t, taskIDPtr)
		requireChunkTaskRow(t, workspaceTaskID, "alice", "ws_1", "embedding", "pending")
		if fileRow := loadChunkTestFileTaskIDs(t, "file_ws"); fileRow.EmbeddingTaskID != workspaceTaskID {
			t.Fatalf("workspace file embedding task id = %+v, want %q", fileRow, workspaceTaskID)
		}
		calls := workspaceTrigger.embeddingSnapshot()
		want := app.EmbeddingChunksTriggerParams{
			UserID: "alice", FileID: "file_ws", TaskID: workspaceTaskID, WorkspaceID: "ws_1",
		}
		if len(calls) != 1 || calls[0] != want {
			t.Fatalf("workspace embedding trigger = %+v, want [%+v]", calls, want)
		}

		// Personal scope cannot see the workspace file.
		personalTask, err := service.AsyncEmbeddingFileChunks(ctx, "file_ws")
		requireNoError(t, err)
		requireNilChunkTaskID(t, personalTask)
	})
}

func TestChunkServiceFactoryNilDBReturnsStoreError(t *testing.T) {
	resetDatabase(t)
	service := wiring.NewChunkService(
		nil, app.Actor{UserID: "alice"}, "", nil, &chunkTestTrigger{},
	)
	if taskID, err := service.AsyncParseFileToChunks(
		testContext(t), "file_any", false,
	); taskID != nil || err == nil {
		t.Fatalf("nil db AsyncParse = (%v, %v), want error", taskID, err)
	} else if !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db AsyncParse error = %v, want ErrNilDB", err)
	}
	if taskID, err := service.AsyncEmbeddingFileChunks(
		testContext(t), "file_any",
	); taskID != nil || !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil db AsyncEmbedding = (%v, %v), want ErrNilDB", taskID, err)
	}
}
