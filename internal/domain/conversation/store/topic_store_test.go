package store_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
)

func TestTopicStoreCreateFindUpdateRoundTrip(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertSession(t, "ses_a", "alice", nil)
	insertAgent(t, "agt_a", "alice", nil, "public")
	insertChatGroup(t, "grp_a", "alice", nil, "public")
	insertProject(t, "prj_a", "alice", nil)
	insertProjectDirectory(t, testProjectDirectoryID, "prj_a", nil)

	t0 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	clock := t0
	ctx := testContext(t)
	s := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice",
		Clock:  func() time.Time { return clock },
	})

	metadata := map[string]any{
		"reasoningConfig":   map[string]any{"effort": "high"},
		"onboardingSession": map[string]any{"step": "one"},
	}
	completedAt := t0.Add(time.Minute)
	created, err := s.Create(ctx, store.CreateTopicInput{
		Title:                     ptr("First topic"),
		Favorite:                  boolPtr(true),
		SessionID:                 ptr("ses_a"),
		Content:                   ptr("hello"),
		EditorData:                map[string]any{"blocks": []any{"x"}},
		AgentID:                   ptr("agt_a"),
		GroupID:                   ptr("grp_a"),
		ProjectID:                 ptr("prj_a"),
		ProjectWorkingDirectoryID: ptr(testProjectDirectoryID),
		ClientID:                  ptr("client-1"),
		Description:               ptr("description"),
		HistorySummary:            ptr("summary"),
		Metadata:                  metadata,
		Trigger:                   ptr("chat"),
		Mode:                      ptr("default"),
		Status:                    ptr("unread"),
		CompletedAt:               &completedAt,
		TotalCost:                 floatPtr(1.25),
		TotalInputTokens:          int64Ptr(10),
		TotalOutputTokens:         int64Ptr(20),
		TotalTokens:               int64Ptr(30),
		Cost:                      map[string]any{"total": float64(1.25)},
		Usage:                     map[string]any{"calls": float64(2)},
		Model:                     ptr("gpt-4o"),
		Provider:                  ptr("openai"),
		Visibility:                ptr("private"),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(created.ID, "tpc_") || len(created.ID) != 16 {
		t.Fatalf("generated id = %q, want tpc_<12>", created.ID)
	}
	if created.UserID != "alice" || created.WorkspaceID != nil {
		t.Fatalf("ownership = user %q workspace %v", created.UserID, created.WorkspaceID)
	}
	if created.Favorite == nil || !*created.Favorite {
		t.Fatalf("Favorite = %v, want true", created.Favorite)
	}
	if created.Title == nil || *created.Title != "First topic" {
		t.Fatalf("Title = %v", created.Title)
	}
	if created.SessionID == nil || *created.SessionID != "ses_a" ||
		created.AgentID == nil || *created.AgentID != "agt_a" ||
		created.GroupID == nil || *created.GroupID != "grp_a" ||
		created.ProjectID == nil || *created.ProjectID != "prj_a" ||
		created.ProjectWorkingDirectoryID == nil ||
		*created.ProjectWorkingDirectoryID != testProjectDirectoryID {
		t.Fatalf("references did not round-trip: %#v", created)
	}
	if created.Status == nil || *created.Status != "unread" ||
		created.Model == nil || *created.Model != "gpt-4o" ||
		created.Provider == nil || *created.Provider != "openai" ||
		created.Visibility == nil || *created.Visibility != "private" ||
		created.ClientID == nil || *created.ClientID != "client-1" {
		t.Fatalf("scalar columns did not round-trip: %#v", created)
	}
	if created.EditorData == nil ||
		!reflect.DeepEqual(created.EditorData, map[string]any{"blocks": []any{"x"}}) {
		t.Fatalf("EditorData = %#v", created.EditorData)
	}
	if !reflect.DeepEqual(created.Metadata, metadata) {
		t.Fatalf("Metadata = %#v, want %#v", created.Metadata, metadata)
	}
	if !reflect.DeepEqual(created.Cost, map[string]any{"total": float64(1.25)}) ||
		!reflect.DeepEqual(created.Usage, map[string]any{"calls": float64(2)}) {
		t.Fatalf("Cost/Usage = %#v / %#v", created.Cost, created.Usage)
	}
	if created.TotalCost == nil || *created.TotalCost != 1.25 ||
		created.TotalInputTokens == nil || *created.TotalInputTokens != 10 ||
		created.TotalOutputTokens == nil || *created.TotalOutputTokens != 20 ||
		created.TotalTokens == nil || *created.TotalTokens != 30 {
		t.Fatalf("usage rollup = %#v", created)
	}
	if created.CompletedAt == nil || !created.CompletedAt.Equal(completedAt) {
		t.Fatalf("CompletedAt = %v, want %v", created.CompletedAt, completedAt)
	}
	if !created.CreatedAt.Equal(t0) || !created.UpdatedAt.Equal(t0) || !created.AccessedAt.Equal(t0) {
		t.Fatalf("timestamps = %v / %v / %v, want %v",
			created.CreatedAt, created.UpdatedAt, created.AccessedAt, t0)
	}
	if created.DeletedAt != nil || created.IsDeleted != nil || created.SoftDeleted() {
		t.Fatalf("new row is soft-deleted: %#v", created)
	}

	// Create defaults: missing favorite writes false, missing status writes NULL.
	defaults, err := s.Create(ctx, store.CreateTopicInput{Title: ptr("Defaults")})
	if err != nil {
		t.Fatalf("Create defaults: %v", err)
	}
	if defaults.Favorite == nil || *defaults.Favorite {
		t.Fatalf("default Favorite = %v, want false", defaults.Favorite)
	}
	if defaults.Status != nil {
		t.Fatalf("default Status = %v, want NULL", *defaults.Status)
	}
	if defaults.Metadata != nil || defaults.EditorData != nil || defaults.Cost != nil || defaults.Usage != nil {
		t.Fatalf("default json columns not NULL: %#v", defaults)
	}

	found, err := s.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if found == nil || !reflect.DeepEqual(found, created) {
		t.Fatalf("FindByID = %#v, want %#v", found, created)
	}
	foundDefault, err := s.FindByID(ctx, defaults.ID)
	if err != nil || foundDefault == nil || foundDefault.Status != nil {
		t.Fatalf("FindByID defaults = %#v, %v", foundDefault, err)
	}

	byIDs, err := s.FindByIDs(ctx, []string{
		defaults.ID, created.ID, defaults.ID, "missing", created.ID,
	})
	if err != nil {
		t.Fatalf("FindByIDs: %v", err)
	}
	if got := topicIDs(byIDs); !reflect.DeepEqual(got, []string{defaults.ID, created.ID}) {
		t.Fatalf("FindByIDs ids = %v", got)
	}

	// Update every mutable column, including explicit clears.
	t1 := t0.Add(2 * time.Hour)
	clock = t1
	updatedTitle := "Updated title"
	updatedEditor := map[string]any{"blocks": []any{"y"}}
	updatedMetadata := map[string]any{"fresh": "metadata"}
	updatedStatus := "active"
	updatedModel := "claude-sonnet"
	updatedProvider := "anthropic"
	rec, err := s.Update(ctx, created.ID, store.TopicUpdate{
		Title:                     store.SetOptional(&updatedTitle),
		Favorite:                  store.SetOptional(boolPtr(false)),
		SessionID:                 store.ClearOptional[*string](),
		Content:                   store.SetOptional(ptr("new content")),
		EditorData:                store.SetOptional[any](updatedEditor),
		AgentID:                   store.SetOptional(ptr("agt_a")),
		GroupID:                   store.ClearOptional[*string](),
		ProjectID:                 store.ClearOptional[*string](),
		ProjectWorkingDirectoryID: store.ClearOptional[*string](),
		ClientID:                  store.SetOptional(ptr("client-2")),
		Description:               store.SetOptional(ptr("new description")),
		HistorySummary:            store.SetOptional(ptr("new summary")),
		Metadata:                  store.SetOptional(updatedMetadata),
		Trigger:                   store.SetOptional(ptr("api")),
		Mode:                      store.SetOptional(ptr("test")),
		Status:                    store.SetOptional(&updatedStatus),
		CompletedAt:               store.ClearOptional[*time.Time](),
		TotalCost:                 store.SetOptional(floatPtr(2.5)),
		TotalInputTokens:          store.SetOptional(int64Ptr(100)),
		TotalOutputTokens:         store.SetOptional(int64Ptr(200)),
		TotalTokens:               store.SetOptional(int64Ptr(300)),
		Cost:                      store.SetOptional(map[string]any{"total": float64(2.5)}),
		Usage:                     store.SetOptional(map[string]any{"calls": float64(4)}),
		Model:                     store.SetOptional(&updatedModel),
		Provider:                  store.SetOptional(&updatedProvider),
		Visibility:                store.SetOptional(ptr("public")),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if rec == nil {
		t.Fatal("Update returned nil record")
	}
	if rec.Title == nil || *rec.Title != updatedTitle ||
		rec.Favorite == nil || *rec.Favorite ||
		rec.SessionID != nil || rec.GroupID != nil || rec.ProjectID != nil ||
		rec.ProjectWorkingDirectoryID != nil || rec.CompletedAt != nil {
		t.Fatalf("Update clears/replacements wrong: %#v", rec)
	}
	if rec.Content == nil || *rec.Content != "new content" ||
		rec.ClientID == nil || *rec.ClientID != "client-2" ||
		rec.Status == nil || *rec.Status != "active" ||
		rec.Model == nil || *rec.Model != "claude-sonnet" ||
		rec.Provider == nil || *rec.Provider != "anthropic" ||
		rec.Visibility == nil || *rec.Visibility != "public" ||
		rec.AgentID == nil || *rec.AgentID != "agt_a" {
		t.Fatalf("Update values wrong: %#v", rec)
	}
	if !reflect.DeepEqual(rec.Metadata, updatedMetadata) ||
		!reflect.DeepEqual(rec.EditorData, updatedEditor) ||
		!reflect.DeepEqual(rec.Cost, map[string]any{"total": float64(2.5)}) ||
		!reflect.DeepEqual(rec.Usage, map[string]any{"calls": float64(4)}) {
		t.Fatalf("updated json fields wrong: %#v", rec)
	}
	if rec.TotalCost == nil || *rec.TotalCost != 2.5 ||
		rec.TotalTokens == nil || *rec.TotalTokens != 300 {
		t.Fatalf("updated rollups wrong: %#v", rec)
	}
	if !rec.UpdatedAt.Equal(t1) || !rec.CreatedAt.Equal(t0) || !rec.AccessedAt.Equal(t0) {
		t.Fatalf("Update timestamps = %v / %v / %v", rec.CreatedAt, rec.UpdatedAt, rec.AccessedAt)
	}

	// Empty patch still advances updated_at.
	t2 := t1.Add(30 * time.Minute)
	clock = t2
	emptyPatch, err := s.Update(ctx, created.ID, store.TopicUpdate{})
	if err != nil || emptyPatch == nil {
		t.Fatalf("Update empty patch = %#v, %v", emptyPatch, err)
	}
	if !emptyPatch.UpdatedAt.Equal(t2) || *emptyPatch.Title != updatedTitle {
		t.Fatalf("empty patch result = %#v", emptyPatch)
	}

	// MarkRead only acts on unread rows.
	unread := "unread"
	if _, err := s.Update(ctx, created.ID, store.TopicUpdate{
		Status: store.SetOptional(&unread),
	}); err != nil {
		t.Fatalf("set unread: %v", err)
	}
	t3 := t2.Add(15 * time.Minute)
	clock = t3
	read, err := s.MarkRead(ctx, created.ID)
	if err != nil || read == nil {
		t.Fatalf("MarkRead = %#v, %v", read, err)
	}
	if read.Status == nil || *read.Status != "active" || !read.UpdatedAt.Equal(t3) {
		t.Fatalf("MarkRead result = %#v", read)
	}
	again, err := s.MarkRead(ctx, created.ID)
	if err != nil || again != nil {
		t.Fatalf("second MarkRead = %#v, %v, want nil,nil", again, err)
	}

	// UpdateMetadata merges under lock and does not advance updated_at.
	if _, err := s.Update(ctx, created.ID, store.TopicUpdate{
		Metadata: store.SetOptional(map[string]any{
			"keep":              "value",
			"onboardingSession": map[string]any{"step": "one"},
		}),
		Status: store.SetOptional(&updatedStatus),
	}); err != nil {
		t.Fatalf("reset metadata: %v", err)
	}
	beforeMerge, err := s.FindByID(ctx, created.ID)
	if err != nil || beforeMerge == nil {
		t.Fatalf("read before merge: %#v, %v", beforeMerge, err)
	}
	clock = t3.Add(time.Hour)
	merged, err := s.UpdateMetadata(ctx, created.ID, map[string]any{
		"added":             float64(2),
		"nullValue":         nil,
		"onboardingSession": map[string]any{"step": "two"},
	})
	if err != nil || merged == nil {
		t.Fatalf("UpdateMetadata = %#v, %v", merged, err)
	}
	wantMetadata := map[string]any{
		"keep":              "value",
		"added":             float64(2),
		"nullValue":         nil,
		"onboardingSession": map[string]any{"step": "two"},
	}
	if !reflect.DeepEqual(merged.Metadata, wantMetadata) {
		t.Fatalf("merged metadata = %#v, want %#v", merged.Metadata, wantMetadata)
	}
	if !merged.UpdatedAt.Equal(beforeMerge.UpdatedAt) {
		t.Fatalf("UpdateMetadata changed updated_at: %v -> %v",
			beforeMerge.UpdatedAt, merged.UpdatedAt)
	}

	// Clearing metadata writes SQL NULL and reads back nil.
	cleared, err := s.Update(ctx, created.ID, store.TopicUpdate{
		Metadata: store.ClearOptional[map[string]any](),
	})
	if err != nil || cleared == nil || cleared.Metadata != nil {
		t.Fatalf("clear metadata = %#v, %v", cleared, err)
	}

	// Missing rows return nil,nil for read/update/metadata/mark-read.
	for name, call := range map[string]func() error{
		"Update": func() error {
			rec, err := s.Update(ctx, "missing", store.TopicUpdate{Title: store.SetOptional(ptr("x"))})
			if err == nil && rec != nil {
				t.Fatal("Update missing returned a record")
			}
			return err
		},
		"UpdateMetadata": func() error {
			rec, err := s.UpdateMetadata(ctx, "missing", map[string]any{"a": "b"})
			if err == nil && rec != nil {
				t.Fatal("UpdateMetadata missing returned a record")
			}
			return err
		},
		"MarkRead": func() error {
			rec, err := s.MarkRead(ctx, "missing")
			if err == nil && rec != nil {
				t.Fatal("MarkRead missing returned a record")
			}
			return err
		},
	} {
		if err := call(); err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
	if rec, err := s.FindByID(ctx, "missing"); err != nil || rec != nil {
		t.Fatalf("FindByID missing = %#v, %v", rec, err)
	}
	if rec, err := s.FindByID(ctx, ""); err != nil || rec != nil {
		t.Fatalf("FindByID empty = %#v, %v", rec, err)
	}
}

func TestTopicStoreJSONNullAndNULLRoundTrip(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	s := store.NewTopicStore(testDB, store.TopicStoreOptions{UserID: "alice"})

	insertTopicRow(t, topicFixture{
		ID:     "t_null",
		UserID: "alice",
	})
	rec, err := s.FindByID(ctx, "t_null")
	if err != nil || rec == nil {
		t.Fatalf("FindByID NULL row = %#v, %v", rec, err)
	}
	if rec.Metadata != nil || rec.EditorData != nil || rec.Cost != nil || rec.Usage != nil {
		t.Fatalf("SQL NULL json decoded non-nil: %#v", rec)
	}
	if rec.Favorite != nil || rec.IsDeleted != nil || rec.Title != nil ||
		rec.Status != nil || rec.Visibility != nil || rec.SessionID != nil ||
		rec.AgentID != nil || rec.GroupID != nil || rec.ProjectID != nil ||
		rec.ProjectWorkingDirectoryID != nil || rec.DeletedAt != nil {
		t.Fatalf("SQL NULL columns did not decode to nil pointers: %#v", rec)
	}

	// JSON null and non-object JSON decode to nil maps; editor_data keeps
	// arbitrary JSON values.
	insertTopicRow(t, topicFixture{
		ID:         "t_json",
		UserID:     "alice",
		Metadata:   map[string]any{"seed": "value"},
		EditorData: map[string]any{"seed": "value"},
		Cost:       map[string]any{"seed": "value"},
		Usage:      map[string]any{"seed": "value"},
	})
	execSQL(t, `UPDATE topics SET
		metadata = 'null'::jsonb,
		editor_data = '42'::jsonb,
		cost = '[]'::jsonb,
		usage = 'null'::jsonb
		WHERE id = 't_json'`)
	rec, err = s.FindByID(ctx, "t_json")
	if err != nil || rec == nil {
		t.Fatalf("FindByID JSON row = %#v, %v", rec, err)
	}
	if rec.Metadata != nil || rec.Cost != nil || rec.Usage != nil {
		t.Fatalf("JSON null/non-object maps = %#v / %#v / %#v", rec.Metadata, rec.Cost, rec.Usage)
	}
	if rec.EditorData != float64(42) {
		t.Fatalf("EditorData = %#v, want float64(42)", rec.EditorData)
	}

	// An empty object is distinct from NULL and decodes to a non-nil empty map.
	execSQL(t, `UPDATE topics SET metadata = '{}'::jsonb, cost = '{}'::jsonb WHERE id = 't_json'`)
	rec, err = s.FindByID(ctx, "t_json")
	if err != nil || rec == nil {
		t.Fatalf("FindByID empty object = %#v, %v", rec, err)
	}
	if rec.Metadata == nil || len(rec.Metadata) != 0 || rec.Cost == nil || len(rec.Cost) != 0 {
		t.Fatalf("empty object metadata/cost = %#v / %#v", rec.Metadata, rec.Cost)
	}
}

func TestTopicStoreCreateExplicitIDAndBatchCreate(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	ctx := testContext(t)
	at := time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC)
	s := store.NewTopicStore(testDB, store.TopicStoreOptions{
		UserID: "alice",
		Clock:  fixedClock(at),
	})

	explicit, err := s.Create(ctx, store.CreateTopicInput{
		ID:       "tpc_explicit",
		Title:    ptr("explicit"),
		Favorite: boolPtr(true),
		Metadata: map[string]any{"k": "v"},
	})
	if err != nil {
		t.Fatalf("Create explicit id: %v", err)
	}
	if explicit.ID != "tpc_explicit" || !explicit.CreatedAt.Equal(at) {
		t.Fatalf("explicit create = %#v", explicit)
	}

	batch, err := s.BatchCreate(ctx, []store.CreateTopicInput{
		{ID: "tpc_b1", Title: ptr("b1"), Favorite: boolPtr(true)},
		{ID: "tpc_b2", Title: ptr("b2")},
	})
	if err != nil {
		t.Fatalf("BatchCreate: %v", err)
	}
	if got := topicIDs(batch); !reflect.DeepEqual(got, []string{"tpc_b1", "tpc_b2"}) {
		t.Fatalf("BatchCreate ids = %v", got)
	}
	if batch[0].Favorite == nil || !*batch[0].Favorite ||
		batch[1].Favorite == nil || *batch[1].Favorite {
		t.Fatalf("BatchCreate favorites = %v / %v", batch[0].Favorite, batch[1].Favorite)
	}
	if batch[0].CreatedAt != batch[1].CreatedAt || !batch[0].CreatedAt.Equal(at) {
		t.Fatalf("BatchCreate timestamps = %v / %v", batch[0].CreatedAt, batch[1].CreatedAt)
	}

	empty, err := s.BatchCreate(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("BatchCreate empty = %#v, %v", empty, err)
	}

	// A failing item rolls the whole batch back.
	_, err = s.BatchCreate(ctx, []store.CreateTopicInput{
		{ID: "tpc_rollback", Title: ptr("will rollback")},
		{ID: "tpc_b1", Title: ptr("duplicate id")},
	})
	if !errors.Is(err, store.ErrTopicIDConflict) {
		t.Fatalf("BatchCreate duplicate = %v, want ErrTopicIDConflict", err)
	}
	if rec, err := s.FindByID(ctx, "tpc_rollback"); err != nil || rec != nil {
		t.Fatalf("rolled back batch row visible: %#v, %v", rec, err)
	}
}
