package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

func newMentionEnv(savedAt *time.Time, mentioned []string) *testEnv {
	env := newTestEnv("user-1", "ws-1")
	env.room.result = app.UpdateDocumentResult{
		AddedMentionUserIDs: mentioned,
		ID:                  "docs_1",
		SavedAt:             savedAt,
		UpdatedAt:           fixedTime,
	}
	env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "docs_1")] = &app.ResourceMeta{
		UserID:      "owner",
		Visibility:  "public",
		WorkspaceID: "ws-1",
	}
	env.workspacePermissions.perms = map[string][]string{
		"u2": {"DOCUMENT_READ", "WORKSPACE_READ"},
		"u3": {"DOCUMENT_READ"},
	}
	env.contentAccess.canView = map[string]bool{
		"u2": true,
		"u3": true,
	}
	return env
}

func TestUpdateMentionBestEffortFanOut(t *testing.T) {
	env := newTestEnv("user-1", "ws-1")
	savedAt := fixedTime.Add(time.Minute)
	env.room.result = app.UpdateDocumentResult{
		AddedMentionUserIDs: []string{"u2", "user-1", "u2", "u3"},
		ID:                  "docs_1",
		SavedAt:             &savedAt,
		UpdatedAt:           fixedTime,
	}
	env.meta.metas[resourceMetaKey(app.ResourceTypeDocument, "docs_1")] = &app.ResourceMeta{
		UserID:      "owner",
		Visibility:  "public",
		WorkspaceID: "ws-1",
	}
	env.workspacePermissions.perms = map[string][]string{
		"u2": {"DOCUMENT_READ", "WORKSPACE_READ"},
		"u3": {"DOCUMENT_READ"},
	}
	env.contentAccess.canView = map[string]bool{
		"u2": true,
		"u3": false,
	}

	got, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{
		ID:       "docs_1",
		Metadata: map[string]any{"k": "v"},
	})
	requireNoError(t, err)
	if got.ID != "docs_1" || got.SavedAt == nil || !got.SavedAt.Equal(savedAt) ||
		!reflect.DeepEqual(got.AddedMentionUserIDs, []string{"u2", "user-1", "u2", "u3"}) {
		t.Fatalf("result = %#v", got)
	}
	wantOrder := []string{
		"AssertRestricted:docs_1",
		"RoomWriter:docs_1",
		"ResourceMeta:document:docs_1",
		"WorkspacePermissions:u2,u3",
		"CanView:u2",
		"NotifyMention:u2",
		"CanView:u3",
	}
	if order := env.rec.snapshot(); !reflect.DeepEqual(order, wantOrder) {
		t.Fatalf("call order = %v, want %v", order, wantOrder)
	}

	if len(env.workspacePermissions.calls) != 1 {
		t.Fatalf("workspace permissions calls = %d, want 1", len(env.workspacePermissions.calls))
	}
	permCall := env.workspacePermissions.calls[0]
	if !permCall.RequireMembership || permCall.WorkspaceID != "ws-1" ||
		!reflect.DeepEqual(permCall.UserIDs, []string{"u2", "u3"}) {
		t.Fatalf("workspace permissions params = %#v", permCall)
	}

	if len(env.contentAccess.calls) != 2 {
		t.Fatalf("content access calls = %d, want 2", len(env.contentAccess.calls))
	}
	viewCall := env.contentAccess.calls[0]
	if viewCall.ResourceID != "docs_1" || viewCall.UserID != "u2" || viewCall.WorkspaceID != "ws-1" ||
		viewCall.Meta.UserID != "owner" || viewCall.Meta.Visibility != "public" ||
		!reflect.DeepEqual(viewCall.GrantedPermissions, []string{"DOCUMENT_READ", "WORKSPACE_READ"}) {
		t.Fatalf("content access call = %#v", viewCall)
	}

	if len(env.mentions.calls) != 1 {
		t.Fatalf("mention calls = %d, want 1", len(env.mentions.calls))
	}
	mentionCall := env.mentions.calls[0]
	wantMention := app.DocumentMentionParams{
		ActorUserID:     "user-1",
		DocumentID:      "docs_1",
		RecipientUserID: "u2",
		SavedAt:         savedAt,
		WorkspaceID:     "ws-1",
	}
	if mentionCall != wantMention {
		t.Fatalf("mention params = %#v, want %#v", mentionCall, wantMention)
	}
}

func TestUpdateMentionSkipsWhenNotApplicable(t *testing.T) {
	saved := fixedTime.Add(time.Minute)

	t.Run("only actor mentioned", func(t *testing.T) {
		env := newMentionEnv(&saved, []string{"user-1", "user-1"})
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireNoError(t, err)
		if len(env.workspacePermissions.calls) != 0 || len(env.contentAccess.calls) != 0 || len(env.mentions.calls) != 0 {
			t.Fatalf("mention ports called: ws=%d view=%d notify=%d",
				len(env.workspacePermissions.calls), len(env.contentAccess.calls), len(env.mentions.calls))
		}
		if len(env.meta.calls) != 0 {
			t.Fatalf("resource meta calls = %v, want none", env.meta.calls)
		}
	})

	t.Run("savedAt missing", func(t *testing.T) {
		env := newMentionEnv(nil, []string{"u2"})
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireNoError(t, err)
		if len(env.meta.calls) != 0 || len(env.workspacePermissions.calls) != 0 || len(env.mentions.calls) != 0 {
			t.Fatalf("mention ports called")
		}
	})

	t.Run("no added mentions", func(t *testing.T) {
		env := newMentionEnv(&saved, nil)
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireNoError(t, err)
		if len(env.meta.calls) != 0 || len(env.workspacePermissions.calls) != 0 || len(env.mentions.calls) != 0 {
			t.Fatalf("mention ports called")
		}
	})

	t.Run("empty added mentions list", func(t *testing.T) {
		env := newMentionEnv(&saved, []string{})
		_, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireNoError(t, err)
		if len(env.meta.calls) != 0 || len(env.workspacePermissions.calls) != 0 || len(env.mentions.calls) != 0 {
			t.Fatalf("mention ports called")
		}
	})

	t.Run("personal scope never mentions", func(t *testing.T) {
		env := newMentionEnv(&saved, []string{"u2"})
		env.ctx.Actor.WorkspaceID = ""
		env.ctx.KnowledgeBaseAccess = nil
		env.ctx.ResourceMeta = nil
		env.ctx.WorkspacePermissions = nil
		env.ctx.DocumentContentAccess = nil
		env.ctx.MentionNotifier = nil
		got, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
		requireNoError(t, err)
		if got.ID != "docs_1" {
			t.Fatalf("result = %#v", got)
		}
	})
}

func TestUpdateMentionMissingPortsAreNoOps(t *testing.T) {
	saved := fixedTime.Add(time.Minute)
	cases := []struct {
		name   string
		remove func(*testEnv)
	}{
		{name: "missing resource meta", remove: func(e *testEnv) { e.ctx.ResourceMeta = nil }},
		{name: "missing workspace permissions", remove: func(e *testEnv) { e.ctx.WorkspacePermissions = nil }},
		{name: "missing document content access", remove: func(e *testEnv) { e.ctx.DocumentContentAccess = nil }},
		{name: "missing mention notifier", remove: func(e *testEnv) { e.ctx.MentionNotifier = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newMentionEnv(&saved, []string{"u2"})
			tc.remove(env)
			got, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
			requireNoError(t, err)
			if got.ID != "docs_1" {
				t.Fatalf("result = %#v", got)
			}
			if len(env.mentions.calls) != 0 {
				t.Fatalf("mention calls = %d, want 0", len(env.mentions.calls))
			}
		})
	}
}

func TestUpdateMentionFailuresDoNotAffectResult(t *testing.T) {
	saved := fixedTime.Add(time.Minute)
	sentinel := errors.New("mention backend down")

	cases := []struct {
		name  string
		setup func(*testEnv)
		want  func(*testing.T, *testEnv)
	}{
		{
			name: "resource meta read error",
			setup: func(e *testEnv) {
				e.meta.err = sentinel
			},
			want: func(t *testing.T, e *testEnv) {
				if len(e.workspacePermissions.calls) != 0 || len(e.mentions.calls) != 0 {
					t.Fatalf("ports after meta error were called")
				}
			},
		},
		{
			name: "resource meta missing",
			setup: func(e *testEnv) {
				delete(e.meta.metas, resourceMetaKey(app.ResourceTypeDocument, "docs_1"))
			},
			want: func(t *testing.T, e *testEnv) {
				if len(e.workspacePermissions.calls) != 0 || len(e.mentions.calls) != 0 {
					t.Fatalf("ports after missing meta were called")
				}
			},
		},
		{
			name: "workspace permissions error",
			setup: func(e *testEnv) {
				e.workspacePermissions.err = sentinel
			},
			want: func(t *testing.T, e *testEnv) {
				if len(e.contentAccess.calls) != 0 || len(e.mentions.calls) != 0 {
					t.Fatalf("ports after permissions error were called")
				}
			},
		},
		{
			name: "content access error",
			setup: func(e *testEnv) {
				e.room.result.AddedMentionUserIDs = []string{"u2", "u3"}
				e.contentAccess.err = sentinel
			},
			want: func(t *testing.T, e *testEnv) {
				if len(e.mentions.calls) != 0 {
					t.Fatalf("mentions called after access error")
				}
			},
		},
		{
			name: "content access denies recipient",
			setup: func(e *testEnv) {
				e.contentAccess.canView["u2"] = false
			},
			want: func(t *testing.T, e *testEnv) {
				if len(e.mentions.calls) != 0 {
					t.Fatalf("mentions called for denied recipient")
				}
			},
		},
		{
			name: "recipient missing from permissions map",
			setup: func(e *testEnv) {
				delete(e.workspacePermissions.perms, "u2")
			},
			want: func(t *testing.T, e *testEnv) {
				if len(e.contentAccess.calls) != 0 || len(e.mentions.calls) != 0 {
					t.Fatalf("content/mentions called for non-member recipient")
				}
			},
		},
		{
			name: "notifier error is ignored",
			setup: func(e *testEnv) {
				e.room.result.AddedMentionUserIDs = []string{"u2", "u3"}
				e.mentions.err = sentinel
			},
			want: func(t *testing.T, e *testEnv) {
				if len(e.mentions.calls) != 2 {
					t.Fatalf("mention calls = %d, want 2 (failure ignored, fan-out continues)", len(e.mentions.calls))
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newMentionEnv(&saved, []string{"u2"})
			tc.setup(env)
			got, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
			requireNoError(t, err)
			if got.ID != "docs_1" || got.SavedAt == nil || !got.SavedAt.Equal(saved) {
				t.Fatalf("result = %#v, want unchanged update result", got)
			}
			tc.want(t, env)
		})
	}
}

func TestUpdateMentionDeferredThroughAfterResponse(t *testing.T) {
	env := newMentionEnv(nil, nil)
	saved := fixedTime.Add(time.Minute)
	env.room.result = app.UpdateDocumentResult{
		AddedMentionUserIDs: []string{"u2"},
		ID:                  "docs_1",
		SavedAt:             &saved,
		UpdatedAt:           fixedTime,
	}
	env.ctx.AfterResponse = env.scheduler
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	got, err := app.UpdateDocumentFromInput(ctx, env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
	requireNoError(t, err)
	if got.ID != "docs_1" {
		t.Fatalf("result = %#v", got)
	}
	if env.scheduler.calls != 1 || env.scheduler.pending() != 1 {
		t.Fatalf("scheduler calls/pending = %d/%d, want 1/1", env.scheduler.calls, env.scheduler.pending())
	}
	if len(env.meta.calls) != 0 || len(env.workspacePermissions.calls) != 0 ||
		len(env.contentAccess.calls) != 0 || len(env.mentions.calls) != 0 {
		t.Fatalf("mention work ran before scheduler flush")
	}

	// Cancelling the request context must not cancel the deferred work.
	cancel()
	env.scheduler.runAll()
	if env.scheduler.pending() != 0 {
		t.Fatalf("pending tasks = %d, want 0", env.scheduler.pending())
	}
	if len(env.mentions.calls) != 1 || env.mentions.calls[0].RecipientUserID != "u2" {
		t.Fatalf("mention calls = %#v", env.mentions.calls)
	}
}

type panickingScheduler struct{}

func (panickingScheduler) ScheduleAfterResponse(func()) {
	panic("scheduler exploded")
}

func TestUpdateMentionSchedulerPanicDoesNotAffectResult(t *testing.T) {
	env := newMentionEnv(nil, nil)
	saved := fixedTime.Add(time.Minute)
	env.room.result = app.UpdateDocumentResult{
		AddedMentionUserIDs: []string{"u2"},
		ID:                  "docs_1",
		SavedAt:             &saved,
		UpdatedAt:           fixedTime,
	}
	env.ctx.AfterResponse = panickingScheduler{}

	got, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
	requireNoError(t, err)
	if got.ID != "docs_1" {
		t.Fatalf("result = %#v", got)
	}
}

func TestUpdateMentionMetaNilIsSafe(t *testing.T) {
	env := newMentionEnv(nil, nil)
	saved := fixedTime.Add(time.Minute)
	env.room.result = app.UpdateDocumentResult{
		AddedMentionUserIDs: []string{"u2"},
		ID:                  "docs_1",
		SavedAt:             &saved,
		UpdatedAt:           fixedTime,
	}
	env.meta.metas = map[string]*app.ResourceMeta{}

	got, err := app.UpdateDocumentFromInput(context.Background(), env.ctx, app.UpdateDocumentInput{ID: "docs_1"})
	requireNoError(t, err)
	if got.ID != "docs_1" {
		t.Fatalf("result = %#v", got)
	}
	if len(env.mentions.calls) != 0 {
		t.Fatalf("mentions called with nil meta")
	}
}
