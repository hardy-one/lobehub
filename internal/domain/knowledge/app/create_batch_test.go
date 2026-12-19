package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestCreateDocumentsFromInputEmptyBatch(t *testing.T) {
	env := newTestEnv("alice", "")
	results, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, nil)
	requireNoError(t, err)
	if results == nil || len(results) != 0 {
		t.Fatalf("results = %#v, want non-nil empty slice", results)
	}
	if len(env.writer.calls) != 0 {
		t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
	}
}

func TestCreateDocumentsFromInputPersonalSuccessAndSlugResolution(t *testing.T) {
	env := newTestEnv("alice", "")
	env.lookup.setSlug("folder-slug", &app.DocumentRecord{
		ID:       "docs_folder",
		FileType: core.CustomFolderFileType,
	})
	env.lookup.setRecord(&app.DocumentRecord{
		ID:       "docs_folder",
		FileType: core.CustomFolderFileType,
	})
	env.writer.fn = func(_ context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error) {
		return app.CreateDocumentResult{
			ID:         "docs_" + params.Title,
			ParentID:   params.ParentID,
			Title:      params.Title,
			Visibility: "public",
		}, nil
	}

	inputs := []app.CreateDocumentInput{
		{
			Content:  strPtr("# First\nbody one"),
			ParentID: "folder-slug",
			Slug:     strPtr("first-slug"),
			Title:    "First",
		},
		{
			Content:    strPtr("second body"),
			EditorData: strPtr(`{"root":{"type":"root","children":[{"type":"paragraph"}]}}`),
			FileType:   strPtr(core.CustomDocumentFileType),
			ParentID:   "docs_folder",
			Title:      "Second",
		},
	}

	results, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, inputs)
	requireNoError(t, err)
	if len(results) != 2 || results[0].ID != "docs_First" || results[1].ID != "docs_Second" {
		t.Fatalf("results = %+v", results)
	}

	// Both parent values go through findBySlug, matching the baseline; only the
	// first one matches a slug and is rewritten to the folder id.
	if !reflect.DeepEqual(env.lookup.findSlugCalls, []string{"folder-slug", "docs_folder"}) {
		t.Fatalf("FindBySlug calls = %v", env.lookup.findSlugCalls)
	}
	if len(env.writer.calls) != 2 {
		t.Fatalf("writer calls = %d, want 2", len(env.writer.calls))
	}
	first := env.writer.calls[0]
	if first.ParentID != "docs_folder" {
		t.Fatalf("first parentId = %q, want docs_folder", first.ParentID)
	}
	assertStringPtrEqual(t, "first content", first.Content, "body one")
	if first.Slug == nil || *first.Slug != "first-slug" {
		t.Fatalf("first slug = %v, want first-slug", first.Slug)
	}
	if !reflect.DeepEqual(env.snapshot.calls, []string{"body one"}) {
		t.Fatalf("snapshot calls = %v, want [body one]", env.snapshot.calls)
	}

	second := env.writer.calls[1]
	if second.ParentID != "docs_folder" {
		t.Fatalf("second parentId = %q, want docs_folder", second.ParentID)
	}
	if second.EditorData == nil {
		t.Fatalf("second editorData = nil, want parsed client editorData")
	}
	if len(env.permissionRemover.calls) != 0 {
		t.Fatalf("personal batch removed permissions")
	}
	// Personal parent guard validates the folder without a workspace resource-meta lookup.
	if len(env.meta.calls) != 0 {
		t.Fatalf("resource meta calls = %v, want none in personal scope", env.meta.calls)
	}
}

func TestCreateDocumentsFromInputWorkspaceSuccessAndDedupedGuards(t *testing.T) {
	env := newTestEnv("alice", "ws_1")
	env.lookup.setRecord(&app.DocumentRecord{
		ID:              "docs_folder",
		FileType:        core.CustomFolderFileType,
		KnowledgeBaseID: "kb_1",
	})
	env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "docs_folder")] = &app.ResourceMeta{
		UserID:      "alice",
		Visibility:  "public",
		WorkspaceID: "ws_1",
	}
	env.writer.fn = func(_ context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error) {
		visibility := "public"
		if params.Visibility != nil {
			visibility = *params.Visibility
		}
		return app.CreateDocumentResult{
			ID:              "docs_" + params.Title,
			KnowledgeBaseID: params.KnowledgeBaseID,
			ParentID:        params.ParentID,
			Title:           params.Title,
			Visibility:      visibility,
		}, nil
	}

	inputs := []app.CreateDocumentInput{
		{
			Content:         strPtr("one"),
			KnowledgeBaseID: "kb_1",
			ParentID:        "docs_folder",
			Title:           "One",
			Visibility:      strPtr("public"),
		},
		{
			Content:         strPtr("two"),
			KnowledgeBaseID: "kb_1",
			ParentID:        "docs_folder",
			Title:           "Two",
			Visibility:      strPtr("private"),
		},
		{
			Content: strPtr("three"),
			Title:   "Three",
		},
	}

	results, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, inputs)
	requireNoError(t, err)
	if len(results) != 3 {
		t.Fatalf("results len = %d, want 3", len(results))
	}

	// Parent guard and KB browsability are deduplicated across the batch.
	if !reflect.DeepEqual(env.kb.browsableCalls, []string{"kb_1"}) {
		t.Fatalf("browsable calls = %v, want [kb_1]", env.kb.browsableCalls)
	}
	if len(env.meta.calls) != 1 || env.meta.calls[0].ResourceID != "docs_folder" {
		t.Fatalf("resource meta calls = %+v, want one docs_folder lookup", env.meta.calls)
	}
	if len(env.kb.restrictedCalls) != 1 ||
		!reflect.DeepEqual(env.kb.restrictedCalls[0], []string{"docs_folder"}) {
		t.Fatalf("restricted calls = %v, want [[docs_folder]]", env.kb.restrictedCalls)
	}

	// Workspace access is seeded only for non-private created documents, in order.
	if len(env.permissions.calls) != 2 {
		t.Fatalf("SetAccessLevel calls = %d, want 2", len(env.permissions.calls))
	}
	wantAccess := []app.SetAccessLevelParams{
		{
			WorkspaceID:  "ws_1",
			ResourceType: app.ResourceTypeDocument,
			ResourceID:   "docs_One",
			AccessLevel:  app.DefaultDocumentAccessLevel,
			CreatedBy:    "alice",
		},
		{
			WorkspaceID:  "ws_1",
			ResourceType: app.ResourceTypeDocument,
			ResourceID:   "docs_Three",
			AccessLevel:  app.DefaultDocumentAccessLevel,
			CreatedBy:    "alice",
		},
	}
	if !reflect.DeepEqual(env.permissions.calls, wantAccess) {
		t.Fatalf("SetAccessLevel calls = %+v, want %+v", env.permissions.calls, wantAccess)
	}
}

func TestCreateDocumentsFromInputPreflightFailuresLeaveZeroWrites(t *testing.T) {
	validInput := func(title string) app.CreateDocumentInput {
		return app.CreateDocumentInput{Content: strPtr("body"), Title: title}
	}

	t.Run("invalid editorData in a later document", func(t *testing.T) {
		env := newTestEnv("alice", "")
		inputs := []app.CreateDocumentInput{
			validInput("One"),
			{Content: strPtr("two"), EditorData: strPtr("{not-json"), Title: "Two"},
		}
		_, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, inputs)
		requireErrorKind(t, err, app.ErrorKindBadRequest)
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("character limit refusal on a later document", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		checks := 0
		env.ctx.CharLimitChecker = core.DocumentCharLimitCheckerFunc(
			func(_ context.Context, params core.CheckDocumentCharLimitParams) (core.CheckDocumentCharLimitResult, error) {
				checks++
				if checks == 2 {
					return core.CheckDocumentCharLimitResult{Allowed: false, Limit: 3, Plan: "free"}, nil
				}
				return core.CheckDocumentCharLimitResult{Allowed: true}, nil
			},
		)
		inputs := []app.CreateDocumentInput{
			{Content: strPtr("one"), Title: "One"},
			{Content: strPtr("longer body"), Title: "Two"},
		}
		_, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, inputs)
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if _, ok := appErr.Data().(core.DocumentCharLimitErrorData); !ok {
			t.Fatalf("limit error data = %#v", appErr.Data())
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
		if len(env.permissions.calls) != 0 {
			t.Fatalf("SetAccessLevel calls = %d, want 0", len(env.permissions.calls))
		}
	})

	t.Run("workspace parent invisible to caller", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		inputs := []app.CreateDocumentInput{
			validInput("One"),
			{Content: strPtr("two"), ParentID: "docs_hidden", Title: "Two"},
		}
		_, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, inputs)
		requireErrorKind(t, err, app.ErrorKindNotFound)
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("parent in another knowledge base or not a folder", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.lookup.setRecord(&app.DocumentRecord{
			ID:              "docs_leaf",
			FileType:        core.CustomDocumentFileType,
			KnowledgeBaseID: "kb_other",
		})
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "docs_leaf")] = &app.ResourceMeta{
			UserID: "alice", Visibility: "public", WorkspaceID: "ws_1",
		}
		input := app.CreateDocumentInput{
			Content:         strPtr("body"),
			KnowledgeBaseID: "kb_1",
			ParentID:        "docs_leaf",
			Title:           "Child",
		}
		_, err := app.CreateDocumentsFromInput(
			context.Background(),
			env.ctx,
			[]app.CreateDocumentInput{input},
		)
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != string(core.DocumentParentOutsideKnowledgeBase) {
			t.Fatalf("message = %q, want %s", appErr.Message(), core.DocumentParentOutsideKnowledgeBase)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("restricted parent content", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_folder", FileType: core.CustomFolderFileType})
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "docs_folder")] = &app.ResourceMeta{
			UserID: "alice", Visibility: "public", WorkspaceID: "ws_1",
		}
		env.kb.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")
		_, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, []app.CreateDocumentInput{
			{Content: strPtr("body"), ParentID: "docs_folder", Title: "Child"},
		})
		requireErrorKind(t, err, app.ErrorKindForbidden)
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("knowledge base not browsable", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.kb.browsableErr = app.NewForbiddenError("You do not have permission to view this resource")
		_, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, []app.CreateDocumentInput{
			{Content: strPtr("body"), KnowledgeBaseID: "kb_restricted", Title: "Doc"},
		})
		requireErrorKind(t, err, app.ErrorKindForbidden)
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("nil lookup is required when inputs name a parent", func(t *testing.T) {
		env := newTestEnv("alice", "")
		env.ctx.Documents = nil
		_, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, []app.CreateDocumentInput{
			{Content: strPtr("body"), ParentID: "docs_folder", Title: "Child"},
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
	})
}

func TestCreateDocumentsFromInputPartialFailureAndPermissionSeeding(t *testing.T) {
	t.Run("writer failure after an earlier create keeps earlier row and seeds no access", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		calls := 0
		env.writer.fn = func(_ context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error) {
			calls++
			if calls == 2 {
				return app.CreateDocumentResult{}, app.NewNotFoundError("Knowledge base not found: kb_missing")
			}
			return app.CreateDocumentResult{
				ID:         "docs_first",
				Title:      params.Title,
				Visibility: "public",
			}, nil
		}
		_, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, []app.CreateDocumentInput{
			{Content: strPtr("one"), Title: "One"},
			{Content: strPtr("two"), KnowledgeBaseID: "kb_missing", Title: "Two"},
		})
		appErr := requireErrorKind(t, err, app.ErrorKindNotFound)
		if appErr.Message() != "Knowledge base not found: kb_missing" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if len(env.writer.calls) != 2 {
			t.Fatalf("writer calls = %d, want 2 (partial writes are not rolled back)", len(env.writer.calls))
		}
		if len(env.permissions.calls) != 0 {
			t.Fatalf("SetAccessLevel calls = %d, want 0 after create failure", len(env.permissions.calls))
		}
	})

	t.Run("access seeding failure surfaces after all rows were created", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.permissions.err = errors.New("permission store unavailable")
		env.writer.fn = func(_ context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error) {
			return app.CreateDocumentResult{
				ID:         "docs_" + params.Title,
				Title:      params.Title,
				Visibility: "public",
			}, nil
		}
		_, err := app.CreateDocumentsFromInput(context.Background(), env.ctx, []app.CreateDocumentInput{
			{Content: strPtr("one"), Title: "One"},
			{Content: strPtr("two"), Title: "Two"},
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if len(env.writer.calls) != 2 {
			t.Fatalf("writer calls = %d, want 2", len(env.writer.calls))
		}
		if len(env.permissions.calls) != 1 {
			t.Fatalf("SetAccessLevel calls = %d, want 1 before failing", len(env.permissions.calls))
		}
	})
}

func TestCreateDocumentsFromInputConfigAndCancellation(t *testing.T) {
	env := newTestEnv("alice", "ws_1")
	input := []app.CreateDocumentInput{{Content: strPtr("body"), Title: "One"}}

	_, err := app.CreateDocumentsFromInput(context.Background(), nil, input)
	requireErrorKind(t, err, app.ErrorKindInternal)

	noWriter := *env.ctx
	noWriter.DocumentWriter = nil
	_, err = app.CreateDocumentsFromInput(context.Background(), &noWriter, input)
	requireErrorKind(t, err, app.ErrorKindInternal)

	noPermissions := *env.ctx
	noPermissions.ResourcePermissions = nil
	_, err = app.CreateDocumentsFromInput(context.Background(), &noPermissions, input)
	requireErrorKind(t, err, app.ErrorKindInternal)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := app.CreateDocumentsFromInput(canceled, env.ctx, input); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error = %v, want context.Canceled", err)
	}
	if len(env.writer.calls) != 0 {
		t.Fatalf("canceled call reached writer")
	}
}
