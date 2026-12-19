package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

func TestDeleteDocumentFromInputPersonalScope(t *testing.T) {
	env := newTestEnv("alice", "")
	env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
	env.deleter.counts = map[string]int64{"docs_1": 3}

	deleted, err := app.DeleteDocumentFromInput(context.Background(), env.ctx, "docs_1")
	requireNoError(t, err)
	if deleted != 3 {
		t.Fatalf("deleted = %d, want 3", deleted)
	}
	if !reflect.DeepEqual(env.deleter.calls, []string{"docs_1"}) {
		t.Fatalf("deleter calls = %v, want [docs_1]", env.deleter.calls)
	}
	if len(env.kb.restrictedCalls) != 0 {
		t.Fatalf("restricted calls = %v, want none in personal scope", env.kb.restrictedCalls)
	}
	if len(env.permissionRemover.calls) != 0 {
		t.Fatalf("permission removal calls = %v, want none in personal scope", env.permissionRemover.calls)
	}
	if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{
		"FindByID:docs_1",
		"DeleteDocument:docs_1",
	}) {
		t.Fatalf("call order = %v", got)
	}
}

func TestDeleteDocumentFromInputWorkspaceScope(t *testing.T) {
	env := newTestEnv("alice", "ws_1")
	env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
	env.deleter.counts = map[string]int64{"docs_1": 2}

	deleted, err := app.DeleteDocumentFromInput(context.Background(), env.ctx, "docs_1")
	requireNoError(t, err)
	if deleted != 2 {
		t.Fatalf("deleted = %d, want 2", deleted)
	}
	if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{
		"FindByID:docs_1",
		"AssertRestricted:docs_1",
		"DeleteDocument:docs_1",
		"RemoveAllPermissions:docs_1",
	}) {
		t.Fatalf("call order = %v", got)
	}
	if len(env.permissionRemover.calls) != 1 {
		t.Fatalf("permission removal calls = %d, want 1", len(env.permissionRemover.calls))
	}
	call := env.permissionRemover.calls[0]
	if call.WorkspaceID != "ws_1" || call.ResourceType != app.ResourceTypeDocument ||
		!reflect.DeepEqual(call.ResourceIDs, []string{"docs_1"}) {
		t.Fatalf("permission removal call = %+v", call)
	}
}

func TestDeleteDocumentFromInputRejections(t *testing.T) {
	t.Run("missing or out-of-scope document", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		_, err := app.DeleteDocumentFromInput(context.Background(), env.ctx, "docs_hidden")
		appErr := requireErrorKind(t, err, app.ErrorKindNotFound)
		if appErr.Message() != "Document not found" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if len(env.deleter.calls) != 0 {
			t.Fatalf("deleter calls = %v, want none", env.deleter.calls)
		}
		if len(env.permissionRemover.calls) != 0 {
			t.Fatalf("permission removal calls = %v, want none", env.permissionRemover.calls)
		}
	})

	t.Run("restricted knowledge base content refuses before delete", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_restricted"})
		env.kb.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")

		_, err := app.DeleteDocumentFromInput(context.Background(), env.ctx, "docs_restricted")
		appErr := requireErrorKind(t, err, app.ErrorKindForbidden)
		if appErr.Message() != "Only knowledge base managers can view this document" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if len(env.deleter.calls) != 0 {
			t.Fatalf("deleter calls = %v, want none", env.deleter.calls)
		}
		if len(env.permissionRemover.calls) != 0 {
			t.Fatalf("permission removal calls = %v, want none", env.permissionRemover.calls)
		}
	})

	t.Run("raced delete returning zero rows is not found", func(t *testing.T) {
		env := newTestEnv("alice", "")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
		env.deleter.counts = map[string]int64{"docs_1": 0}
		env.deleter.defaultCount = -1

		_, err := app.DeleteDocumentFromInput(context.Background(), env.ctx, "docs_1")
		requireErrorKind(t, err, app.ErrorKindNotFound)
	})

	t.Run("deleter and permission failures keep baseline ordering", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
		env.deleter.err = errors.New("database unavailable")

		_, err := app.DeleteDocumentFromInput(context.Background(), env.ctx, "docs_1")
		requireErrorKind(t, err, app.ErrorKindInternal)
		if len(env.permissionRemover.calls) != 0 {
			t.Fatalf("permission removal must not run after delete failure")
		}

		env.deleter.err = nil
		env.permissionRemover.err = errors.New("permission delete failed")
		deleted, err := app.DeleteDocumentFromInput(context.Background(), env.ctx, "docs_1")
		requireErrorKind(t, err, app.ErrorKindInternal)
		if deleted != 1 {
			t.Fatalf("deleted = %d, want 1 after committed delete", deleted)
		}
	})
}

func TestDeleteDocumentsFromInputSuccess(t *testing.T) {
	t.Run("personal dedupes ids and sums subtree counts", func(t *testing.T) {
		env := newTestEnv("alice", "")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_2"})
		env.deleter.counts = map[string]int64{"docs_1": 1, "docs_2": 4}

		deleted, err := app.DeleteDocumentsFromInput(
			context.Background(),
			env.ctx,
			[]string{"docs_1", "docs_2", "docs_1"},
		)
		requireNoError(t, err)
		if deleted != 5 {
			t.Fatalf("deleted = %d, want 5", deleted)
		}
		if !reflect.DeepEqual(env.lookup.findIDsCalls, [][]string{{"docs_1", "docs_2"}}) {
			t.Fatalf("FindByIDs calls = %v", env.lookup.findIDsCalls)
		}
		if !reflect.DeepEqual(env.deleter.calls, []string{"docs_1", "docs_2"}) {
			t.Fatalf("deleter calls = %v", env.deleter.calls)
		}
		if len(env.permissionRemover.calls) != 0 {
			t.Fatalf("permission removal calls = %v, want none", env.permissionRemover.calls)
		}
	})

	t.Run("workspace guards, deletes and cleans permissions", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_2"})
		env.deleter.counts = map[string]int64{"docs_1": 2, "docs_2": 1}

		deleted, err := app.DeleteDocumentsFromInput(
			context.Background(),
			env.ctx,
			[]string{"docs_1", "docs_2"},
		)
		requireNoError(t, err)
		if deleted != 3 {
			t.Fatalf("deleted = %d, want 3", deleted)
		}
		if got := env.rec.snapshot(); !reflect.DeepEqual(got, []string{
			"FindByIDs:docs_1,docs_2",
			"AssertRestricted:docs_1,docs_2",
			"DeleteDocument:docs_1",
			"DeleteDocument:docs_2",
			"RemoveAllPermissions:docs_1,docs_2",
		}) {
			t.Fatalf("call order = %v", got)
		}
		if len(env.permissionRemover.calls) != 1 {
			t.Fatalf("permission removal calls = %d, want 1", len(env.permissionRemover.calls))
		}
		call := env.permissionRemover.calls[0]
		if call.WorkspaceID != "ws_1" || call.ResourceType != app.ResourceTypeDocument ||
			!reflect.DeepEqual(call.ResourceIDs, []string{"docs_1", "docs_2"}) {
			t.Fatalf("permission removal call = %+v", call)
		}
	})

	t.Run("empty id list is a no-op", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		deleted, err := app.DeleteDocumentsFromInput(context.Background(), env.ctx, nil)
		requireNoError(t, err)
		if deleted != 0 {
			t.Fatalf("deleted = %d, want 0", deleted)
		}
		if len(env.lookup.findIDsCalls) != 0 || len(env.deleter.calls) != 0 ||
			len(env.permissionRemover.calls) != 0 {
			t.Fatalf("empty batch touched ports")
		}
	})
}

func TestDeleteDocumentsFromInputRejections(t *testing.T) {
	t.Run("any invisible id fails the batch before deleting", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})

		deleted, err := app.DeleteDocumentsFromInput(
			context.Background(),
			env.ctx,
			[]string{"docs_1", "docs_hidden"},
		)
		appErr := requireErrorKind(t, err, app.ErrorKindNotFound)
		if appErr.Message() != "One or more documents were not found or are not accessible" {
			t.Fatalf("message = %q", appErr.Message())
		}
		if deleted != 0 {
			t.Fatalf("deleted = %d, want 0", deleted)
		}
		if len(env.deleter.calls) != 0 {
			t.Fatalf("deleter calls = %v, want none", env.deleter.calls)
		}
		if len(env.permissionRemover.calls) != 0 {
			t.Fatalf("permission removal calls = %v, want none", env.permissionRemover.calls)
		}
	})

	t.Run("restricted content fails the batch before deleting", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_2"})
		env.kb.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")

		_, err := app.DeleteDocumentsFromInput(context.Background(), env.ctx, []string{"docs_1", "docs_2"})
		requireErrorKind(t, err, app.ErrorKindForbidden)
		if len(env.deleter.calls) != 0 {
			t.Fatalf("deleter calls = %v, want none", env.deleter.calls)
		}
	})

	t.Run("lookup failure propagates as internal", func(t *testing.T) {
		env := newTestEnv("alice", "")
		env.lookup.findIDsErr = errors.New("lookup failed")
		_, err := app.DeleteDocumentsFromInput(context.Background(), env.ctx, []string{"docs_1"})
		requireErrorKind(t, err, app.ErrorKindInternal)
	})

	t.Run("mid-batch delete failure keeps earlier deletes and skips permissions", func(t *testing.T) {
		env := newTestEnv("alice", "ws_1")
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})
		env.lookup.setRecord(&app.DocumentRecord{ID: "docs_2"})
		env.deleter.err = errors.New("delete failed")
		env.deleter.errAt = "docs_2"

		deleted, err := app.DeleteDocumentsFromInput(
			context.Background(),
			env.ctx,
			[]string{"docs_1", "docs_2"},
		)
		requireErrorKind(t, err, app.ErrorKindInternal)
		if deleted != 1 {
			t.Fatalf("deleted = %d, want 1 from first committed delete", deleted)
		}
		if !reflect.DeepEqual(env.deleter.calls, []string{"docs_1", "docs_2"}) {
			t.Fatalf("deleter calls = %v", env.deleter.calls)
		}
		if len(env.permissionRemover.calls) != 0 {
			t.Fatalf("permission removal must not run after partial failure")
		}
	})
}

func TestDeleteFlowConfigAndCancellation(t *testing.T) {
	env := newTestEnv("alice", "ws_1")
	env.lookup.setRecord(&app.DocumentRecord{ID: "docs_1"})

	_, err := app.DeleteDocumentFromInput(context.Background(), nil, "docs_1")
	requireErrorKind(t, err, app.ErrorKindInternal)

	noLookup := *env.ctx
	noLookup.Documents = nil
	_, err = app.DeleteDocumentFromInput(context.Background(), &noLookup, "docs_1")
	requireErrorKind(t, err, app.ErrorKindInternal)

	noDeleter := *env.ctx
	noDeleter.DocumentDeleter = nil
	_, err = app.DeleteDocumentFromInput(context.Background(), &noDeleter, "docs_1")
	requireErrorKind(t, err, app.ErrorKindInternal)

	noRemover := *env.ctx
	noRemover.ResourcePermissionRemove = nil
	_, err = app.DeleteDocumentsFromInput(context.Background(), &noRemover, []string{"docs_1"})
	requireErrorKind(t, err, app.ErrorKindInternal)
	if len(env.lookup.findIDsCalls) != 0 || len(env.deleter.calls) != 0 {
		t.Fatalf("config error must short-circuit before any port call")
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := app.DeleteDocumentFromInput(canceled, env.ctx, "docs_1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error = %v, want context.Canceled", err)
	}
	if len(env.deleter.calls) != 0 {
		t.Fatalf("canceled call reached deleter")
	}
}
