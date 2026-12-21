package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/store"
)

func TestWorkStoreCreateFindListUpdateAndSoftDeleteScope(t *testing.T) {
	resetWorkTestTables(t)
	for _, id := range []string{"owner", "member", "viewer", "outsider"} {
		mustInsertUser(t, id)
	}
	t0 := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	seedWorkspace(t, "ws-work-a", "owner", "Work Workspace A", "ws-work-a", t0)
	seedWorkspace(t, "ws-work-b", "outsider", "Work Workspace B", "ws-work-b", t0)
	seedMember(t, "ws-work-a", "member", "member", t0)
	seedMember(t, "ws-work-a", "viewer", "viewer", t0)
	seedWorkTopic(t, "tpc_origin", "ws-work-a", "owner")
	seedProjectAgent(t, "agt_origin", "owner", stringPtr("ws-work-a"), "public")
	seedWorkDocument(t, "doc_1", "ws-work-a", "owner")

	clock := &mutableProjectClock{now: t0}
	owner := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-work-a"),
		Clock:       clock.Now,
	})
	member := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "member",
		WorkspaceID: stringPtr("ws-work-a"),
		Clock:       clock.Now,
	})
	viewer := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "viewer",
		WorkspaceID: stringPtr("ws-work-a"),
		Clock:       clock.Now,
	})
	outsider := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID:      "outsider",
		WorkspaceID: stringPtr("ws-work-b"),
		Clock:       clock.Now,
	})
	personal := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID: "owner",
		Clock:  clock.Now,
	})
	otherPersonal := store.NewWorkStore(testDB, store.WorkStoreOptions{
		UserID: "member",
		Clock:  clock.Now,
	})
	ctx := context.Background()

	created := mustCreateWork(t, owner, store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "link",
		ResourceID:     stringPtr("https://example.com/a"),
		Title:          stringPtr("Alpha Work"),
		Description:    stringPtr("first description"),
		Identifier:     stringPtr("ALPHA-1"),
		Status:         stringPtr("open"),
		URL:            stringPtr("https://example.com/a"),
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
		OriginTopicID:  stringPtr("tpc_origin"),
		OriginAgentID:  stringPtr("agt_origin"),
		Visibility:     "public",
		Metadata:       map[string]any{"agentEditable": true},
	})
	if !strings.HasPrefix(created.ID, "wk_") || created.UserID != "owner" ||
		created.WorkspaceID == nil || *created.WorkspaceID != "ws-work-a" ||
		created.CurrentVersionID != nil || created.Type != "external" ||
		created.ResourceType != "link" || created.Visibility != "public" ||
		created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() ||
		created.DeletedAt != nil || created.IsDeleted != nil {
		t.Fatalf("created work = %+v", created)
	}
	if created.Title == nil || *created.Title != "Alpha Work" ||
		created.Description == nil || *created.Description != "first description" ||
		created.Identifier == nil || *created.Identifier != "ALPHA-1" ||
		created.Status == nil || *created.Status != "open" ||
		created.URL == nil || *created.URL != "https://example.com/a" ||
		created.OriginTopicID == nil || *created.OriginTopicID != "tpc_origin" ||
		created.OriginAgentID == nil || *created.OriginAgentID != "agt_origin" {
		t.Fatalf("created work fields = %+v", created)
	}
	if created.Metadata == nil || created.Metadata["agentEditable"] != true {
		t.Fatalf("created work metadata = %#v", created.Metadata)
	}

	defaulted := mustCreateWork(t, member, store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "note",
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
	})
	if defaulted.Visibility != "private" || defaulted.UserID != "member" ||
		defaulted.WorkspaceID == nil || *defaulted.WorkspaceID != "ws-work-a" {
		t.Fatalf("defaulted work = %+v", defaulted)
	}

	// Duplicate resource identity conflicts inside one scope; explicit id
	// duplicates conflict on works_pkey.
	if _, err := owner.Create(ctx, store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "link",
		ResourceID:     stringPtr("https://example.com/a"),
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
		Visibility:     "public",
	}); !errors.Is(err, store.ErrWorkResourceConflict) {
		t.Fatalf("duplicate resource err = %v, want ErrWorkResourceConflict", err)
	}
	if _, err := owner.Create(ctx, store.CreateWorkInput{
		ID:             created.ID,
		Type:           "external",
		ResourceType:   "other",
		ResourceID:     stringPtr("other-resource"),
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
		Visibility:     "public",
	}); !errors.Is(err, store.ErrWorkIDConflict) {
		t.Fatalf("duplicate id err = %v, want ErrWorkIDConflict", err)
	}
	// Same resource in another workspace and in personal scope is independent.
	outsideRecord := mustCreateWork(t, outsider, store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "link",
		ResourceID:     stringPtr("https://example.com/a"),
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
		Visibility:     "public",
	})
	personalRecord := mustCreateWork(t, personal, store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "link",
		ResourceID:     stringPtr("https://example.com/a"),
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
	})
	if personalRecord.WorkspaceID != nil || personalRecord.Visibility != "private" {
		t.Fatalf("personal work = %+v", personalRecord)
	}
	if outsideRecord.WorkspaceID == nil || *outsideRecord.WorkspaceID != "ws-work-b" {
		t.Fatalf("outside work = %+v", outsideRecord)
	}

	// Invalid create inputs and references.
	for _, input := range []store.CreateWorkInput{
		{ResourceType: "link", ToolName: "t", ToolIdentifier: "p"},
		{Type: "x", ToolName: "t", ToolIdentifier: "p"},
		{Type: "x", ResourceType: "link", ToolIdentifier: "p"},
		{Type: "x", ResourceType: "link", ToolName: "t"},
		{Type: "x", ResourceType: "link", ToolName: "t", ToolIdentifier: "p", Visibility: "shared"},
	} {
		if _, err := owner.Create(ctx, input); !errors.Is(err, store.ErrInvalidInput) {
			t.Fatalf("invalid create %+v err = %v, want ErrInvalidInput", input, err)
		}
	}
	if _, err := owner.Create(ctx, store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "link",
		ResourceID:     stringPtr("bad-topic"),
		OriginTopicID:  stringPtr("tpc_missing"),
		ToolName:       "createWork",
		ToolIdentifier: "lobe-work",
	}); !errors.Is(err, store.ErrReferenceViolation) {
		t.Fatalf("missing origin topic err = %v, want ErrReferenceViolation", err)
	}

	// Scope and visibility reads.
	if got, err := owner.FindByID(ctx, created.ID); err != nil || got == nil || got.ID != created.ID {
		t.Fatalf("owner find public work = %+v err=%v", got, err)
	}
	if got, err := member.FindByID(ctx, created.ID); err != nil || got == nil || got.ID != created.ID {
		t.Fatalf("member find public work = %+v err=%v", got, err)
	}
	if got, err := member.FindByID(ctx, defaulted.ID); err != nil || got == nil || got.ID != defaulted.ID {
		t.Fatalf("member find own private work = %+v err=%v", got, err)
	}
	if got, err := owner.FindByID(ctx, defaulted.ID); err != nil || got != nil {
		t.Fatalf("owner find member private work = %+v err=%v, want nil", got, err)
	}
	if got, err := viewer.FindByID(ctx, created.ID); err != nil || got == nil || got.ID != created.ID {
		t.Fatalf("viewer find public work = %+v err=%v", got, err)
	}
	if got, err := outsider.FindByID(ctx, created.ID); err != nil || got != nil {
		t.Fatalf("outsider find cross-workspace work = %+v err=%v, want nil", got, err)
	}
	if got, err := owner.FindByID(ctx, personalRecord.ID); err != nil || got != nil {
		t.Fatalf("workspace store find personal work = %+v err=%v, want nil", got, err)
	}
	if got, err := otherPersonal.FindByID(ctx, personalRecord.ID); err != nil || got != nil {
		t.Fatalf("other personal find work = %+v err=%v, want nil", got, err)
	}
	if got, err := personal.FindByID(ctx, personalRecord.ID); err != nil || got == nil || got.ID != personalRecord.ID {
		t.Fatalf("personal find own work = %+v err=%v", got, err)
	}
	if got, err := owner.FindByID(ctx, "wk_missing"); err != nil || got != nil {
		t.Fatalf("missing work = %+v err=%v, want nil", got, err)
	}

	// Viewer reads succeed; writes are rejected.
	if _, err := viewer.Create(ctx, workBaseInput("viewer-create")); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer create err = %v, want ErrPermissionDenied", err)
	}
	if _, err := viewer.Update(ctx, created.ID, store.WorkUpdate{
		Title: store.SetOptional(stringPtr("viewer edit")),
	}); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer update err = %v, want ErrPermissionDenied", err)
	}
	if _, err := viewer.SoftDelete(ctx, created.ID); !errors.Is(err, store.ErrPermissionDenied) {
		t.Fatalf("viewer delete err = %v, want ErrPermissionDenied", err)
	}

	// Personal mode requires ownership.
	if _, err := personal.Update(ctx, created.ID, store.WorkUpdate{
		Title: store.SetOptional(stringPtr("cross scope")),
	}); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("personal update workspace work err = %v, want ErrWorkNotFound", err)
	}

	// Update with tri-state patches and metadata clearing.
	clock.Advance(2 * time.Second)
	updated, err := owner.Update(ctx, created.ID, store.WorkUpdate{
		Title:       store.SetOptional(stringPtr("Alpha Work v2")),
		Description: store.ClearOptional[*string](),
		Identifier:  store.SetOptional(stringPtr("ALPHA-2")),
		Status:      store.SetOptional(stringPtr("in_progress")),
		URL:         store.ClearOptional[*string](),
		Visibility:  store.SetOptional("private"),
		Metadata:    store.ClearOptional[map[string]any](),
	})
	if err != nil {
		t.Fatalf("owner update work: %v", err)
	}
	if updated.Title == nil || *updated.Title != "Alpha Work v2" ||
		updated.Description != nil || updated.URL != nil ||
		updated.Identifier == nil || *updated.Identifier != "ALPHA-2" ||
		updated.Status == nil || *updated.Status != "in_progress" ||
		updated.Visibility != "private" || updated.Metadata != nil ||
		!updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated work = %+v", updated)
	}
	if got, err := member.FindByID(ctx, created.ID); err != nil || got != nil {
		t.Fatalf("member find newly private work = %+v err=%v, want nil", got, err)
	}
	updated, err = owner.Update(ctx, created.ID, store.WorkUpdate{
		Visibility: store.SetOptional("public"),
		Metadata:   store.SetOptional(map[string]any{"agentEditable": true, "source": "test"}),
	})
	if err != nil || updated.Visibility != "public" || updated.Metadata["source"] != "test" {
		t.Fatalf("restore visibility/metadata = %+v err=%v", updated, err)
	}
	if _, err := owner.Update(ctx, created.ID, store.WorkUpdate{
		Visibility: store.SetOptional("shared"),
	}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid visibility update err = %v, want ErrInvalidInput", err)
	}
	if _, err := owner.Update(ctx, "wk_missing", store.WorkUpdate{
		Title: store.SetOptional(stringPtr("missing")),
	}); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("update missing work err = %v, want ErrWorkNotFound", err)
	}

	// UpdateStatus sets and clears, rejecting blank values.
	statusUpdated, err := owner.UpdateStatus(ctx, created.ID, store.SetOptional(stringPtr(" done ")))
	if err != nil || statusUpdated.Status == nil || *statusUpdated.Status != "done" {
		t.Fatalf("update status = %+v err=%v", statusUpdated, err)
	}
	statusCleared, err := owner.UpdateStatus(ctx, created.ID, store.ClearOptional[*string]())
	if err != nil || statusCleared.Status != nil {
		t.Fatalf("clear status = %+v err=%v", statusCleared, err)
	}
	if _, err := owner.UpdateStatus(ctx, created.ID, store.SetOptional(stringPtr("  "))); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("blank status err = %v, want ErrInvalidInput", err)
	}
	if _, err := owner.UpdateStatus(ctx, created.ID, store.Optional[*string]{}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("missing status err = %v, want ErrInvalidInput", err)
	}

	// List filters, search and keyset pagination.
	clock.Advance(2 * time.Second)
	second := mustCreateWork(t, owner, store.CreateWorkInput{
		Type:           "document",
		ResourceType:   "document",
		ResourceID:     stringPtr("doc_1"),
		Title:          stringPtr("Beta Report"),
		Identifier:     stringPtr("BETA-1"),
		ToolName:       "registerDocument",
		ToolIdentifier: "lobe-document",
		OriginTopicID:  stringPtr("tpc_origin"),
		OriginAgentID:  stringPtr("agt_origin"),
		Visibility:     "public",
	})
	clock.Advance(2 * time.Second)
	third := mustCreateWork(t, owner, store.CreateWorkInput{
		Type:           "external",
		ResourceType:   "github_pull_request",
		ResourceID:     stringPtr("owner/repo#7"),
		Title:          stringPtr("Gamma PR 100%"),
		ToolName:       "gh",
		ToolIdentifier: "github",
		Visibility:     "public",
	})
	_ = second

	page, err := owner.List(ctx, store.WorkListParams{Limit: 10})
	if err != nil {
		t.Fatalf("owner list works: %v", err)
	}
	if len(page.Items) != 3 || page.NextCursor != "" {
		t.Fatalf("owner list page = %+v", page)
	}
	if page.Items[0].ID != third.ID || page.Items[1].ID != second.ID || page.Items[2].ID != created.ID {
		t.Fatalf("list order = %s, %s, %s", page.Items[0].ID, page.Items[1].ID, page.Items[2].ID)
	}

	page1, err := owner.List(ctx, store.WorkListParams{Limit: 2})
	if err != nil || len(page1.Items) != 2 || page1.NextCursor == "" {
		t.Fatalf("page1 = %+v err=%v", page1, err)
	}
	if page1.Items[0].ID != third.ID || page1.Items[1].ID != second.ID {
		t.Fatalf("page1 order = %s, %s", page1.Items[0].ID, page1.Items[1].ID)
	}
	page2, err := owner.List(ctx, store.WorkListParams{Limit: 2, Cursor: page1.NextCursor})
	if err != nil || len(page2.Items) != 1 || page2.NextCursor != "" || page2.Items[0].ID != created.ID {
		t.Fatalf("page2 = %+v err=%v", page2, err)
	}
	if badCursor, err := owner.List(ctx, store.WorkListParams{Limit: 10, Cursor: "garbage"}); err != nil || len(badCursor.Items) != 3 {
		t.Fatalf("invalid cursor should fall back to first page: %+v err=%v", badCursor, err)
	}

	typeFilter := "document"
	if got, err := owner.List(ctx, store.WorkListParams{Type: &typeFilter}); err != nil ||
		len(got.Items) != 1 || got.Items[0].ID != second.ID {
		t.Fatalf("type filter = %+v err=%v", got, err)
	}
	resourceType := "github_pull_request"
	if got, err := owner.List(ctx, store.WorkListParams{ResourceType: &resourceType}); err != nil ||
		len(got.Items) != 1 || got.Items[0].ID != third.ID {
		t.Fatalf("resource type filter = %+v err=%v", got, err)
	}
	public := "public"
	if got, err := owner.List(ctx, store.WorkListParams{Visibility: &public, Limit: 10}); err != nil ||
		len(got.Items) != 3 {
		t.Fatalf("visibility filter = %+v err=%v", got, err)
	}
	originTopic := "tpc_origin"
	if got, err := owner.List(ctx, store.WorkListParams{OriginTopicID: &originTopic}); err != nil ||
		len(got.Items) != 2 {
		t.Fatalf("origin topic filter = %+v err=%v", got, err)
	}
	originAgent := "agt_origin"
	if got, err := owner.List(ctx, store.WorkListParams{OriginAgentID: &originAgent}); err != nil ||
		len(got.Items) != 2 {
		t.Fatalf("origin agent filter = %+v err=%v", got, err)
	}
	if got, err := owner.List(ctx, store.WorkListParams{Search: "beta"}); err != nil ||
		len(got.Items) != 1 || got.Items[0].ID != second.ID {
		t.Fatalf("search filter = %+v err=%v", got, err)
	}
	if got, err := owner.List(ctx, store.WorkListParams{Search: "100%"}); err != nil ||
		len(got.Items) != 1 || got.Items[0].ID != third.ID {
		t.Fatalf("literal percent search = %+v err=%v", got, err)
	}
	statusFilter := "done"
	if got, err := owner.List(ctx, store.WorkListParams{Status: &statusFilter}); err != nil ||
		len(got.Items) != 0 {
		t.Fatalf("cleared status filter = %+v err=%v", got, err)
	}
	if _, err := owner.List(ctx, store.WorkListParams{Limit: 101}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("oversized list limit err = %v, want ErrInvalidInput", err)
	}

	// Viewer/member list visibility and cross-workspace isolation.
	if got, err := member.List(ctx, store.WorkListParams{Limit: 10}); err != nil || len(got.Items) != 4 {
		t.Fatalf("member list = %+v err=%v, want 4 (3 public + own private)", got, err)
	}
	if got, err := outsider.List(ctx, store.WorkListParams{Limit: 10}); err != nil ||
		len(got.Items) != 1 || got.Items[0].ID != outsideRecord.ID {
		t.Fatalf("outsider list = %+v err=%v", got, err)
	}
	if got, err := personal.List(ctx, store.WorkListParams{Limit: 10}); err != nil ||
		len(got.Items) != 1 || got.Items[0].ID != personalRecord.ID {
		t.Fatalf("personal list = %+v err=%v", got, err)
	}

	// Soft delete hides from find/list; restore brings the same row back;
	// purge hard-deletes it.
	deleted, err := member.SoftDelete(ctx, defaulted.ID)
	if err != nil || !deleted {
		t.Fatalf("soft delete own work = %v err=%v", deleted, err)
	}
	if got, err := member.FindByID(ctx, defaulted.ID); err != nil || got != nil {
		t.Fatalf("find soft-deleted work = %+v err=%v, want nil", got, err)
	}
	if items, err := memberListItems(ctx, member); err != nil || len(items) != 3 {
		t.Fatalf("member list after delete = %d err=%v, want 3", len(items), err)
	}
	if _, err := member.SoftDelete(ctx, defaulted.ID); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("second soft delete err = %v, want ErrWorkNotFound", err)
	}
	if _, err := owner.Restore(ctx, defaulted.ID); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("owner restore member private err = %v, want ErrWorkNotFound", err)
	}
	restored, err := member.Restore(ctx, defaulted.ID)
	if err != nil || restored.ID != defaulted.ID || restored.IsDeleted != nil || restored.DeletedAt != nil {
		t.Fatalf("restore work = %+v err=%v", restored, err)
	}
	if got, err := member.FindByID(ctx, defaulted.ID); err != nil || got == nil || got.ID != defaulted.ID {
		t.Fatalf("find restored work = %+v err=%v", got, err)
	}
	if purged, err := owner.Purge(ctx, second.ID); err != nil || !purged {
		t.Fatalf("purge work = %v err=%v", purged, err)
	}
	if got, err := owner.FindByID(ctx, second.ID); err != nil || got != nil {
		t.Fatalf("find purged work = %+v err=%v, want nil", got, err)
	}
	if _, err := owner.Restore(ctx, second.ID); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("restore purged work err = %v, want ErrWorkNotFound", err)
	}
	if _, err := owner.Purge(ctx, second.ID); !errors.Is(err, store.ErrWorkNotFound) {
		t.Fatalf("purge missing work err = %v, want ErrWorkNotFound", err)
	}

	// Nil DB and cancellation surface typed errors.
	nilStore := store.NewWorkStore(nil, store.WorkStoreOptions{
		UserID:      "owner",
		WorkspaceID: stringPtr("ws-work-a"),
	})
	if _, err := nilStore.FindByID(ctx, created.ID); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil store err = %v, want ErrNilDB", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := owner.FindByID(canceled, created.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled find err = %v, want context.Canceled", err)
	}
}

func memberListItems(ctx context.Context, works *store.WorkStore) ([]store.WorkRecord, error) {
	page, err := works.List(ctx, store.WorkListParams{Limit: 10})
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}
