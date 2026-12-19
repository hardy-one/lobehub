package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

func TestCreateInsideFolderBySlug(t *testing.T) {
	env := newTestEnv("user-1", "")
	env.lookup.setSlug("meeting-minutes", &app.DocumentRecord{ID: "folder-id"})

	result, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
		Content:  strPtr("# Weekly sync"),
		ParentID: "meeting-minutes",
		Title:    "Weekly sync",
	})
	requireNoError(t, err)
	if result.ID != "doc-new" {
		t.Fatalf("result.ID = %q, want doc-new", result.ID)
	}
	if len(env.writer.calls) != 1 {
		t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
	}
	params := env.writer.calls[0]
	if params.ParentID != "folder-id" {
		t.Fatalf("writer parentId = %q, want folder-id", params.ParentID)
	}
	if !reflect.DeepEqual(params.EditorData, env.snapshot.result.EditorData) {
		t.Fatalf("writer editorData = %#v, want %#v", params.EditorData, env.snapshot.result.EditorData)
	}
	assertStringPtrEqual(t, "writer content", params.Content, "")
	if got := env.lookup.findSlugCalls; !reflect.DeepEqual(got, []string{"meeting-minutes"}) {
		t.Fatalf("findBySlug calls = %v, want [meeting-minutes]", got)
	}
	if len(env.lookup.findIDCalls) != 0 {
		t.Fatalf("findById calls = %v, want none", env.lookup.findIDCalls)
	}
	if len(env.permissions.calls) != 0 {
		t.Fatalf("permission calls = %d, want 0 in personal scope", len(env.permissions.calls))
	}
	if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{
		"FindBySlug:meeting-minutes",
		"Snapshot:",
		"CreateDocument:Weekly sync",
	}) {
		t.Fatalf("call order = %v", got)
	}
}

func TestCreateInsideFolderByID(t *testing.T) {
	env := newTestEnv("user-1", "")

	result, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
		ParentID: "folder-id",
		Title:    "Weekly sync",
	})
	requireNoError(t, err)
	if result.ParentID != "folder-id" {
		t.Fatalf("result.ParentID = %q, want folder-id", result.ParentID)
	}
	if len(env.writer.calls) != 1 || env.writer.calls[0].ParentID != "folder-id" {
		t.Fatalf("writer parentId = %#v, want folder-id", env.writer.calls)
	}
	if got := env.lookup.findSlugCalls; !reflect.DeepEqual(got, []string{"folder-id"}) {
		t.Fatalf("findBySlug calls = %v, want [folder-id]", got)
	}
	if env.writer.calls[0].Content != nil || env.writer.calls[0].EditorData != nil {
		t.Fatalf("writer content/editorData = %#v/%#v, want nil/nil", env.writer.calls[0].Content, env.writer.calls[0].EditorData)
	}
}

func TestCreateRefusesWorkspaceParentCallerCannotSeeBeforeWriting(t *testing.T) {
	env := newTestEnv("user-1", "ws-1")
	env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "folder-id")] = &app.ResourceMeta{
		UserID:      "someone-else",
		Visibility:  "private",
		WorkspaceID: "ws-1",
	}

	_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
		ParentID: "folder-id",
		Title:    "Weekly sync",
	})
	appErr := requireErrorKind(t, err, app.ErrorKindNotFound)
	if appErr.Message() != "Parent document not found" {
		t.Fatalf("message = %q, want Parent document not found", appErr.Message())
	}
	if len(env.writer.calls) != 0 {
		t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
	}
	if len(env.kb.restrictedCalls) != 0 {
		t.Fatalf("restricted calls = %v, want none", env.kb.restrictedCalls)
	}
	if len(env.permissions.calls) != 0 {
		t.Fatalf("permission calls = %d, want 0", len(env.permissions.calls))
	}
	if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{
		"FindBySlug:folder-id",
		"ResourceMeta:document:folder-id",
	}) {
		t.Fatalf("call order = %v", got)
	}
}

func TestCreateWorkspaceParentVisibilityMatrix(t *testing.T) {
	cases := []struct {
		name    string
		meta    *app.ResourceMeta
		wantErr bool
	}{
		{
			name:    "missing meta is not found",
			meta:    nil,
			wantErr: true,
		},
		{
			name: "other workspace is not found",
			meta: &app.ResourceMeta{
				UserID:      "user-1",
				Visibility:  "public",
				WorkspaceID: "ws-other",
			},
			wantErr: true,
		},
		{
			name: "private owned by caller is visible",
			meta: &app.ResourceMeta{
				UserID:      "user-1",
				Visibility:  "private",
				WorkspaceID: "ws-1",
			},
		},
		{
			name: "public in workspace is visible",
			meta: &app.ResourceMeta{
				UserID:      "someone-else",
				Visibility:  "public",
				WorkspaceID: "ws-1",
			},
		},
		{
			name: "null visibility in workspace is visible",
			meta: &app.ResourceMeta{
				UserID:      "someone-else",
				Visibility:  "",
				WorkspaceID: "ws-1",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv("user-1", "ws-1")
			if tc.meta != nil {
				env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "folder-id")] = tc.meta
			}
			_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
				ParentID: "folder-id",
				Title:    "Child",
			})
			if tc.wantErr {
				appErr := requireErrorKind(t, err, app.ErrorKindNotFound)
				if appErr.Message() != "Parent document not found" {
					t.Fatalf("message = %q", appErr.Message())
				}
				if len(env.writer.calls) != 0 {
					t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
				}
				return
			}
			requireNoError(t, err)
			if len(env.writer.calls) != 1 {
				t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
			}
			if len(env.kb.restrictedCalls) != 1 || !reflect.DeepEqual(env.kb.restrictedCalls[0], []string{"folder-id"}) {
				t.Fatalf("restricted calls = %v, want [[folder-id]]", env.kb.restrictedCalls)
			}
		})
	}
}

func TestCreateWorkspaceVisibleParentChecksRestrictedAndSeedsAccess(t *testing.T) {
	env := newTestEnv("user-1", "ws-1")
	env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "folder-id")] = &app.ResourceMeta{
		UserID:      "user-1",
		Visibility:  "private",
		WorkspaceID: "ws-1",
	}
	env.writer.result = &app.CreateDocumentResult{
		ID:         "doc-new",
		ParentID:   "folder-id",
		Title:      "Weekly sync",
		Visibility: "public",
	}

	result, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
		ParentID: "folder-id",
		Title:    "Weekly sync",
	})
	requireNoError(t, err)
	if result.ID != "doc-new" || result.Visibility != "public" {
		t.Fatalf("result = %#v", result)
	}
	if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{
		"FindBySlug:folder-id",
		"ResourceMeta:document:folder-id",
		"AssertRestricted:folder-id",
		"CreateDocument:Weekly sync",
		"SetAccessLevel:doc-new:edit:user-1",
	}) {
		t.Fatalf("call order = %v", got)
	}
	if len(env.permissions.calls) != 1 {
		t.Fatalf("permission calls = %d, want 1", len(env.permissions.calls))
	}
	got := env.permissions.calls[0]
	want := app.SetAccessLevelParams{
		WorkspaceID:  "ws-1",
		ResourceType: app.ResourceTypeDocument,
		ResourceID:   "doc-new",
		AccessLevel:  app.DefaultDocumentAccessLevel,
		CreatedBy:    "user-1",
	}
	if got != want {
		t.Fatalf("setAccessLevel params = %#v, want %#v", got, want)
	}
	if len(env.kb.actors) == 0 || env.kb.actors[0] != (app.Actor{UserID: "user-1", WorkspaceID: "ws-1"}) {
		t.Fatalf("kb.actors = %#v", env.kb.actors)
	}
}

func TestCreateWorkspacePrivateOrNullVisibilityAccessSeed(t *testing.T) {
	cases := []struct {
		name       string
		visibility string
		wantSeed   bool
	}{
		{name: "private skips seeding", visibility: "private", wantSeed: false},
		{name: "null visibility seeds", visibility: "", wantSeed: true},
		{name: "public seeds", visibility: "public", wantSeed: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv("user-1", "ws-1")
			env.writer.result = &app.CreateDocumentResult{
				ID:         "doc-new",
				Title:      "Doc",
				Visibility: tc.visibility,
			}
			_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
				Title: "Doc",
			})
			requireNoError(t, err)
			if tc.wantSeed {
				if len(env.permissions.calls) != 1 {
					t.Fatalf("permission calls = %d, want 1", len(env.permissions.calls))
				}
			} else if len(env.permissions.calls) != 0 {
				t.Fatalf("permission calls = %d, want 0", len(env.permissions.calls))
			}
		})
	}
}

func TestCreateKnowledgeBaseBrowsableCheck(t *testing.T) {
	t.Run("workspace checks trimmed id and propagates typed error", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.kb.browsableErr = app.NewForbiddenError("No access to knowledge base")
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "  kb-1  ",
			Title:           "Doc",
		})
		appErr := requireErrorKind(t, err, app.ErrorKindForbidden)
		if appErr.Message() != "No access to knowledge base" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
		if !reflect.DeepEqual(env.kb.browsableCalls, []string{"kb-1"}) {
			t.Fatalf("browsable calls = %v, want [kb-1]", env.kb.browsableCalls)
		}
		if len(env.kb.actors) != 1 || env.kb.actors[0] != (app.Actor{UserID: "user-1", WorkspaceID: "ws-1"}) {
			t.Fatalf("kb actor = %#v", env.kb.actors)
		}
		if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{"AssertKBBrowsable:kb-1"}) {
			t.Fatalf("call order = %v", got)
		}
	})

	t.Run("workspace passes then creates", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "kb-1",
			Title:           "Doc",
		})
		requireNoError(t, err)
		if len(env.writer.calls) != 1 {
			t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
		}
		if env.writer.calls[0].KnowledgeBaseID != "kb-1" {
			t.Fatalf("writer knowledgeBaseId = %q, want kb-1 (raw input, not trimmed)", env.writer.calls[0].KnowledgeBaseID)
		}
	})

	t.Run("personal mode skips knowledge base check", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.KnowledgeBaseAccess = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "kb-1",
			Title:           "Doc",
		})
		requireNoError(t, err)
		if len(env.writer.calls) != 1 {
			t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
		}
	})

	t.Run("blank id skips knowledge base check in workspace", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.KnowledgeBaseAccess = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "   ",
			Title:           "Doc",
		})
		requireNoError(t, err)
		if len(env.writer.calls) != 1 {
			t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
		}
	})
}

func TestCreateRestrictedKnowledgeBaseParentRejected(t *testing.T) {
	env := newTestEnv("user-1", "ws-1")
	env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "folder-id")] = &app.ResourceMeta{
		UserID:      "someone-else",
		Visibility:  "public",
		WorkspaceID: "ws-1",
	}
	env.kb.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")

	_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
		ParentID: "folder-id",
		Title:    "Doc",
	})
	appErr := requireErrorKind(t, err, app.ErrorKindForbidden)
	if appErr.Message() != "Only knowledge base managers can view this document" {
		t.Fatalf("message = %q", appErr.Message())
	}
	if len(env.writer.calls) != 0 {
		t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
	}
}

func TestCreateAssertionsPrecedeEditorDataParsing(t *testing.T) {
	t.Run("restricted parent error wins over invalid editorData", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "folder-id")] = &app.ResourceMeta{
			UserID:      "user-1",
			Visibility:  "public",
			WorkspaceID: "ws-1",
		}
		env.kb.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")

		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:    strPtr("content"),
			EditorData: strPtr("{bad json"),
			ParentID:   "folder-id",
			Title:      "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindForbidden)
		if len(env.writer.calls) != 0 || len(env.snapshot.calls) != 0 {
			t.Fatalf("writer/snapshot calls = %d/%d, want 0/0", len(env.writer.calls), len(env.snapshot.calls))
		}
	})

	t.Run("knowledge base error wins over invalid editorData", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.kb.browsableErr = app.NewForbiddenError("No access")
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			EditorData:      strPtr("{bad json"),
			KnowledgeBaseID: "kb-1",
			Title:           "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindForbidden)
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})
}

func TestCreateInvalidEditorDataJSON(t *testing.T) {
	env := newTestEnv("user-1", "")
	_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
		Content:    strPtr("hello"),
		EditorData: strPtr("{not json"),
		Title:      "Doc",
	})
	appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
	if appErr.Message() != "Invalid editorData JSON" {
		t.Fatalf("message = %q, want Invalid editorData JSON", appErr.Message())
	}
	if len(env.writer.calls) != 0 || len(env.snapshot.calls) != 0 {
		t.Fatalf("writer/snapshot calls = %d/%d, want 0/0", len(env.writer.calls), len(env.snapshot.calls))
	}
}

func TestCreateEditorDataResolution(t *testing.T) {
	t.Run("valid serialized editor data is decoded and kept", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		editorJSON := `{"root":{"type":"root","children":[{"type":"paragraph","children":[]}]}}`
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:    strPtr("raw content"),
			EditorData: strPtr(editorJSON),
			Title:      "Doc",
		})
		requireNoError(t, err)
		if len(env.snapshot.calls) != 0 {
			t.Fatalf("snapshot calls = %v, want none", env.snapshot.calls)
		}
		params := env.writer.calls[0]
		assertStringPtrEqual(t, "content", params.Content, "raw content")
		record, ok := params.EditorData.(map[string]any)
		if !ok {
			t.Fatalf("editorData type = %T, want object", params.EditorData)
		}
		root := record["root"].(map[string]any)
		if root["type"] != "root" {
			t.Fatalf("editorData root.type = %v", root["type"])
		}
	})

	t.Run("empty editorData string is treated as absent and Markdown is snapshotted", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:    strPtr("body"),
			EditorData: strPtr(""),
			Title:      "Doc",
		})
		requireNoError(t, err)
		if !reflect.DeepEqual(env.snapshot.calls, []string{"body"}) {
			t.Fatalf("snapshot calls = %v, want [body]", env.snapshot.calls)
		}
		if !reflect.DeepEqual(env.writer.calls[0].EditorData, env.snapshot.result.EditorData) {
			t.Fatalf("editorData = %#v", env.writer.calls[0].EditorData)
		}
	})

	t.Run("HTML document drops editorData", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:  strPtr("<p>hello</p>"),
			FileType: strPtr(core.HTMLDocumentFileType),
			Title:    "Doc",
		})
		requireNoError(t, err)
		params := env.writer.calls[0]
		assertStringPtrEqual(t, "content", params.Content, "<p>hello</p>")
		if params.EditorData != nil {
			t.Fatalf("editorData = %#v, want nil", params.EditorData)
		}
		if len(env.snapshot.calls) != 0 {
			t.Fatalf("snapshot calls = %v, want none", env.snapshot.calls)
		}
	})

	t.Run("folder content skips snapshot builder", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:  strPtr("folder body"),
			FileType: strPtr(core.CustomFolderFileType),
			Title:    "Folder",
		})
		requireNoError(t, err)
		if len(env.snapshot.calls) != 0 {
			t.Fatalf("snapshot calls = %v, want none", env.snapshot.calls)
		}
	})
}

func TestCreateCharacterLimit(t *testing.T) {
	validEditorJSON := `{"root":{"type":"root","children":[{"type":"paragraph"}]}}`

	t.Run("refusal maps to BAD_REQUEST with baseline message and data", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.limit.result = core.CheckDocumentCharLimitResult{Allowed: false, Limit: 5, Plan: "free"}
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:    strPtr("12345678901"),
			EditorData: strPtr(validEditorJSON),
			Title:      "Doc",
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		wantData := core.DocumentCharLimitErrorData{
			Actual: 11,
			Code:   core.DocumentCharLimitExceeded,
			Limit:  5,
			Plan:   "free",
		}
		if got := appErr.Message(); got != core.FormatDocumentCharLimitMessage(wantData) {
			t.Fatalf("message = %q, want %q", got, core.FormatDocumentCharLimitMessage(wantData))
		}
		if got, ok := appErr.Data().(core.DocumentCharLimitErrorData); !ok || got != wantData {
			t.Fatalf("data = %#v, want %#v", appErr.Data(), wantData)
		}
		var limitErr *core.DocumentCharLimitError
		if !errors.As(err, &limitErr) {
			t.Fatalf("error chain does not expose *core.DocumentCharLimitError: %v", err)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
		if len(env.limit.calls) != 1 {
			t.Fatalf("limit calls = %d, want 1", len(env.limit.calls))
		}
		got := env.limit.calls[0]
		if got.CharCount != 11 || got.Source != core.DocumentWriteSourceUser || got.UserID != "user-1" || got.WorkspaceID != nil {
			t.Fatalf("limit params = %#v", got)
		}
	})

	t.Run("workspace id is forwarded to the limit checker", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.limit.result = core.CheckDocumentCharLimitResult{Allowed: false, Limit: 1}
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:    strPtr("ab"),
			EditorData: strPtr(validEditorJSON),
			Title:      "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindBadRequest)
		got := env.limit.calls[0]
		if got.WorkspaceID == nil || *got.WorkspaceID != "ws-1" {
			t.Fatalf("workspaceId = %v, want ws-1", got.WorkspaceID)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("allowed write proceeds", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.limit.result = core.CheckDocumentCharLimitResult{Allowed: true}
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:    strPtr("body"),
			EditorData: strPtr(validEditorJSON),
			Title:      "Doc",
		})
		requireNoError(t, err)
		if len(env.writer.calls) != 1 {
			t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
		}
	})

	t.Run("checker error propagates as internal cause", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		sentinel := errors.New("quota backend down")
		env.limit.err = sentinel
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:    strPtr("body"),
			EditorData: strPtr(validEditorJSON),
			Title:      "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, sentinel) {
			t.Fatalf("error chain does not wrap sentinel: %v", err)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("nil checker uses unlimited default", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.CharLimitChecker = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:    strPtr("a very long body"),
			EditorData: strPtr(validEditorJSON),
			Title:      "Doc",
		})
		requireNoError(t, err)
		if len(env.writer.calls) != 1 {
			t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
		}
	})

	t.Run("empty content skips checker", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Title: "Doc",
		})
		requireNoError(t, err)
		if len(env.limit.calls) != 0 {
			t.Fatalf("limit calls = %d, want 0", len(env.limit.calls))
		}
	})
}

func TestCreatePortAndInputGuards(t *testing.T) {
	t.Run("nil write context", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.CreateDocumentFromInput(context.Background(), nil, app.CreateDocumentInput{Title: "Doc"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrDocumentWriteContextRequired) {
			t.Fatalf("error = %v, want ErrDocumentWriteContextRequired", err)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("unexpected calls")
		}
	})

	t.Run("nil document writer", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.DocumentWriter = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{Title: "Doc"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrDocumentWriterRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("workspace requires resource permission writer", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.ResourcePermissions = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{Title: "Doc"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrResourcePermissionRequired) {
			t.Fatalf("error = %v", err)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("parent requires lookup", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.Documents = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			ParentID: "folder-id",
			Title:    "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrDocumentLookupRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("workspace parent requires resource meta reader", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.ResourceMeta = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			ParentID: "folder-id",
			Title:    "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrResourceMetaReaderRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("workspace parent restricted check requires knowledge base access", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "folder-id")] = &app.ResourceMeta{
			UserID:      "user-1",
			Visibility:  "public",
			WorkspaceID: "ws-1",
		}
		env.ctx.KnowledgeBaseAccess = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			ParentID: "folder-id",
			Title:    "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrKnowledgeBaseAccessRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("workspace KB create requires knowledge base access", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.KnowledgeBaseAccess = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "kb-1",
			Title:           "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrKnowledgeBaseAccessRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("markdown content requires snapshot builder", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.SnapshotBuilder = nil
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content: strPtr("hello"),
			Title:   "Doc",
		})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, core.ErrMarkdownSnapshotBuilderRequired) {
			t.Fatalf("error = %v, want ErrMarkdownSnapshotBuilderRequired", err)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})

	t.Run("nil context defaults to background", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		_, err := app.CreateDocumentFromInput(nil, env.ctx, app.CreateDocumentInput{Title: "Doc"})
		requireNoError(t, err)
		if len(env.writer.calls) != 1 {
			t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
		}
	})
}

func TestCreateContextCancellation(t *testing.T) {
	t.Run("pre-canceled context stops before ports", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := app.CreateDocumentFromInput(ctx, env.ctx, app.CreateDocumentInput{
			ParentID: "folder-id",
			Title:    "Doc",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.rec.snapshot()) != 0 || len(env.writer.calls) != 0 {
			t.Fatalf("calls = %v, writer = %d", env.rec.snapshot(), len(env.writer.calls))
		}
	})

	t.Run("cancellation during slug lookup stops before writer", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		env.lookup.onFindSlug = func(context.Context, string) { cancel() }
		_, err := app.CreateDocumentFromInput(ctx, env.ctx, app.CreateDocumentInput{
			ParentID: "folder-slug",
			Title:    "Doc",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
		if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{"FindBySlug:folder-slug"}) {
			t.Fatalf("calls = %v", got)
		}
	})

	t.Run("cancellation during snapshot stops before writer", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		env.snapshot.onCall = func(context.Context, string) { cancel() }
		_, err := app.CreateDocumentFromInput(ctx, env.ctx, app.CreateDocumentInput{
			Content: strPtr("hello"),
			Title:   "Doc",
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.writer.calls) != 0 {
			t.Fatalf("writer calls = %d, want 0", len(env.writer.calls))
		}
	})
}

func TestCreatePortErrorsAndIdentity(t *testing.T) {
	t.Run("generic port error becomes internal with cause", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		sentinel := errors.New("db unavailable")
		env.writer.err = sentinel
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{Title: "Doc"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, sentinel) {
			t.Fatalf("error chain does not wrap sentinel: %v", err)
		}
	})

	t.Run("typed writer error is preserved", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.writer.err = app.NewConflictError("Document is being edited by another user")
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{Title: "Doc"})
		appErr := requireErrorKind(t, err, app.ErrorKindConflict)
		if appErr.Message() != "Document is being edited by another user" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})

	t.Run("setAccessLevel failure is internal and returns no document", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.writer.result = &app.CreateDocumentResult{ID: "doc-new", Title: "Doc", Visibility: "public"}
		sentinel := errors.New("permission row failed")
		env.permissions.err = sentinel
		result, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{Title: "Doc"})
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, sentinel) {
			t.Fatalf("error chain = %v", err)
		}
		if result.ID != "" {
			t.Fatalf("result = %#v, want zero", result)
		}
	})

	t.Run("identity and workspace come from context actor", func(t *testing.T) {
		env := newTestEnv("user-42", "ws-9")
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "parent-1")] = &app.ResourceMeta{
			UserID:      "user-42",
			Visibility:  "private",
			WorkspaceID: "ws-9",
		}
		env.writer.result = &app.CreateDocumentResult{ID: "doc-1", Title: "Doc", Visibility: "public"}
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			Content:         strPtr("body"),
			ParentID:        "parent-1",
			KnowledgeBaseID: "kb-1",
			Title:           "Doc",
		})
		requireNoError(t, err)
		if len(env.kb.browsableCalls) != 1 || env.kb.browsableCalls[0] != "kb-1" {
			t.Fatalf("browsable calls = %v", env.kb.browsableCalls)
		}
		for _, actor := range env.kb.actors {
			if actor != (app.Actor{UserID: "user-42", WorkspaceID: "ws-9"}) {
				t.Fatalf("kb actor = %#v", actor)
			}
		}
		if got := env.permissions.calls[0]; got.CreatedBy != "user-42" || got.WorkspaceID != "ws-9" {
			t.Fatalf("permission params = %#v", got)
		}
		if got := env.limit.calls[0]; got.UserID != "user-42" || got.WorkspaceID == nil || *got.WorkspaceID != "ws-9" {
			t.Fatalf("limit params = %#v", got)
		}
	})
}

func TestCreateDelegatesLibraryParentGuardToWriter(t *testing.T) {
	// The baseline create path runs assertValidDocumentParent inside
	// DocumentService.createDocument (the writer boundary). These scenarios
	// mirror index.createParent.test.ts: a fake writer delegates to core
	// AssertValidDocumentParent and the app layer propagates the refusal
	// unchanged before seeding any permission row.
	newEnvWithWriterGuard := func(catalog map[string]*app.DocumentRecord) *testEnv {
		env := newTestEnv("user-1", "ws-1")
		for _, record := range catalog {
			env.lookup.setRecord(record)
		}
		env.writer.fn = func(
			ctx context.Context,
			params app.CreateDocumentParams,
		) (app.CreateDocumentResult, error) {
			if params.ParentID != "" {
				if err := core.AssertValidDocumentParent(
					ctx,
					coreLookupAdapter{lookup: env.lookup},
					core.DocumentParentInput{
						FileBacked:      false,
						KnowledgeBaseID: params.KnowledgeBaseID,
						ParentID:        params.ParentID,
					},
				); err != nil {
					return app.CreateDocumentResult{}, err
				}
			}
			return app.CreateDocumentResult{
				ID:              "doc-1",
				ParentID:        params.ParentID,
				KnowledgeBaseID: params.KnowledgeBaseID,
				Title:           params.Title,
				Visibility:      "private",
			}, nil
		}
		return env
	}

	t.Run("files a library child under a folder", func(t *testing.T) {
		env := newEnvWithWriterGuard(map[string]*app.DocumentRecord{
			"parent-1": {ID: "parent-1", FileType: core.CustomFolderFileType, KnowledgeBaseID: "kb-1"},
		})
		// Personal-scope-like parent check is avoided by using the writer guard
		// directly: give the parent workspace meta so the app-level visibility
		// guard passes too.
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "parent-1")] = &app.ResourceMeta{
			UserID: "user-1", Visibility: "public", WorkspaceID: "ws-1",
		}
		result, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "kb-1",
			ParentID:        "parent-1",
			Title:           "Child",
		})
		requireNoError(t, err)
		if result.ParentID != "parent-1" || result.ID != "doc-1" {
			t.Fatalf("result = %#v", result)
		}
		if len(env.writer.calls) != 1 {
			t.Fatalf("writer calls = %d, want 1", len(env.writer.calls))
		}
	})

	t.Run("missing parent refused before any write", func(t *testing.T) {
		env := newEnvWithWriterGuard(map[string]*app.DocumentRecord{})
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "missing-parent")] = &app.ResourceMeta{
			UserID: "user-1", Visibility: "public", WorkspaceID: "ws-1",
		}
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "kb-1",
			ParentID:        "missing-parent",
			Title:           "Child",
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "DOCUMENT_PARENT_NOT_FOUND" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if len(env.permissions.calls) != 0 {
			t.Fatalf("permission calls = %d, want 0", len(env.permissions.calls))
		}
	})

	t.Run("parent from another library refused", func(t *testing.T) {
		env := newEnvWithWriterGuard(map[string]*app.DocumentRecord{
			"parent-2": {ID: "parent-2", FileType: core.CustomFolderFileType, KnowledgeBaseID: "kb-2"},
		})
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "parent-2")] = &app.ResourceMeta{
			UserID: "user-1", Visibility: "public", WorkspaceID: "ws-1",
		}
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "kb-1",
			ParentID:        "parent-2",
			Title:           "Child",
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "DOCUMENT_PARENT_OUTSIDE_KNOWLEDGE_BASE" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})

	t.Run("page as parent of library child refused", func(t *testing.T) {
		env := newEnvWithWriterGuard(map[string]*app.DocumentRecord{
			"page-1": {ID: "page-1", FileType: core.CustomDocumentFileType, KnowledgeBaseID: "kb-1"},
		})
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "page-1")] = &app.ResourceMeta{
			UserID: "user-1", Visibility: "public", WorkspaceID: "ws-1",
		}
		_, err := app.CreateDocumentFromInput(context.Background(), env.ctx, app.CreateDocumentInput{
			KnowledgeBaseID: "kb-1",
			ParentID:        "page-1",
			Title:           "Child",
		})
		appErr := requireErrorKind(t, err, app.ErrorKindBadRequest)
		if appErr.Message() != "DOCUMENT_PARENT_NOT_FOLDER" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})
}
