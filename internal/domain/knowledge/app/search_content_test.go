package app_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

func TestGetFileContentsReadsDocumentsDirectly(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.documents.byID["docs_abc"] = &app.SearchDocumentRecord{
		ID:       "docs_abc",
		Title:    "Title",
		Filename: "note.md",
		Content:  strPtr("# Title\n\nBody."),
		Metadata: map[string]any{"tag": "note", "originalCharCount": float64(40)},
	}

	result, err := env.service("user-1", "").GetFileContents(context.Background(), []string{"docs_abc"})
	requireNoError(t, err)
	if len(result) != 1 {
		t.Fatalf("results = %#v", result)
	}
	item := result[0]
	if item.Content != "# Title\n\nBody." ||
		item.FileID != "docs_abc" ||
		item.Filename != "Title" ||
		item.Error != "" ||
		item.Metadata["tag"] != "note" {
		t.Fatalf("item = %#v", item)
	}
	if item.OriginalCharCount == nil || *item.OriginalCharCount != 40 {
		t.Fatalf("originalCharCount = %#v", item.OriginalCharCount)
	}
	if item.Preview != "# Title\n\nBody." || item.TotalCharCount != 14 || item.TotalLineCount != 3 {
		t.Fatalf("preview/counts = %q/%d/%d", item.Preview, item.TotalCharCount, item.TotalLineCount)
	}
	if len(env.files.calls) != 0 {
		t.Fatalf("file store calls = %#v", env.files.calls)
	}
	if len(env.documents.findIDCalls) != 1 || env.documents.findIDCalls[0].ID != "docs_abc" {
		t.Fatalf("findById calls = %#v", env.documents.findIDCalls)
	}
	wantScope := app.SearchScope{UserID: "user-1"}
	if env.documents.findIDCalls[0].Scope != wantScope {
		t.Fatalf("findById scope = %#v, want %#v", env.documents.findIDCalls[0].Scope, wantScope)
	}
	if len(env.documents.revokedCalls) != 1 {
		t.Fatalf("revoked calls = %#v", env.documents.revokedCalls)
	}
	revokedCall := env.documents.revokedCalls[0]
	if revokedCall.Scope != wantScope || len(revokedCall.IDs) != 1 || revokedCall.IDs[0] != "docs_abc" {
		t.Fatalf("revoked call = %#v", revokedCall)
	}
}

func TestGetFileContentsFileBackedPlaceholderReadsBackingFile(t *testing.T) {
	placeholder := &app.SearchDocumentRecord{
		ID:         "docs_sq6UdPi9clb74C4e",
		Title:      "product-spec.md",
		Filename:   "product-spec.md",
		Content:    strPtr(""),
		SourceType: "file",
		FileID:     "file_RievR3MzZrMG",
		FileType:   "text/markdown",
	}

	t.Run("parses through the underlying file", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.documents.byID[placeholder.ID] = placeholder
		env.files.byID[placeholder.FileID] = &app.SearchFileRecord{
			ID:   placeholder.FileID,
			Name: "product-spec.md",
		}
		env.parser.results[placeholder.FileID] = &app.ParsedFileDocument{
			Content:  strPtr("# Product Spec\n\nShip the uploader."),
			Metadata: map[string]any{"pages": float64(2)},
		}

		result, err := env.service("user-1", "").GetFileContents(context.Background(), []string{placeholder.ID})
		requireNoError(t, err)
		if len(result) != 1 {
			t.Fatalf("results = %#v", result)
		}
		item := result[0]
		if item.FileID != placeholder.ID ||
			item.Filename != "product-spec.md" ||
			item.Content != "# Product Spec\n\nShip the uploader." ||
			item.Error != "" ||
			item.TotalCharCount != 34 {
			t.Fatalf("item = %#v", item)
		}
		if item.Metadata["pages"] != float64(2) {
			t.Fatalf("metadata = %#v", item.Metadata)
		}
		if len(env.files.calls) != 1 || env.files.calls[0].FileID != placeholder.FileID {
			t.Fatalf("file calls = %#v", env.files.calls)
		}
		if len(env.documents.findFileCalls) != 1 || env.documents.findFileCalls[0].ID != placeholder.FileID {
			t.Fatalf("findByFileId calls = %#v", env.documents.findFileCalls)
		}
		if len(env.parser.calls) != 1 || env.parser.calls[0].FileID != placeholder.FileID {
			t.Fatalf("parser calls = %#v", env.parser.calls)
		}
	})

	t.Run("reuses an existing parse cache", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.documents.byID[placeholder.ID] = placeholder
		env.files.byID[placeholder.FileID] = &app.SearchFileRecord{
			ID:   placeholder.FileID,
			Name: "product-spec.md",
		}
		env.documents.byFileID[placeholder.FileID] = &app.SearchDocumentRecord{
			ID:      "docs_cached",
			Content: strPtr("cached parse"),
		}

		result, err := env.service("user-1", "").GetFileContents(context.Background(), []string{placeholder.ID})
		requireNoError(t, err)
		if len(env.parser.calls) != 0 {
			t.Fatalf("parser calls = %#v", env.parser.calls)
		}
		if result[0].Content != "cached parse" || result[0].TotalCharCount != 12 || result[0].Error != "" {
			t.Fatalf("result = %#v", result[0])
		}
	})

	t.Run("edited docs row pointing at a file is not a placeholder", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		edited := *placeholder
		edited.Content = strPtr("hand-written notes")
		edited.FileType = app.CustomDocumentFileType
		env.documents.byID[placeholder.ID] = &edited

		result, err := env.service("user-1", "").GetFileContents(context.Background(), []string{placeholder.ID})
		requireNoError(t, err)
		if result[0].Content != "hand-written notes" || result[0].Error != "" {
			t.Fatalf("result = %#v", result[0])
		}
		if len(env.files.calls) != 0 {
			t.Fatalf("file store calls = %#v", env.files.calls)
		}
	})

	t.Run("custom document type is never a placeholder", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		doc := *placeholder
		doc.FileType = app.CustomDocumentFileType
		env.documents.byID[placeholder.ID] = &doc

		result, err := env.service("user-1", "").GetFileContents(context.Background(), []string{placeholder.ID})
		requireNoError(t, err)
		if result[0].Error != "" || result[0].Content != "" || result[0].Filename != "product-spec.md" {
			t.Fatalf("result = %#v", result[0])
		}
		if len(env.files.calls) != 0 {
			t.Fatalf("file store calls = %#v", env.files.calls)
		}
	})
}

func TestGetFileContentsRejectsRevokedAgentDocuments(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.documents.byID["docs_deleted"] = &app.SearchDocumentRecord{
		ID:      "docs_deleted",
		Title:   "rules",
		Content: strPtr("STANDING RULE: reply with RULE-ACTIVE"),
	}
	env.documents.revoked = []string{"docs_deleted"}

	result, err := env.service("user-1", "").GetFileContents(
		context.Background(),
		[]string{"docs_deleted"},
	)
	requireNoError(t, err)
	want := app.FileContentResult{
		Content:  "",
		Error:    "Document not found",
		FileID:   "docs_deleted",
		Filename: "Unknown document docs_deleted",
	}
	if len(result) != 1 {
		t.Fatalf("result = %#v", result)
	}
	assertFileContentEqual(t, result[0], want)
	if len(env.documents.revokedCalls) != 1 {
		t.Fatalf("revoked calls = %#v", env.documents.revokedCalls)
	}
	if len(env.files.calls) != 0 {
		t.Fatalf("files calls = %#v", env.files.calls)
	}

	// The revoked lookup is batched for every docs_* id, skipping file ids.
	env.documents.revokedCalls = nil
	env.documents.byID["docs_keep"] = &app.SearchDocumentRecord{
		ID:      "docs_keep",
		Title:   "keep",
		Content: strPtr("keep"),
	}
	env.files.byID["file_b"] = &app.SearchFileRecord{ID: "file_b", Name: "b.pdf"}
	env.documents.byFileID["file_b"] = &app.SearchDocumentRecord{Content: strPtr("file body")}
	_, err = env.service("user-1", "").GetFileContents(
		context.Background(),
		[]string{"docs_deleted", "file_b", "docs_keep"},
	)
	requireNoError(t, err)
	if len(env.documents.revokedCalls) != 1 {
		t.Fatalf("revoked calls = %#v", env.documents.revokedCalls)
	}
	gotIDs := env.documents.revokedCalls[0].IDs
	if len(gotIDs) != 2 || gotIDs[0] != "docs_deleted" || gotIDs[1] != "docs_keep" {
		t.Fatalf("revoked ids = %#v", gotIDs)
	}
}

func TestGetFileContentsMissingDocument(t *testing.T) {
	env := newSearchEnv("user-1", "")
	result, err := env.service("user-1", "").GetFileContents(
		context.Background(),
		[]string{"docs_missing"},
	)
	requireNoError(t, err)
	want := app.FileContentResult{
		Content:  "",
		Error:    "Document not found",
		FileID:   "docs_missing",
		Filename: "Unknown document docs_missing",
	}
	if len(result) != 1 {
		t.Fatalf("result = %#v", result)
	}
	assertFileContentEqual(t, result[0], want)
	if len(env.files.calls) != 0 || len(env.documents.findIDCalls) != 1 {
		t.Fatalf("calls = files:%d findById:%d", len(env.files.calls), len(env.documents.findIDCalls))
	}
}

func TestGetFileContentsReadsParsedFileCacheAndParsesOnMiss(t *testing.T) {
	t.Run("cache hit via findByFileId", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.files.byID["file_xyz"] = &app.SearchFileRecord{ID: "file_xyz", Name: "doc.pdf"}
		env.documents.byFileID["file_xyz"] = &app.SearchDocumentRecord{
			Content:  strPtr("parsed body"),
			Metadata: map[string]any{"pages": float64(2)},
		}

		result, err := env.service("user-1", "").GetFileContents(
			context.Background(),
			[]string{"file_xyz"},
		)
		requireNoError(t, err)
		item := result[0]
		if item.Content != "parsed body" ||
			item.FileID != "file_xyz" ||
			item.Filename != "doc.pdf" ||
			item.Error != "" ||
			item.Metadata["pages"] != float64(2) ||
			item.OriginalCharCount != nil {
			t.Fatalf("item = %#v", item)
		}
		if len(env.parser.calls) != 0 {
			t.Fatalf("parser calls = %#v", env.parser.calls)
		}
		if len(env.documents.revokedCalls) != 0 {
			t.Fatalf("revoked lookup called for file ids: %#v", env.documents.revokedCalls)
		}
	})

	t.Run("parse fallback persists through parser", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.files.byID["file_new"] = &app.SearchFileRecord{ID: "file_new", Name: "fresh.pdf"}
		env.parser.results["file_new"] = &app.ParsedFileDocument{
			Content: strPtr("just parsed"),
		}

		result, err := env.service("user-1", "").GetFileContents(
			context.Background(),
			[]string{"file_new"},
		)
		requireNoError(t, err)
		item := result[0]
		if item.Content != "just parsed" ||
			item.FileID != "file_new" ||
			item.Filename != "fresh.pdf" ||
			item.Error != "" {
			t.Fatalf("item = %#v", item)
		}
		if len(env.parser.calls) != 1 ||
			env.parser.calls[0].FileID != "file_new" ||
			env.parser.calls[0].Scope != (app.SearchScope{UserID: "user-1"}) {
			t.Fatalf("parser calls = %#v", env.parser.calls)
		}
	})

	t.Run("parse failure is an error entry", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.files.byID["file_bad"] = &app.SearchFileRecord{ID: "file_bad", Name: "bad.pdf"}
		env.parser.errors["file_bad"] = errors.New("parser exploded")

		result, err := env.service("user-1", "").GetFileContents(
			context.Background(),
			[]string{"file_bad"},
		)
		requireNoError(t, err)
		want := app.FileContentResult{
			Content:  "",
			Error:    "Failed to parse file: parser exploded",
			FileID:   "file_bad",
			Filename: "bad.pdf",
		}
		if len(result) != 1 {
			t.Fatalf("result = %#v", result)
		}
		assertFileContentEqual(t, result[0], want)
	})

	t.Run("missing parsed result is an error entry", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.files.byID["file_empty"] = &app.SearchFileRecord{ID: "file_empty", Name: "empty.pdf"}

		result, err := env.service("user-1", "").GetFileContents(
			context.Background(),
			[]string{"file_empty"},
		)
		requireNoError(t, err)
		if len(result) != 1 ||
			result[0].Error != "Failed to parse file: parse result is missing" ||
			result[0].FileID != "file_empty" ||
			result[0].Filename != "empty.pdf" {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		result, err := env.service("user-1", "").GetFileContents(
			context.Background(),
			[]string{"file_missing"},
		)
		requireNoError(t, err)
		want := app.FileContentResult{
			Content:  "",
			Error:    "File not found",
			FileID:   "file_missing",
			Filename: "Unknown file file_missing",
		}
		if len(result) != 1 {
			t.Fatalf("result = %#v", result)
		}
		assertFileContentEqual(t, result[0], want)
		if len(env.documents.findFileCalls) != 0 {
			t.Fatalf("findByFileId called for missing file: %#v", env.documents.findFileCalls)
		}
	})
}

func TestGetFileContentsHandlesMixedBatchInOrder(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.documents.byID["docs_a"] = &app.SearchDocumentRecord{
		ID:       "docs_a",
		Title:    "Note",
		Filename: "note.md",
		Content:  strPtr("note content"),
	}
	env.files.byID["file_b"] = &app.SearchFileRecord{ID: "file_b", Name: "paper.pdf"}
	env.documents.byFileID["file_b"] = &app.SearchDocumentRecord{
		Content: strPtr("paper content"),
	}

	result, err := env.service("user-1", "").GetFileContents(
		context.Background(),
		[]string{"docs_a", "file_b"},
	)
	requireNoError(t, err)
	if len(result) != 2 {
		t.Fatalf("result = %#v", result)
	}
	if result[0].FileID != "docs_a" || result[0].Content != "note content" {
		t.Fatalf("result[0] = %#v", result[0])
	}
	if result[1].FileID != "file_b" || result[1].Content != "paper content" {
		t.Fatalf("result[1] = %#v", result[1])
	}
}

func TestGetFileContentsPreviewCountsAndMetadata(t *testing.T) {
	env := newSearchEnv("user-1", "")
	content := "line1\nline2\nline3\nline4\nline5\nline6"
	env.documents.byID["docs_counts"] = &app.SearchDocumentRecord{
		ID:       "docs_counts",
		Content:  strPtr(content),
		Metadata: map[string]any{"originalCharCount": 123},
	}

	result, err := env.service("user-1", "").GetFileContents(
		context.Background(),
		[]string{"docs_counts"},
	)
	requireNoError(t, err)
	item := result[0]
	if item.Preview != "line1\nline2\nline3\nline4\nline5" {
		t.Fatalf("preview = %q", item.Preview)
	}
	if item.TotalLineCount != 6 || item.TotalCharCount != len(content) {
		t.Fatalf("counts = %d/%d", item.TotalCharCount, item.TotalLineCount)
	}
	if item.OriginalCharCount == nil || *item.OriginalCharCount != 123 {
		t.Fatalf("originalCharCount = %#v", item.OriginalCharCount)
	}
	if item.Filename != "Untitled" {
		t.Fatalf("filename fallback = %q", item.Filename)
	}

	// UTF-16 code units and empty content line splitting match JS.
	env.documents.byID["docs_emoji"] = &app.SearchDocumentRecord{
		ID:      "docs_emoji",
		Content: strPtr("😀\n"),
		Metadata: map[string]any{
			"originalCharCount": "123",
		},
	}
	emoji, err := env.service("user-1", "").GetFileContents(context.Background(), []string{"docs_emoji"})
	requireNoError(t, err)
	if emoji[0].TotalCharCount != 3 || emoji[0].TotalLineCount != 2 {
		t.Fatalf("emoji counts = %d/%d, want 3/2", emoji[0].TotalCharCount, emoji[0].TotalLineCount)
	}
	if emoji[0].OriginalCharCount != nil {
		t.Fatalf("string originalCharCount accepted: %#v", emoji[0].OriginalCharCount)
	}

	env.documents.byID["docs_empty"] = &app.SearchDocumentRecord{
		ID:      "docs_empty",
		Content: nil,
		Metadata: map[string]any{
			"originalCharCount": math.NaN(),
		},
	}
	empty, err := env.service("user-1", "").GetFileContents(context.Background(), []string{"docs_empty"})
	requireNoError(t, err)
	if empty[0].TotalCharCount != 0 || empty[0].TotalLineCount != 1 {
		t.Fatalf("empty counts = %d/%d, want 0/1", empty[0].TotalCharCount, empty[0].TotalLineCount)
	}
	if empty[0].OriginalCharCount != nil {
		t.Fatalf("NaN originalCharCount accepted")
	}
}

func TestGetFileContentsWorkspaceAccessCheckAndResolver(t *testing.T) {
	t.Run("access rejection stops before enterprise and reads", func(t *testing.T) {
		env := newSearchEnv("user-1", "workspace-1")
		forbidden := app.NewForbiddenError("Only knowledge base managers can view this file")
		env.access.err = forbidden
		env.enterprise.result = map[string]string{"docs_1": "owner-1"}
		env.documents.byID["docs_1"] = &app.SearchDocumentRecord{ID: "docs_1", Content: strPtr("secret")}

		_, err := env.service("user-1", "workspace-1").GetFileContents(
			context.Background(),
			[]string{"docs_1"},
		)
		requireErrorKind(t, err, app.ErrorKindForbidden)
		if len(env.documents.findIDCalls) != 0 || len(env.documents.revokedCalls) != 0 {
			t.Fatalf("content read after access rejection")
		}
		if len(env.enterprise.calls) != 0 {
			t.Fatalf("enterprise resolver called after access rejection: %#v", env.enterprise.calls)
		}
		if len(env.access.calls) != 1 {
			t.Fatalf("access calls = %#v", env.access.calls)
		}
		call := env.access.calls[0]
		if call.Actor != (app.Actor{UserID: "user-1", WorkspaceID: "workspace-1"}) ||
			len(call.IDs) != 1 || call.IDs[0] != "docs_1" || call.HasResolver {
			t.Fatalf("access call = %#v", call)
		}
	})

	t.Run("access uses asker id and forwards usable resolver", func(t *testing.T) {
		env := newSearchEnv("owner", "workspace-1")
		env.access.callResolver = true
		env.access.resolverArg = []string{"kb_restricted"}
		env.documents.byID["docs_1"] = &app.SearchDocumentRecord{ID: "docs_1", Content: strPtr("ok")}

		resolver := func(_ context.Context, restricted []string) ([]string, error) {
			if len(restricted) != 1 || restricted[0] != "kb_restricted" {
				return nil, errors.New("unexpected restricted ids")
			}
			return []string{"kb_usable"}, nil
		}
		result, err := env.serviceWith("owner", "workspace-1", "", "asker").GetFileContents(
			context.Background(),
			[]string{"docs_1"},
			app.GetFileContentsOptions{ResolveUsableKnowledgeBaseIDs: resolver},
		)
		requireNoError(t, err)
		if len(result) != 1 || result[0].Content != "ok" {
			t.Fatalf("result = %#v", result)
		}
		if len(env.access.calls) != 1 {
			t.Fatalf("access calls = %#v", env.access.calls)
		}
		call := env.access.calls[0]
		if call.Actor != (app.Actor{UserID: "asker", WorkspaceID: "workspace-1"}) {
			t.Fatalf("access actor = %#v", call.Actor)
		}
		if !call.HasResolver || env.access.resolverCalls != 1 ||
			len(call.ResolverIDs) != 1 || call.ResolverIDs[0] != "kb_usable" {
			t.Fatalf("resolver forwarding = %#v", call)
		}
		// Distinct asker also reads data in the asker scope with same workspace.
		if len(env.documents.findIDCalls) != 1 {
			t.Fatalf("find calls = %#v", env.documents.findIDCalls)
		}
		if env.documents.findIDCalls[0].Scope != (app.SearchScope{
			UserID:      "asker",
			WorkspaceID: "workspace-1",
		}) {
			t.Fatalf("data scope = %#v", env.documents.findIDCalls[0].Scope)
		}
	})

	t.Run("personal scope skips access port", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.access.err = errors.New("must not be called")
		env.documents.byID["docs_1"] = &app.SearchDocumentRecord{ID: "docs_1", Content: strPtr("ok")}

		result, err := env.service("user-1", "").GetFileContents(context.Background(), []string{"docs_1"})
		requireNoError(t, err)
		if len(result) != 1 || len(env.access.calls) != 0 {
			t.Fatalf("result=%#v accessCalls=%#v", result, env.access.calls)
		}
	})

	t.Run("missing access port in workspace", func(t *testing.T) {
		env := newSearchEnv("user-1", "workspace-1")
		config := env.config("user-1", "workspace-1")
		config.SearchAccess = nil
		_, err := app.NewKnowledgeBaseSearchService(config).GetFileContents(
			context.Background(),
			[]string{"docs_1"},
		)
		assertSearchErrorsIs(t, err, app.ErrSearchAccessCheckerRequired)
		requireErrorKind(t, err, app.ErrorKindInternal)
	})
}

func TestGetFileContentsEnterpriseContentScopes(t *testing.T) {
	t.Run("mapped items use owner personal scope and fallback uses asker", func(t *testing.T) {
		env := newSearchEnv("owner", "workspace-1")
		env.enterprise.result = map[string]string{"docs_ent": "enterprise-owner"}
		env.documents.byID["docs_ent"] = &app.SearchDocumentRecord{
			ID:      "docs_ent",
			Content: strPtr("enterprise body"),
		}
		env.documents.byID["docs_plain"] = &app.SearchDocumentRecord{
			ID:      "docs_plain",
			Content: strPtr("plain body"),
		}

		service := env.serviceWith("owner", "workspace-1", "public", "asker")
		result, err := service.GetFileContents(
			context.Background(),
			[]string{"docs_ent", "docs_plain"},
		)
		requireNoError(t, err)
		if len(result) != 2 ||
			result[0].FileID != "docs_ent" || result[0].Content != "enterprise body" ||
			result[1].FileID != "docs_plain" || result[1].Content != "plain body" {
			t.Fatalf("result = %#v", result)
		}
		if len(env.enterprise.calls) != 1 {
			t.Fatalf("enterprise calls = %#v", env.enterprise.calls)
		}
		enterpriseCall := env.enterprise.calls[0]
		if enterpriseCall.Actor != (app.Actor{UserID: "asker", WorkspaceID: "workspace-1"}) {
			t.Fatalf("enterprise actor = %#v", enterpriseCall.Actor)
		}
		if len(env.documents.findIDCalls) != 2 {
			t.Fatalf("find calls = %#v", env.documents.findIDCalls)
		}
		wantFirstScope := app.SearchScope{
			UserID:                "enterprise-owner",
			WorkspaceID:           "",
			CallerAgentVisibility: "public",
		}
		if env.documents.findIDCalls[0].Scope != wantFirstScope {
			t.Fatalf("enterprise item scope = %#v, want %#v", env.documents.findIDCalls[0].Scope, wantFirstScope)
		}
		wantSecondScope := app.SearchScope{
			UserID:                "asker",
			WorkspaceID:           "",
			CallerAgentVisibility: "public",
		}
		if env.documents.findIDCalls[1].Scope != wantSecondScope {
			t.Fatalf("fallback item scope = %#v, want %#v", env.documents.findIDCalls[1].Scope, wantSecondScope)
		}
		if len(env.access.calls) != 1 || len(env.enterprise.calls) != 1 {
			t.Fatalf("access/enterprise must run once for batch: %d/%d", len(env.access.calls), len(env.enterprise.calls))
		}
	})

	t.Run("fallback owner is service user when asker absent", func(t *testing.T) {
		env := newSearchEnv("owner", "")
		env.enterprise.result = map[string]string{"docs_other": "someone-else"}
		env.documents.byID["docs_plain"] = &app.SearchDocumentRecord{ID: "docs_plain", Content: strPtr("ok")}

		result, err := env.service("owner", "").GetFileContents(
			context.Background(),
			[]string{"docs_plain"},
		)
		requireNoError(t, err)
		if len(result) != 1 || result[0].Content != "ok" {
			t.Fatalf("result = %#v", result)
		}
		if len(env.documents.findIDCalls) != 1 ||
			env.documents.findIDCalls[0].Scope.UserID != "owner" ||
			env.documents.findIDCalls[0].Scope.WorkspaceID != "" {
			t.Fatalf("scope = %#v", env.documents.findIDCalls)
		}
	})

	t.Run("enterprise resolver error propagates without reads", func(t *testing.T) {
		env := newSearchEnv("owner", "")
		notFound := app.NewNotFoundError("")
		env.enterprise.err = notFound
		env.documents.byID["docs_1"] = &app.SearchDocumentRecord{ID: "docs_1", Content: strPtr("x")}

		_, err := env.service("owner", "").GetFileContents(context.Background(), []string{"docs_1"})
		requireErrorKind(t, err, app.ErrorKindNotFound)
		if len(env.documents.findIDCalls) != 0 || len(env.documents.revokedCalls) != 0 {
			t.Fatalf("content read after enterprise error")
		}
	})
}

func TestGetFileContentsAskerScopeAndEnterpriseRevokedBatch(t *testing.T) {
	t.Run("distinct asker reads under asker scope", func(t *testing.T) {
		env := newSearchEnv("owner", "workspace-1")
		env.documents.byID["docs_1"] = &app.SearchDocumentRecord{ID: "docs_1", Content: strPtr("ok")}

		result, err := env.serviceWith("owner", "workspace-1", "private", "asker").GetFileContents(
			context.Background(),
			[]string{"docs_1"},
		)
		requireNoError(t, err)
		if len(result) != 1 || result[0].Content != "ok" {
			t.Fatalf("result = %#v", result)
		}
		if len(env.access.calls) != 1 ||
			env.access.calls[0].Actor != (app.Actor{UserID: "asker", WorkspaceID: "workspace-1"}) {
			t.Fatalf("access calls = %#v", env.access.calls)
		}
		wantScope := app.SearchScope{
			UserID:                "asker",
			WorkspaceID:           "workspace-1",
			CallerAgentVisibility: "private",
		}
		if env.documents.findIDCalls[0].Scope != wantScope {
			t.Fatalf("find scope = %#v, want %#v", env.documents.findIDCalls[0].Scope, wantScope)
		}
		if env.documents.revokedCalls[0].Scope != wantScope {
			t.Fatalf("revoked scope = %#v", env.documents.revokedCalls[0].Scope)
		}
	})

	t.Run("same asker as user does not fork scope", func(t *testing.T) {
		env := newSearchEnv("owner", "")
		env.documents.byID["docs_1"] = &app.SearchDocumentRecord{ID: "docs_1", Content: strPtr("ok")}
		_, err := env.serviceWith("owner", "", "", "owner").GetFileContents(
			context.Background(),
			[]string{"docs_1"},
		)
		requireNoError(t, err)
		if env.documents.findIDCalls[0].Scope.UserID != "owner" {
			t.Fatalf("scope = %#v", env.documents.findIDCalls[0].Scope)
		}
	})
}

func TestGetFileContentsErrorsConfigAndCancel(t *testing.T) {
	t.Run("empty ids returns empty without ports", func(t *testing.T) {
		env := newSearchEnv("user-1", "workspace-1")
		result, err := env.service("user-1", "workspace-1").GetFileContents(context.Background(), nil)
		requireNoError(t, err)
		if result == nil || len(result) != 0 {
			t.Fatalf("result = %#v", result)
		}
		if len(env.access.calls) != 0 || len(env.enterprise.calls) != 0 || len(env.documents.findIDCalls) != 0 {
			t.Fatalf("empty batch touched ports")
		}
	})

	t.Run("nil service", func(t *testing.T) {
		var service *app.KnowledgeBaseSearchService
		_, err := service.GetFileContents(context.Background(), []string{"docs_1"})
		assertSearchErrorsIs(t, err, app.ErrSearchServiceRequired)
	})

	t.Run("missing store ports", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		config := env.config("user-1", "")
		config.Documents = nil
		_, err := app.NewKnowledgeBaseSearchService(config).GetFileContents(
			context.Background(),
			[]string{"docs_1"},
		)
		assertSearchErrorsIs(t, err, app.ErrSearchDocumentStoreRequired)

		env2 := newSearchEnv("user-1", "")
		env2.documents.byFileID["file_1"] = &app.SearchDocumentRecord{Content: strPtr("x")}
		config2 := env2.config("user-1", "")
		config2.Files = nil
		_, err = app.NewKnowledgeBaseSearchService(config2).GetFileContents(
			context.Background(),
			[]string{"file_1"},
		)
		assertSearchErrorsIs(t, err, app.ErrSearchFileStoreRequired)

		env3 := newSearchEnv("user-1", "")
		env3.files.byID["file_1"] = &app.SearchFileRecord{ID: "file_1", Name: "f.pdf"}
		config3 := env3.config("user-1", "")
		config3.FileParser = nil
		_, err = app.NewKnowledgeBaseSearchService(config3).GetFileContents(
			context.Background(),
			[]string{"file_1"},
		)
		assertSearchErrorsIs(t, err, app.ErrSearchFileParserRequired)
	})

	t.Run("port errors propagate", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		revokedErr := errors.New("revoked query down")
		env.documents.revokedErr = revokedErr
		_, err := env.service("user-1", "").GetFileContents(context.Background(), []string{"docs_1"})
		if !errors.Is(err, revokedErr) {
			t.Fatalf("error = %v, want %v", err, revokedErr)
		}

		env2 := newSearchEnv("user-1", "")
		findErr := errors.New("document query down")
		env2.documents.findIDErr = findErr
		_, err = env2.service("user-1", "").GetFileContents(context.Background(), []string{"docs_1"})
		if !errors.Is(err, findErr) {
			t.Fatalf("error = %v, want %v", err, findErr)
		}

		env3 := newSearchEnv("user-1", "")
		fileErr := errors.New("file query down")
		env3.files.err = fileErr
		_, err = env3.service("user-1", "").GetFileContents(context.Background(), []string{"file_1"})
		if !errors.Is(err, fileErr) {
			t.Fatalf("error = %v, want %v", err, fileErr)
		}

		env4 := newSearchEnv("user-1", "")
		env4.files.byID["file_1"] = &app.SearchFileRecord{ID: "file_1", Name: "f.pdf"}
		cacheErr := errors.New("document cache query down")
		env4.documents.findFileIDErr = cacheErr
		_, err = env4.service("user-1", "").GetFileContents(context.Background(), []string{"file_1"})
		if !errors.Is(err, cacheErr) {
			t.Fatalf("error = %v, want %v", err, cacheErr)
		}
	})

	t.Run("pre-canceled context", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := env.service("user-1", "").GetFileContents(ctx, []string{"docs_1"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.documents.findIDCalls) != 0 || len(env.documents.revokedCalls) != 0 {
			t.Fatalf("canceled read touched ports")
		}
	})

	t.Run("cancel during document read propagates", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		env.documents.onFindID = func(context.Context) { cancel() }
		env.documents.byID["docs_1"] = &app.SearchDocumentRecord{ID: "docs_1", Content: strPtr("x")}
		_, err := env.service("user-1", "").GetFileContents(ctx, []string{"docs_1"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	})

	t.Run("cancel during parse propagates instead of error entry", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		env.files.byID["file_1"] = &app.SearchFileRecord{ID: "file_1", Name: "f.pdf"}
		env.parser.onCall = func(context.Context) { cancel() }
		env.parser.errors["file_1"] = errors.New("parser exploded")
		_, err := env.service("user-1", "").GetFileContents(ctx, []string{"file_1"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	})

	t.Run("nil context uses background", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.documents.byID["docs_1"] = &app.SearchDocumentRecord{ID: "docs_1", Content: strPtr("ok")}
		result, err := env.service("user-1", "").GetFileContents(nil, []string{"docs_1"})
		//nolint:staticcheck // nil context is explicitly supported by the app layer.
		requireNoError(t, err)
		if len(result) != 1 || result[0].Content != "ok" {
			t.Fatalf("result = %#v", result)
		}
	})
}
