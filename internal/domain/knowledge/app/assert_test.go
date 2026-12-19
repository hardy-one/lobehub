package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

func TestAssertCanCreateUnderParentShortCircuits(t *testing.T) {
	t.Run("nil write context", func(t *testing.T) {
		err := app.AssertCanCreateUnderParent(context.Background(), nil, "parent")
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrDocumentWriteContextRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("personal scope skips without ports", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.ResourceMeta = nil
		env.ctx.KnowledgeBaseAccess = nil
		if err := app.AssertCanCreateUnderParent(context.Background(), env.ctx, "parent"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(env.rec.snapshot()) != 0 {
			t.Fatalf("calls = %v, want none", env.rec.snapshot())
		}
	})

	t.Run("empty parent skips in workspace", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.ResourceMeta = nil
		env.ctx.KnowledgeBaseAccess = nil
		if err := app.AssertCanCreateUnderParent(context.Background(), env.ctx, ""); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(env.rec.snapshot()) != 0 {
			t.Fatalf("calls = %v, want none", env.rec.snapshot())
		}
	})

	t.Run("pre-canceled context", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := app.AssertCanCreateUnderParent(ctx, env.ctx, "parent")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.meta.calls) != 0 {
			t.Fatalf("meta calls = %v, want none", env.meta.calls)
		}
	})

	t.Run("not found message and code", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		err := app.AssertCanCreateUnderParent(context.Background(), env.ctx, "parent")
		appErr := requireErrorKind(t, err, app.ErrorKindNotFound)
		if appErr.Message() != "Parent document not found" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})

	t.Run("restricted error propagates", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "parent")] = &app.ResourceMeta{
			UserID: "user-1", Visibility: "public", WorkspaceID: "ws-1",
		}
		env.kb.restrictedErr = app.NewForbiddenError("Only knowledge base managers can view this document")
		err := app.AssertCanCreateUnderParent(context.Background(), env.ctx, "parent")
		appErr := requireErrorKind(t, err, app.ErrorKindForbidden)
		if appErr.Message() != "Only knowledge base managers can view this document" {
			t.Fatalf("message = %q", appErr.Message())
		}
	})
}

func TestAssertCanCreateInKnowledgeBaseShortCircuits(t *testing.T) {
	t.Run("nil write context", func(t *testing.T) {
		err := app.AssertCanCreateInKnowledgeBase(context.Background(), nil, "kb")
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrDocumentWriteContextRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("personal scope skips without ports", func(t *testing.T) {
		env := newTestEnv("user-1", "")
		env.ctx.KnowledgeBaseAccess = nil
		if err := app.AssertCanCreateInKnowledgeBase(context.Background(), env.ctx, "kb-1"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(env.kb.browsableCalls) != 0 {
			t.Fatalf("browsable calls = %v, want none", env.kb.browsableCalls)
		}
	})

	t.Run("blank id skips in workspace", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.KnowledgeBaseAccess = nil
		for _, id := range []string{"", "   ", "\t\n"} {
			if err := app.AssertCanCreateInKnowledgeBase(context.Background(), env.ctx, id); err != nil {
				t.Fatalf("id %q: unexpected error: %v", id, err)
			}
		}
	})

	t.Run("pre-canceled context", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := app.AssertCanCreateInKnowledgeBase(ctx, env.ctx, "kb-1")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	})

	t.Run("nil port in workspace", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		env.ctx.KnowledgeBaseAccess = nil
		err := app.AssertCanCreateInKnowledgeBase(context.Background(), env.ctx, "kb-1")
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, app.ErrKnowledgeBaseAccessRequired) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("trims id and calls port", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		if err := app.AssertCanCreateInKnowledgeBase(context.Background(), env.ctx, "  kb-42 \n"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(env.kb.browsableCalls) != 1 || env.kb.browsableCalls[0] != "kb-42" {
			t.Fatalf("browsable calls = %v, want [kb-42]", env.kb.browsableCalls)
		}
	})

	t.Run("generic port error becomes internal", func(t *testing.T) {
		env := newTestEnv("user-1", "ws-1")
		sentinel := errors.New("rbac failed")
		env.kb.browsableErr = sentinel
		err := app.AssertCanCreateInKnowledgeBase(context.Background(), env.ctx, "kb-1")
		requireErrorKind(t, err, app.ErrorKindInternal)
		if !errors.Is(err, sentinel) {
			t.Fatalf("error chain = %v", err)
		}
	})
}
