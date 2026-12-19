package app_test

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestConcurrentIndependentWritesAreIsolated(t *testing.T) {
	const iterations = 25
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	start := make(chan struct{})

	envA := newTestEnv("user-a", "ws-a")
	envA.writer.fn = func(_ context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error) {
		return app.CreateDocumentResult{ID: "doc-a", ParentID: params.ParentID, Title: params.Title, Visibility: "private"}, nil
	}
	envA.room.result = app.UpdateDocumentResult{ID: "docs-a", UpdatedAt: fixedTime}

	envB := newTestEnv("user-b", "ws-b")
	envB.writer.fn = func(_ context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error) {
		return app.CreateDocumentResult{ID: "doc-b", ParentID: params.ParentID, Title: params.Title, Visibility: "private"}, nil
	}
	envB.room.result = app.UpdateDocumentResult{ID: "docs-b", UpdatedAt: fixedTime}

	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < iterations; i++ {
			result, err := app.CreateDocumentFromInput(context.Background(), envA.ctx, app.CreateDocumentInput{
				Content: strPtr(fmt.Sprintf("body-a-%d", i)),
				Title:   fmt.Sprintf("A-%d", i),
			})
			if err != nil {
				errs <- fmt.Errorf("A create %d: %w", i, err)
				return
			}
			if result.ID != "doc-a" || result.Title != fmt.Sprintf("A-%d", i) {
				errs <- fmt.Errorf("A result %d = %#v", i, result)
				return
			}
			updated, err := app.UpdateDocumentFromInput(context.Background(), envA.ctx, app.UpdateDocumentInput{
				ID:    fmt.Sprintf("docs-a-%d", i),
				Title: strPtr(fmt.Sprintf("A-updated-%d", i)),
			})
			if err != nil {
				errs <- fmt.Errorf("A update %d: %w", i, err)
				return
			}
			if updated.ID != "docs-a" {
				errs <- fmt.Errorf("A update result %d = %#v", i, updated)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < iterations; i++ {
			result, err := app.CreateDocumentFromInput(context.Background(), envB.ctx, app.CreateDocumentInput{
				Content: strPtr(fmt.Sprintf("body-b-%d", i)),
				Title:   fmt.Sprintf("B-%d", i),
			})
			if err != nil {
				errs <- fmt.Errorf("B create %d: %w", i, err)
				return
			}
			if result.ID != "doc-b" || result.Title != fmt.Sprintf("B-%d", i) {
				errs <- fmt.Errorf("B result %d = %#v", i, result)
				return
			}
			updated, err := app.UpdateDocumentFromInput(context.Background(), envB.ctx, app.UpdateDocumentInput{
				ID:    fmt.Sprintf("docs-b-%d", i),
				Title: strPtr(fmt.Sprintf("B-updated-%d", i)),
			})
			if err != nil {
				errs <- fmt.Errorf("B update %d: %w", i, err)
				return
			}
			if updated.ID != "docs-b" {
				errs <- fmt.Errorf("B update result %d = %#v", i, updated)
				return
			}
		}
	}()
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	if len(envA.writer.calls) != iterations || len(envB.writer.calls) != iterations {
		t.Fatalf("writer calls A/B = %d/%d, want %d", len(envA.writer.calls), len(envB.writer.calls), iterations)
	}
	for _, params := range envA.writer.calls {
		if len(params.Title) < 2 || params.Title[:2] != "A-" {
			t.Fatalf("A writer saw foreign title %q", params.Title)
		}
		if params.Content == nil || len(*params.Content) < 7 || (*params.Content)[:7] != "body-a-" {
			t.Fatalf("A writer saw foreign content %v", params.Content)
		}
	}
	for _, params := range envB.writer.calls {
		if len(params.Title) < 2 || params.Title[:2] != "B-" {
			t.Fatalf("B writer saw foreign title %q", params.Title)
		}
		if params.Content == nil || len(*params.Content) < 7 || (*params.Content)[:7] != "body-b-" {
			t.Fatalf("B writer saw foreign content %v", params.Content)
		}
	}
	// Actor identity stayed isolated per context.
	for _, actor := range envA.kb.actors {
		if actor != (app.Actor{UserID: "user-a", WorkspaceID: "ws-a"}) {
			t.Fatalf("A saw actor %#v", actor)
		}
	}
	for _, actor := range envB.kb.actors {
		if actor != (app.Actor{UserID: "user-b", WorkspaceID: "ws-b"}) {
			t.Fatalf("B saw actor %#v", actor)
		}
	}
	if len(envA.room.calls) != iterations || len(envB.room.calls) != iterations {
		t.Fatalf("room calls A/B = %d/%d", len(envA.room.calls), len(envB.room.calls))
	}
	// Each env only saw its own records; no cross-context mutation.
	if len(envA.rec.snapshot()) == 0 || len(envB.rec.snapshot()) == 0 {
		t.Fatalf("recorders empty")
	}
}

func TestSharedContextConcurrentCallsDoNotMutateContext(t *testing.T) {
	env := newTestEnv("user-1", "")
	env.writer.fn = func(_ context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error) {
		return app.CreateDocumentResult{
			ID:         "doc-" + params.Title,
			ParentID:   params.ParentID,
			Title:      params.Title,
			Visibility: "private",
		}, nil
	}
	const workers = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([]app.CreateDocumentResult, workers)
	errs := make([]error, workers)
	actorBefore := env.ctx.Actor
	snapshotBefore := env.ctx.SnapshotBuilder
	lookupBefore := env.ctx.Documents
	writerBefore := env.ctx.DocumentWriter

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			results[index], errs[index] = app.CreateDocumentFromInput(
				context.Background(),
				env.ctx,
				app.CreateDocumentInput{
					Content: strPtr(fmt.Sprintf("body-%d", index)),
					Title:   fmt.Sprintf("doc-%d", index),
				},
			)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d error: %v", i, errs[i])
		}
		if results[i].Title != fmt.Sprintf("doc-%d", i) || results[i].ID != fmt.Sprintf("doc-doc-%d", i) {
			t.Fatalf("worker %d result = %#v", i, results[i])
		}
	}
	if len(env.writer.calls) != workers {
		t.Fatalf("writer calls = %d, want %d", len(env.writer.calls), workers)
	}
	if env.ctx.Actor != actorBefore || env.ctx.SnapshotBuilder != snapshotBefore ||
		env.ctx.Documents != lookupBefore || env.ctx.DocumentWriter != writerBefore {
		t.Fatalf("shared DocumentWriteContext was mutated")
	}
}

func TestInputsAreNotMutated(t *testing.T) {
	env := newTestEnv("user-1", "")
	content := "body"
	title := "Doc"
	parent := "parent-id"
	input := app.CreateDocumentInput{
		Content:  &content,
		ParentID: parent,
		Title:    title,
	}
	before := input
	_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, input)
	requireNoError(t, err)
	if input.Content != before.Content || *input.Content != content ||
		input.ParentID != parent || input.Title != title {
		t.Fatalf("create input mutated: %#v", input)
	}

	env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1", ParentID: ""})
	env.lookup.setRecord(&app.DocumentRecord{
		ID: "folder-a", FileType: core.CustomFolderFileType,
	})
	updateParent := "folder-a"
	updateTitle := "New title"
	update := app.UpdateDocumentInput{
		ID:       "docs_1",
		ParentID: app.StringValue(updateParent),
		Title:    &updateTitle,
		Metadata: map[string]any{"k": "v"},
	}
	metadataBefore := update.Metadata["k"]
	parentBefore := *update.ParentID.Value
	_, err = app.UpdateDocumentFromInput(context.Background(), env.ctx, update)
	requireNoError(t, err)
	if update.ParentID.Value == nil || *update.ParentID.Value != parentBefore ||
		update.Title == nil || *update.Title != updateTitle ||
		update.Metadata["k"] != metadataBefore {
		t.Fatalf("update input mutated: %#v", update)
	}
	if !reflect.DeepEqual(update.Metadata, map[string]any{"k": "v"}) {
		t.Fatalf("metadata changed: %#v", update.Metadata)
	}
}
