package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestWorkStoreVersionsPublishAndCascade(t *testing.T) {
	resetWorkTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 6, 2, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-ver-a", "owner", "Version Workspace A", "ws-ver-a", t0)
	seedWorkspace(t, "ws-ver-b", "outsider", "Version Workspace B", "ws-ver-b", t0)
	seedMember(t, "ws-ver-a", "member", "member", t0)
	seedMember(t, "ws-ver-a", "viewer", "viewer", t0)
	seedWorkTopic(t, "tpc_version", "ws-ver-a", "owner")
	seedWorkProject(t, "prj_ver", "ws-ver-a", "owner", "public")

	clock := &mutableProjectClock{now: t0}
	owner := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-ver-a"),
		Clock:       clock.Now,
	})
	viewer := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "viewer",
		WorkspaceID: stringPtr("ws-ver-a"),
		Clock:       clock.Now,
	})
	outsider := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "outsider",
		WorkspaceID: stringPtr("ws-ver-b"),
		Clock:       clock.Now,
	})
	projectWorks := store.NewProjectWorkStore(testDB, store.ProjectWorkStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-ver-a"),
		Clock:       clock.Now,
	})
	ctx := context.Background()

	work := mustCreateWork(t, owner, store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "github_issue",
		ResourceID:     stringPtr("owner/repo#1"),
		ToolName:       "gh",
		ToolIdentifier: "github",
		Visibility:     "public",
	})

	v1 := mustCreateWorkVersion(t, owner, store.CreateWorkVersionInput{
		WorkID:          work.ID,
		Title:           stringPtr("Issue v1"),
		Description:     stringPtr("first body"),
		Content:         stringPtr("full content"),
		Identifier:      stringPtr("REPO-1"),
		Status:          stringPtr("open"),
		URL:             stringPtr("https://github.com/owner/repo/issues/1"),
		ChangeType:      "created",
		ToolName:        "gh",
		ToolIdentifier:  "github",
		TopicID:         stringPtr("tpc_version"),
		RootOperationID: stringPtr("op_root"),
		ToolCallID:      stringPtr("call-1"),
		Metadata:        map[string]any{"branch": "main"},
		CumulativeCost:  stringPtr("0.001234"),
		CumulativeUsage: map[string]any{"totalTokens": float64(42)},
	})
	if !v1.Created || v1.Version.Version != 1 || v1.Version.WorkID != work.ID ||
		len(v1.Version.ID) != 36 || v1.Version.ChangeType != "created" ||
		v1.Version.TopicID == nil || *v1.Version.TopicID != "tpc_version" ||
		v1.Version.ToolCallID == nil || *v1.Version.ToolCallID != "call-1" ||
		v1.Version.CumulativeCost == nil || *v1.Version.CumulativeCost != "0.001234" ||
		v1.Version.Metadata["branch"] != "main" ||
		v1.Version.CumulativeUsage["totalTokens"] != float64(42) {
		t.Fatalf("v1 = %+v", v1)
	}
	if v1.Work.CurrentVersionID == nil || *v1.Work.CurrentVersionID != v1.Version.ID ||
		v1.Work.Title == nil || *v1.Work.Title != "Issue v1" ||
		v1.Work.Description == nil || *v1.Work.Description != "first body" ||
		v1.Work.Identifier == nil || *v1.Work.Identifier != "REPO-1" ||
		v1.Work.Status == nil || *v1.Work.Status != "open" ||
		v1.Work.URL == nil || *v1.Work.URL != "https://github.com/owner/repo/issues/1" ||
		v1.Work.ToolName != "gh" || v1.Work.ToolIdentifier != "github" {
		t.Fatalf("v1 work projection = %+v", v1.Work)
	}

	clock.Advance(2 * time.Second)
	v2 := mustCreateWorkVersion(t, owner, store.CreateWorkVersionInput{
		WorkID:         work.ID,
		Title:          stringPtr("Issue v2"),
		Description:    stringPtr("second body"),
		Status:         stringPtr("in_progress"),
		ChangeType:     "updated",
		ToolName:       "gh",
		ToolIdentifier: "github",
		ToolCallID:     stringPtr("call-2"),
		CumulativeCost: stringPtr("0.5"),
	})
	if !v2.Created || v2.Version.Version != 2 || v2.Version.ChangeType != "updated" ||
		v2.Version.CumulativeCost == nil || *v2.Version.CumulativeCost != "0.500000" ||
		v2.Version.Title == nil || *v2.Version.Title != "Issue v2" ||
		v2.Version.URL != nil || v2.Version.Identifier != nil ||
		!v2.Version.CreatedAt.After(v1.Version.CreatedAt) {
		t.Fatalf("v2 = %+v", v2)
	}
	if v2.Work.CurrentVersionID == nil || *v2.Work.CurrentVersionID != v2.Version.ID ||
		v2.Work.Title == nil || *v2.Work.Title != "Issue v2" ||
		v2.Work.URL != nil || v2.Work.Status == nil || *v2.Work.Status != "in_progress" ||
		!v2.Work.UpdatedAt.After(v1.Work.UpdatedAt) {
		t.Fatalf("v2 work projection = %+v", v2.Work)
	}

	// Replaying the same tool_call_id returns the existing version and leaves
	// the Work projection untouched.
	deduped := mustCreateWorkVersion(t, owner, store.CreateWorkVersionInput{
		WorkID:         work.ID,
		Title:          stringPtr("Should Not Apply"),
		ChangeType:     "updated",
		ToolName:       "gh",
		ToolIdentifier: "github",
		ToolCallID:     stringPtr("call-2"),
	})
	if deduped.Created || deduped.Version.ID != v2.Version.ID ||
		deduped.Version.Version != 2 || deduped.Work.Title == nil ||
		*deduped.Work.Title != "Issue v2" {
		t.Fatalf("deduped version = %+v", deduped)
	}
	if got := countRows(t, "work_versions", "work_id = $1", work.ID); got != 2 {
		t.Fatalf("work_versions after dedupe = %d, want 2", got)
	}

	clock.Advance(2 * time.Second)
	v3 := mustCreateWorkVersion(t, owner, store.CreateWorkVersionInput{
		WorkID:          work.ID,
		Title:           stringPtr("Issue v3"),
		Description:     stringPtr("third body"),
		Identifier:      stringPtr("REPO-1"),
		Status:          stringPtr("closed"),
		URL:             stringPtr("https://github.com/owner/repo/issues/1"),
		ChangeType:      "updated",
		ToolName:        "gh",
		ToolIdentifier:  "github",
		RootOperationID: stringPtr("op_root_2"),
		ToolCallID:      stringPtr("call-3"),
	})
	if !v3.Created || v3.Version.Version != 3 ||
		v3.Work.CurrentVersionID == nil || *v3.Work.CurrentVersionID != v3.Version.ID {
		t.Fatalf("v3 = %+v", v3)
	}

	// Version lookup by number and id.
	if got, err := owner.FindVersion(ctx, work.ID, "", 1); err != nil ||
		got == nil || got.ID != v1.Version.ID || got.Version != 1 {
		t.Fatalf("find version 1 = %+v err=%v", got, err)
	}
	if got, err := owner.FindVersion(ctx, work.ID, v2.Version.ID, 0); err != nil ||
		got == nil || got.ID != v2.Version.ID {
		t.Fatalf("find version by id = %+v err=%v", got, err)
	}
	if got, err := owner.FindVersion(ctx, work.ID, "", 99); err != nil || got != nil {
		t.Fatalf("find missing version = %+v err=%v, want nil", got, err)
	}
	if _, err := owner.FindVersion(ctx, work.ID, "not-a-uuid", 0); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("bad version uuid err = %v, want ErrInvalidInput", err)
	}
	if got, err := outsider.FindVersion(ctx, work.ID, "", 1); err != nil || got != nil {
		t.Fatalf("outsider find version = %+v err=%v, want nil", got, err)
	}

	// History list: newest first, limit/offset/total.
	history, total, err := owner.ListVersions(ctx, work.ID, 10, 0)
	if err != nil || total != 3 || len(history) != 3 ||
		history[0].Version != 3 || history[1].Version != 2 || history[2].Version != 1 {
		t.Fatalf("history = %+v total=%d err=%v", history, total, err)
	}
	paged, total, err := owner.ListVersions(ctx, work.ID, 1, 1)
	if err != nil || total != 3 || len(paged) != 1 || paged[0].Version != 2 {
		t.Fatalf("paged history = %+v total=%d err=%v", paged, total, err)
	}
	if _, _, err := owner.ListVersions(ctx, work.ID, 101, 0); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("oversized history limit err = %v, want ErrInvalidInput", err)
	}
	if _, _, err := owner.ListVersions(ctx, work.ID, 10, -1); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("negative history offset err = %v, want ErrInvalidInput", err)
	}
	if _, _, err := outsider.ListVersions(ctx, work.ID, 10, 0); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("outsider history err = %v, want ErrWorkNotFound", err)
	}

	// Delete historical version works; deleting the current version is refused.
	if deleted, err := owner.DeleteVersion(ctx, work.ID, 2); err != nil || !deleted {
		t.Fatalf("delete historical version = %v err=%v", deleted, err)
	}
	if got := countRows(t, "work_versions", "work_id = $1", work.ID); got != 2 {
		t.Fatalf("work_versions after delete = %d, want 2", got)
	}
	if _, err := owner.DeleteVersion(ctx, work.ID, 2); !errors.Is(err, store.ErrWorkVersionNotFound) {
		t.Fatalf("delete missing version err = %v, want ErrWorkVersionNotFound", err)
	}
	if _, err := owner.DeleteVersion(ctx, work.ID, 3); !errors.Is(err, store.ErrWorkVersionCurrent) {
		t.Fatalf("delete current version err = %v, want ErrWorkVersionCurrent", err)
	}

	// Publish an older version with a status override; the version row stays
	// immutable while the Work projection switches.
	clock.Advance(2 * time.Second)
	published, err := owner.PublishVersion(
		ctx, work.ID, 1, store.SetOptional(stringPtr("published")),
	)
	if err != nil {
		t.Fatalf("publish version 1: %v", err)
	}
	if published.Work.CurrentVersionID == nil ||
		*published.Work.CurrentVersionID != v1.Version.ID ||
		published.Work.Title == nil || *published.Work.Title != "Issue v1" ||
		published.Work.Status == nil || *published.Work.Status != "published" ||
		published.Work.URL == nil ||
		*published.Work.URL != "https://github.com/owner/repo/issues/1" ||
		published.Version.ID != v1.Version.ID ||
		published.Version.Status == nil || *published.Version.Status != "open" {
		t.Fatalf("published = %+v", published)
	}
	cleared, err := owner.PublishVersion(
		ctx, work.ID, 1, store.ClearOptional[*string](),
	)
	if err != nil || cleared.Work.Status != nil {
		t.Fatalf("publish with cleared status = %+v err=%v", cleared, err)
	}
	kept, err := owner.PublishVersion(ctx, work.ID, 1, store.Optional[*string]{})
	if err != nil || kept.Work.Status == nil || *kept.Work.Status != "open" {
		t.Fatalf("publish keeping version status = %+v err=%v", kept, err)
	}
	if _, err := owner.PublishVersion(ctx, work.ID, 99, store.Optional[*string]{}); !errors.Is(err, store.ErrWorkVersionNotFound) {
		t.Fatalf("publish missing version err = %v, want ErrWorkVersionNotFound", err)
	}
	if _, err := viewer.PublishVersion(ctx, work.ID, 1, store.Optional[*string]{}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer publish err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsider.PublishVersion(ctx, work.ID, 1, store.Optional[*string]{}); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("outsider publish err = %v, want ErrWorkNotFound", err)
	}

	// Creation guards and reference errors.
	if _, err := viewer.CreateVersion(ctx, store.CreateWorkVersionInput{
		WorkID: work.ID, ToolName: "gh", ToolIdentifier: "github",
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer create version err = %v, want ErrPermissionDenied", err)
	}
	if _, err := outsider.CreateVersion(ctx, store.CreateWorkVersionInput{
		WorkID: work.ID, ToolName: "gh", ToolIdentifier: "github",
	}); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("outsider create version err = %v, want ErrWorkNotFound", err)
	}
	if _, err := owner.CreateVersion(ctx, store.CreateWorkVersionInput{
		WorkID: work.ID, ToolName: "gh", ToolIdentifier: "github",
		ChangeType: "deleted",
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid change type err = %v, want ErrInvalidInput", err)
	}
	if _, err := owner.CreateVersion(ctx, store.CreateWorkVersionInput{
		WorkID: work.ID, ToolName: "gh", ToolIdentifier: "github",
		TopicID: stringPtr("tpc_missing"),
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing topic version err = %v, want ErrReferenceViolation", err)
	}
	if _, err := owner.CreateVersion(ctx, store.CreateWorkVersionInput{
		WorkID: work.ID, ToolName: "gh", ToolIdentifier: "github",
		CumulativeCost: stringPtr("not-a-number"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid numeric cost err = %v, want ErrInvalidInput", err)
	}
	if got := countRows(t, "work_versions", "work_id = $1", work.ID); got != 2 {
		t.Fatalf("failed version inserts changed count to %d, want 2", got)
	}

	// Purge cascades versions and project bindings.
	if _, err := projectWorks.Add(ctx, store.AddProjectWorkInput{
		ProjectID: "prj_ver", WorkID: work.ID, SortOrder: int32Ptr(1),
	}); err != nil {
		t.Fatalf("bind work to project: %v", err)
	}
	if got := countRows(t, "project_works", "work_id = $1", work.ID); got != 1 {
		t.Fatalf("project_works before purge = %d, want 1", got)
	}
	if purged, err := owner.Purge(ctx, work.ID); err != nil || !purged {
		t.Fatalf("purge work = %v err=%v", purged, err)
	}
	if got := countRows(t, "works", "id = $1", work.ID); got != 0 {
		t.Fatalf("works after purge = %d, want 0", got)
	}
	if got := countRows(t, "work_versions", "work_id = $1", work.ID); got != 0 {
		t.Fatalf("work_versions after purge = %d, want 0", got)
	}
	if got := countRows(t, "project_works", "work_id = $1", work.ID); got != 0 {
		t.Fatalf("project_works after purge = %d, want 0", got)
	}

	nilStore := store.NewWorkStore(nil, store.WorkStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-ver-a"),
	})
	if _, err := nilStore.CreateVersion(ctx, store.CreateWorkVersionInput{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store err = %v, want ErrNilDB", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := owner.ListVersions(canceled, work.ID, 10, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled list versions err = %v, want context.Canceled", err)
	}
}
