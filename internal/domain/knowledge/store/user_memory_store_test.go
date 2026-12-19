package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/store"
)

func fixedUserMemoryClock(value time.Time) func() time.Time {
	return func() time.Time { return value }
}

func TestUserMemoryStoreParentLifecycleAndIsolation(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	baseTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	clock := fixedUserMemoryClock(baseTime)
	alice := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "alice",
		Clock:  clock,
	})
	bob := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "bob",
		Clock:  clock,
	})
	ctx := testContext(t)

	captured := baseTime.Add(-time.Hour)
	created, err := alice.CreateMemory(ctx, store.CreateUserMemoryInput{
		MemoryCategory: ptr("work"),
		MemoryLayer:    ptr("context"),
		MemoryType:     ptr("topic"),
		Title:          ptr("Alpha project"),
		Summary:        ptr("summary"),
		Details:        ptr("details"),
		Status:         ptr("active"),
		State:          ptr("active"),
		Tags:           []string{"work", "alpha"},
		CapturedAt:     &captured,
		Metadata:       map[string]any{"sourceId": "tpc_1"},
	})
	if err != nil {
		t.Fatalf("CreateMemory: %v", err)
	}
	if !strings.HasPrefix(created.ID, "mem_") || len(created.ID) != len("mem_")+12 {
		t.Fatalf("generated id = %q, want mem_<12>", created.ID)
	}
	if created.UserID == nil || *created.UserID != "alice" {
		t.Fatalf("user_id = %v, want alice", created.UserID)
	}
	if created.Title == nil || *created.Title != "Alpha project" ||
		created.Metadata["sourceId"] != "tpc_1" ||
		len(created.Tags) != 2 {
		t.Fatalf("created row = %+v", created)
	}
	if !created.CapturedAt.Equal(captured) {
		t.Fatalf("captured_at = %v, want %v", created.CapturedAt, captured)
	}

	found, err := alice.FindMemoryByID(ctx, created.ID)
	if err != nil || found == nil || found.ID != created.ID {
		t.Fatalf("alice FindMemoryByID = (%+v, %v)", found, err)
	}
	if other, err := bob.FindMemoryByID(ctx, created.ID); err != nil || other != nil {
		t.Fatalf("bob FindMemoryByID = (%+v, %v), want nil, nil", other, err)
	}
	otherPage, err := bob.QueryMemories(ctx, store.UserMemoryQuery{Layer: "context"})
	if err != nil {
		t.Fatalf("bob QueryMemories: %v", err)
	}
	if otherPage.Total != 0 || len(otherPage.Items) != 0 {
		t.Fatalf("bob query leaked rows: %+v", otherPage)
	}

	updated, err := alice.UpdateMemory(ctx, created.ID, store.UserMemoryUpdate{
		Title:          store.SetOptional(ptr("Alpha renamed")),
		Tags:           store.SetOptional([]string{"renamed"}),
		Metadata:       store.SetOptional(map[string]any{"sourceId": "tpc_2"}),
		MemoryCategory: store.SetOptional(ptr("personal")),
	})
	if err != nil {
		t.Fatalf("UpdateMemory: %v", err)
	}
	if updated.Title == nil || *updated.Title != "Alpha renamed" ||
		updated.MemoryCategory == nil || *updated.MemoryCategory != "personal" ||
		len(updated.Tags) != 1 || updated.Tags[0] != "renamed" ||
		updated.Metadata["sourceId"] != "tpc_2" {
		t.Fatalf("updated row = %+v", updated)
	}

	if _, err := alice.UpdateMemory(ctx, created.ID, store.UserMemoryUpdate{
		State: store.SetOptional(ptr("rejected")),
	}); err != nil {
		t.Fatalf("reject memory: %v", err)
	}
	if hidden, err := alice.FindMemoryByID(ctx, created.ID); err != nil || hidden != nil {
		t.Fatalf("rejected FindMemoryByID = (%+v, %v), want nil, nil", hidden, err)
	}
	hiddenPage, err := alice.QueryMemories(ctx, store.UserMemoryQuery{Layer: "context"})
	if err != nil {
		t.Fatalf("query rejected: %v", err)
	}
	if hiddenPage.Total != 0 {
		t.Fatalf("rejected row leaked into query: %+v", hiddenPage)
	}
	if _, err := alice.UpdateMemory(ctx, created.ID, store.UserMemoryUpdate{
		State: store.SetOptional(ptr("active")),
	}); err != nil {
		t.Fatalf("reactivate memory: %v", err)
	}
	if found, err = alice.FindMemoryByID(ctx, created.ID); err != nil || found == nil {
		t.Fatalf("reactivated FindMemoryByID = (%+v, %v)", found, err)
	}

	trashed, err := alice.TrashMemory(ctx, created.ID)
	if err != nil {
		t.Fatalf("TrashMemory: %v", err)
	}
	if trashed.IsDeleted == nil || !*trashed.IsDeleted || trashed.DeletedAt == nil {
		t.Fatalf("trashed row = %+v", trashed)
	}
	if found, err := alice.FindMemoryByID(ctx, created.ID); err != nil || found != nil {
		t.Fatalf("trashed FindMemoryByID = (%+v, %v), want nil, nil", found, err)
	}
	if _, err := bob.TrashMemory(ctx, created.ID); !errors.Is(err, store.ErrUserMemoryNotFound) {
		t.Fatalf("bob TrashMemory error = %v, want ErrUserMemoryNotFound", err)
	}
	if _, err := alice.RestoreMemory(ctx, created.ID); err != nil {
		t.Fatalf("RestoreMemory: %v", err)
	}
	if found, err = alice.FindMemoryByID(ctx, created.ID); err != nil || found == nil {
		t.Fatalf("restored FindMemoryByID = (%+v, %v)", found, err)
	}
	if deleted, err := bob.DeleteMemory(ctx, created.ID); err != nil || deleted {
		t.Fatalf("bob DeleteMemory = (%v, %v), want false, nil", deleted, err)
	}
	if deleted, err := alice.DeleteMemory(ctx, created.ID); err != nil || !deleted {
		t.Fatalf("alice DeleteMemory = (%v, %v), want true, nil", deleted, err)
	}
	if found, err := alice.FindMemoryByID(ctx, created.ID); err != nil || found != nil {
		t.Fatalf("deleted FindMemoryByID = (%+v, %v), want nil, nil", found, err)
	}
}

func TestUserMemoryStoreWriteErrorsAndNilDB(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")

	alice := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{UserID: "alice"})
	ctx := testContext(t)

	input := store.CreateUserMemoryInput{
		ID:          "dup_id",
		MemoryLayer: ptr("context"),
		Title:       ptr("first"),
	}
	if _, err := alice.CreateMemory(ctx, input); err != nil {
		t.Fatalf("first CreateMemory: %v", err)
	}
	_, err := alice.CreateMemory(ctx, input)
	writeErr := requireWriteKind(t, err, store.WriteErrorConflict, store.ErrConflict)
	if strings.Contains(writeErr.Error(), "INSERT INTO") || strings.Contains(writeErr.Error(), "dup_id") {
		t.Fatalf("conflict error leaked SQL/value: %q", writeErr.Error())
	}

	ghost := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{UserID: "ghost"})
	_, err = ghost.CreateMemory(ctx, store.CreateUserMemoryInput{MemoryLayer: ptr("context")})
	writeErr = requireWriteKind(t, err, store.WriteErrorReference, store.ErrReferenceViolation)
	if strings.Contains(writeErr.Error(), "INSERT INTO") || strings.Contains(writeErr.Error(), "ghost") {
		t.Fatalf("reference error leaked SQL/value: %q", writeErr.Error())
	}

	_, err = alice.CreateMemory(ctx, store.CreateUserMemoryInput{
		MemoryLayer:    ptr("context"),
		MemoryCategory: ptr(strings.Repeat("x", 300)),
	})
	requireWriteKind(t, err, store.WriteErrorInvalidInput, store.ErrInvalidInput)

	nilDB := store.NewUserMemoryStore(nil, store.UserMemoryStoreOptions{UserID: "alice"})
	if _, err := nilDB.CreateMemory(ctx, input); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB CreateMemory error = %v, want ErrNilDB", err)
	}
	if _, err := nilDB.FindMemoryByID(ctx, "x"); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil DB FindMemoryByID error = %v, want ErrNilDB", err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := alice.CreateMemory(canceled, store.CreateUserMemoryInput{MemoryLayer: ptr("context")}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled CreateMemory error = %v, want context.Canceled", err)
	}
}

func TestUserMemoryStoreChildCRUDAndVisibility(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	baseTime := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	clock := fixedUserMemoryClock(baseTime)
	alice := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{UserID: "alice", Clock: clock})
	bob := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{UserID: "bob", Clock: clock})
	ctx := testContext(t)

	contextMemory, contextRecord, err := alice.CreateContextMemory(ctx, store.CreateUserMemoryContextInput{
		Base: store.CreateUserMemoryInput{
			MemoryCategory: ptr("work"),
			MemoryType:     ptr("topic"),
			Title:          ptr("Context title"),
			Summary:        ptr("Context summary"),
		},
		AssociatedObjects: []map[string]any{{
			"name":  "Roadmap",
			"type":  "item",
			"extra": map[string]any{"id": "roadmap-1"},
		}},
		AssociatedSubjects: []map[string]any{{"name": "Team", "type": "person"}},
		Title:              ptr("Context child"),
		Description:        ptr("Context description"),
		Type:               ptr("topic"),
		CurrentStatus:      ptr("ongoing"),
		ScoreImpact:        floatPtr(7.5),
		ScoreUrgency:       floatPtr(4.5),
		Now:                ptr("Currently active"),
		NextSteps:          []string{"next"},
		OpenQuestions:      []string{"why"},
		Tags:               []string{"ctx"},
	})
	if err != nil {
		t.Fatalf("CreateContextMemory: %v", err)
	}
	if contextMemory.MemoryLayer == nil || *contextMemory.MemoryLayer != "context" {
		t.Fatalf("context memory layer = %v", contextMemory.MemoryLayer)
	}
	if contextRecord.UserMemoryID == nil || *contextRecord.UserMemoryID != contextMemory.ID {
		t.Fatalf("context user_memory_id = %v, want %s", contextRecord.UserMemoryID, contextMemory.ID)
	}
	if len(contextRecord.UserMemoryIDs) != 1 || contextRecord.UserMemoryIDs[0] != contextMemory.ID {
		t.Fatalf("context user_memory_ids = %#v", contextRecord.UserMemoryIDs)
	}
	if len(contextRecord.AssociatedObjects) != 1 ||
		contextRecord.AssociatedObjects[0]["name"] != "Roadmap" {
		t.Fatalf("context associated objects = %#v", contextRecord.AssociatedObjects)
	}

	startsAt := baseTime.Add(30 * time.Minute)
	endsAt := baseTime.Add(90 * time.Minute)
	activityMemory, activity, err := alice.CreateActivityMemory(ctx, store.CreateUserMemoryActivityInput{
		Base: store.CreateUserMemoryInput{
			Title:          ptr("Activity title"),
			MemoryType:     ptr("event"),
			MemoryCategory: ptr("work"),
		},
		Type:     "meeting",
		Status:   "completed",
		Timezone: ptr("Asia/Singapore"),
		StartsAt: &startsAt,
		EndsAt:   &endsAt,
		AssociatedLocations: []map[string]any{{
			"name": "Office", "address": "1 Road", "tags": []string{"hq"},
		}},
		Narrative:  ptr("Discussed alpha"),
		Feedback:   ptr("good"),
		Injectable: boolPtrTest(false),
		Metadata:   map[string]any{"sourceId": "tpc_activity"},
		Tags:       []string{"act"},
	})
	if err != nil {
		t.Fatalf("CreateActivityMemory: %v", err)
	}
	if activityMemory.MemoryLayer == nil || *activityMemory.MemoryLayer != "activity" {
		t.Fatalf("activity memory layer = %v", activityMemory.MemoryLayer)
	}
	if activity.Type != "meeting" || activity.Status != "completed" || activity.Injectable {
		t.Fatalf("activity row = %+v", activity)
	}
	if activity.UserMemoryID == nil || *activity.UserMemoryID != activityMemory.ID {
		t.Fatalf("activity user_memory_id = %v", activity.UserMemoryID)
	}

	identityID, identityMemoryID, err := alice.CreateIdentityMemory(ctx, store.CreateUserMemoryIdentityInput{
		Base: store.CreateUserMemoryInput{
			Title: ptr("Identity title"),
		},
		Description:  ptr("Works at Acme"),
		Relationship: ptr("Colleague"),
		Role:         ptr("Engineer"),
		Type:         ptr("Professional"),
		Metadata:     map[string]any{"confidence": 0.9},
		Tags:         []string{"identity"},
	})
	if err != nil {
		t.Fatalf("CreateIdentityMemory: %v", err)
	}
	if !strings.HasPrefix(identityID, "mem_") || !strings.HasPrefix(identityMemoryID, "mem_") {
		t.Fatalf("identity ids = (%q, %q)", identityID, identityMemoryID)
	}

	preferenceMemory, preference, err := alice.CreatePreferenceMemory(ctx, store.CreateUserMemoryPreferenceInput{
		Base: store.CreateUserMemoryInput{
			Title: ptr("Preference title"),
		},
		ConclusionDirectives: ptr("Prefer concise answers"),
		Suggestions:          ptr("Use bullets"),
		ScorePriority:        floatPtr(8.5),
		EvidenceCount:        intPtrTest(3),
		Metadata:             map[string]any{"scope": "chat"},
		Tags:                 []string{"pref"},
	})
	if err != nil {
		t.Fatalf("CreatePreferenceMemory: %v", err)
	}
	if preferenceMemory.MemoryLayer == nil || *preferenceMemory.MemoryLayer != "preference" {
		t.Fatalf("preference memory layer = %v", preferenceMemory.MemoryLayer)
	}
	if preference.EvidenceCount != 3 || preference.ScorePriority == nil || *preference.ScorePriority != 8.5 {
		t.Fatalf("preference row = %+v", preference)
	}

	experienceMemory, experience, err := alice.CreateExperienceMemory(ctx, store.CreateUserMemoryExperienceInput{
		Base: store.CreateUserMemoryInput{
			Title: ptr("Experience title"),
		},
		Type:            ptr("event"),
		Situation:       ptr("Launch"),
		Reasoning:       ptr("Because"),
		PossibleOutcome: ptr("Success"),
		Action:          ptr("Do it"),
		KeyLearning:     ptr("Measure"),
		ScoreConfidence: floatPtr(0.75),
		Metadata:        map[string]any{"legacy": true},
		Tags:            []string{"exp"},
	})
	if err != nil {
		t.Fatalf("CreateExperienceMemory: %v", err)
	}
	if experienceMemory.MemoryLayer == nil || *experienceMemory.MemoryLayer != "experience" {
		t.Fatalf("experience memory layer = %v", experienceMemory.MemoryLayer)
	}
	if experience.ScoreConfidence == nil || *experience.ScoreConfidence != 0.75 {
		t.Fatalf("experience row = %+v", experience)
	}

	for _, tc := range []struct {
		layer string
		id    string
	}{
		{layer: "context", id: contextRecord.ID},
		{layer: "activity", id: activity.ID},
		{layer: "identity", id: identityID},
		{layer: "preference", id: preference.ID},
		{layer: "experience", id: experience.ID},
	} {
		result, err := alice.QueryMemories(ctx, store.UserMemoryQuery{Layer: tc.layer})
		if err != nil {
			t.Fatalf("QueryMemories(%s): %v", tc.layer, err)
		}
		if result.Total != 1 || len(result.Items) != 1 {
			t.Fatalf("QueryMemories(%s) = total %d items %d, want 1", tc.layer, result.Total, len(result.Items))
		}
		detail, err := alice.FindMemoryDetail(ctx, tc.layer, tc.id)
		if err != nil || detail == nil || detail.Memory == nil {
			t.Fatalf("FindMemoryDetail(%s, %s) = (%+v, %v)", tc.layer, tc.id, detail, err)
		}
		if other, err := bob.FindMemoryDetail(ctx, tc.layer, tc.id); err != nil || other != nil {
			t.Fatalf("bob FindMemoryDetail(%s) = (%+v, %v), want nil, nil", tc.layer, other, err)
		}
	}

	identityDetail, err := alice.FindMemoryDetail(ctx, "identity", identityID)
	if err != nil || identityDetail == nil || identityDetail.Identity.Relationship == nil ||
		*identityDetail.Identity.Relationship != "colleague" {
		t.Fatalf("identity detail = (%+v, %v)", identityDetail, err)
	}
	if identityDetail.Identity.Type == nil || *identityDetail.Identity.Type != "professional" {
		t.Fatalf("identity type = %v", identityDetail.Identity.Type)
	}

	if updated, err := bob.UpdateActivity(ctx, activity.ID, store.UserMemoryActivityUpdate{
		Narrative: store.SetOptional(ptr("hacked")),
	}); err != nil || updated {
		t.Fatalf("bob UpdateActivity = (%v, %v), want false, nil", updated, err)
	}
	if updated, err := alice.UpdateActivity(ctx, activity.ID, store.UserMemoryActivityUpdate{
		Narrative: store.SetOptional(ptr("Updated narrative")),
		Status:    store.SetOptional(ptr("done")),
	}); err != nil || !updated {
		t.Fatalf("alice UpdateActivity = (%v, %v), want true, nil", updated, err)
	}
	if updated, err := alice.UpdateContext(ctx, contextRecord.ID, store.UserMemoryContextUpdate{
		Title:         store.SetOptional(ptr("Updated context")),
		CurrentStatus: store.SetOptional(ptr("completed")),
	}); err != nil || !updated {
		t.Fatalf("alice UpdateContext = (%v, %v)", updated, err)
	}
	if updated, err := alice.UpdateIdentity(ctx, identityID, store.UserMemoryIdentityUpdate{
		Role: store.SetOptional(ptr("Staff Engineer")),
		Tags: store.SetOptional([]string{"updated"}),
	}); err != nil || !updated {
		t.Fatalf("alice UpdateIdentity = (%v, %v)", updated, err)
	}
	if updated, err := alice.UpdatePreference(ctx, preference.ID, store.UserMemoryPreferenceUpdate{
		Suggestions: store.SetOptional(ptr("Updated suggestion")),
	}); err != nil || !updated {
		t.Fatalf("alice UpdatePreference = (%v, %v)", updated, err)
	}
	if updated, err := alice.UpdateExperience(ctx, experience.ID, store.UserMemoryExperienceUpdate{
		Action: store.SetOptional(ptr("Updated action")),
	}); err != nil || !updated {
		t.Fatalf("alice UpdateExperience = (%v, %v)", updated, err)
	}

	if _, err := alice.TrashMemory(ctx, *contextRecord.UserMemoryID); err != nil {
		t.Fatalf("trash context parent: %v", err)
	}
	if result, err := alice.QueryMemories(ctx, store.UserMemoryQuery{Layer: "context"}); err != nil || result.Total != 0 {
		t.Fatalf("context query while parent trashed = (%+v, %v)", result, err)
	}
	if contexts, err := alice.ListContexts(ctx, 5); err != nil || len(contexts) != 0 {
		t.Fatalf("ListContexts while parent trashed = (%d, %v)", len(contexts), err)
	}
	if _, err := alice.RestoreMemory(ctx, *contextRecord.UserMemoryID); err != nil {
		t.Fatalf("restore context parent: %v", err)
	}

	legacyMemory, err := alice.CreateMemory(ctx, store.CreateUserMemoryInput{
		ID:          "mem_legacy",
		MemoryLayer: ptr("context"),
		Title:       ptr("Legacy context memory"),
	})
	if err != nil {
		t.Fatalf("create legacy memory: %v", err)
	}
	execSQL(t, `INSERT INTO user_memories_contexts
		(id, user_id, user_memory_id, user_memory_ids, title)
		VALUES ($1, $2, NULL, '["mem_legacy"]'::jsonb, $3)`,
		"mem_legacy_context", "alice", "Legacy context row")
	result, err := alice.QueryMemories(ctx, store.UserMemoryQuery{Layer: "context"})
	if err != nil {
		t.Fatalf("query legacy context: %v", err)
	}
	if result.Total != 2 || len(result.Items) != 2 {
		t.Fatalf("legacy context query = %+v, want 2 rows", result)
	}
	if deleted, err := alice.DeleteContext(ctx, "mem_legacy_context"); err != nil || !deleted {
		t.Fatalf("DeleteContext legacy = (%v, %v)", deleted, err)
	}
	if found, err := alice.FindMemoryByID(ctx, legacyMemory.ID); err != nil || found != nil {
		t.Fatalf("legacy memory after DeleteContext = (%+v, %v), want nil, nil", found, err)
	}

	for _, tc := range []struct {
		name   string
		child  string
		delete func(context.Context, string) (bool, error)
	}{
		{name: "activity", child: activity.ID, delete: alice.DeleteActivity},
		{name: "context", child: contextRecord.ID, delete: alice.DeleteContext},
		{name: "identity", child: identityID, delete: alice.DeleteIdentity},
		{name: "preference", child: preference.ID, delete: alice.DeletePreference},
		{name: "experience", child: experience.ID, delete: alice.DeleteExperience},
	} {
		if deleted, err := tc.delete(ctx, tc.child); err != nil || !deleted {
			t.Fatalf("delete %s = (%v, %v), want true, nil", tc.name, deleted, err)
		}
		if deleted, err := tc.delete(ctx, tc.child); err != nil || deleted {
			t.Fatalf("second delete %s = (%v, %v), want false, nil", tc.name, deleted, err)
		}
	}
}

func TestUserMemoryStoreQueryFiltersSortingAndPagination(t *testing.T) {
	resetDatabase(t)
	insertUser(t, "alice")
	insertUser(t, "bob")

	baseTime := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	alice := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "alice",
		Clock:  fixedUserMemoryClock(baseTime),
	})
	bob := store.NewUserMemoryStore(testDB, store.UserMemoryStoreOptions{
		UserID: "bob",
		Clock:  fixedUserMemoryClock(baseTime),
	})
	ctx := testContext(t)

	createContext := func(title, category, itemType, status string, urgency, impact float64,
		tags []string, capturedAt time.Time, state string) (string, string) {
		t.Helper()
		base := store.CreateUserMemoryInput{
			MemoryCategory: ptr(category),
			MemoryType:     ptr(itemType),
			Title:          ptr(title),
			State:          ptr(state),
			CapturedAt:     &capturedAt,
		}
		memory, contextRecord, err := alice.CreateContextMemory(ctx, store.CreateUserMemoryContextInput{
			Base:          base,
			Type:          ptr(itemType),
			CurrentStatus: ptr(status),
			ScoreUrgency:  &urgency,
			ScoreImpact:   &impact,
			Tags:          tags,
			CapturedAt:    &capturedAt,
		})
		if err != nil {
			t.Fatalf("create context %q: %v", title, err)
		}
		return memory.ID, contextRecord.ID
	}

	createContext("Alpha roadmap", "work", "topic", "ongoing", 2, 5,
		[]string{"work", "alpha"}, baseTime.Add(1*time.Hour), "active")
	createContext("Beta roadmap", "work", "topic", "completed", 9, 1,
		[]string{"work", "beta"}, baseTime.Add(2*time.Hour), "active")
	createContext("Home plan", "personal", "person", "ongoing", 1, 9,
		[]string{"home"}, baseTime.Add(3*time.Hour), "active")
	createContext("Alpha followup", "work", "topic", "ongoing", 5, 3,
		[]string{"work", "alpha"}, baseTime.Add(4*time.Hour), "active")
	createContext("Rejected context", "work", "topic", "ongoing", 8, 8,
		[]string{"work"}, baseTime.Add(5*time.Hour), "rejected")
	_, ctx6 := createContext("Trashed context", "work", "topic", "ongoing", 7, 7,
		[]string{"work"}, baseTime.Add(6*time.Hour), "active")
	if _, err := alice.TrashMemory(ctx, ctx6MemoryID(t, alice, ctx6)); err != nil {
		t.Fatalf("trash ctx6 parent: %v", err)
	}

	filtered, err := alice.QueryMemories(ctx, store.UserMemoryQuery{
		Layer:      "context",
		Categories: []string{"work"},
		Types:      []string{"topic"},
		Statuses:   []string{"ongoing"},
		Tags:       []string{"alpha"},
		Query:      "alpha",
	})
	if err != nil {
		t.Fatalf("filtered QueryMemories: %v", err)
	}
	if filtered.Total != 2 || len(filtered.Items) != 2 {
		t.Fatalf("filtered total = %d items %d, want 2", filtered.Total, len(filtered.Items))
	}

	page1, err := alice.QueryMemories(ctx, store.UserMemoryQuery{
		Layer:    "context",
		Sort:     "scoreUrgency",
		Order:    "desc",
		Page:     1,
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if page1.Total != 4 || len(page1.Items) != 2 || page1.Page != 1 || page1.PageSize != 2 {
		t.Fatalf("page 1 = %+v", page1)
	}
	if page1.Items[0].Memory.Title == nil || *page1.Items[0].Memory.Title != "Beta roadmap" {
		t.Fatalf("page1 first = %+v", page1.Items[0].Memory)
	}
	if page1.Items[1].Memory.Title == nil || *page1.Items[1].Memory.Title != "Alpha followup" {
		t.Fatalf("page1 second = %+v", page1.Items[1].Memory)
	}
	page2, err := alice.QueryMemories(ctx, store.UserMemoryQuery{
		Layer:    "context",
		Sort:     "scoreUrgency",
		Order:    "desc",
		Page:     2,
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if page2.Total != 4 || len(page2.Items) != 2 {
		t.Fatalf("page 2 = %+v", page2)
	}
	if page2.Items[0].Memory.Title == nil || *page2.Items[0].Memory.Title != "Alpha roadmap" {
		t.Fatalf("page2 first = %+v", page2.Items[0].Memory)
	}

	byImpact, err := alice.QueryMemories(ctx, store.UserMemoryQuery{
		Layer:      "context",
		Categories: []string{"work"},
		Sort:       "scoreImpact",
		Order:      "asc",
		Page:       1,
		PageSize:   1,
	})
	if err != nil {
		t.Fatalf("impact sort: %v", err)
	}
	if byImpact.Total != 3 || len(byImpact.Items) != 1 ||
		byImpact.Items[0].Memory.Title == nil ||
		*byImpact.Items[0].Memory.Title != "Beta roadmap" {
		t.Fatalf("impact sort = %+v", byImpact)
	}

	activeStates, err := alice.QueryMemories(ctx, store.UserMemoryQuery{
		Layer:  "context",
		States: []string{"active"},
	})
	if err != nil {
		t.Fatalf("state filter: %v", err)
	}
	if activeStates.Total != 4 {
		t.Fatalf("active state total = %d, want 4", activeStates.Total)
	}

	bobPage, err := bob.QueryMemories(ctx, store.UserMemoryQuery{Layer: "context"})
	if err != nil || bobPage.Total != 0 {
		t.Fatalf("bob query = (%+v, %v)", bobPage, err)
	}
	if _, err := alice.QueryMemories(ctx, store.UserMemoryQuery{Layer: "bad"}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid layer error = %v, want ErrInvalidInput", err)
	}
	if _, err := alice.QueryMemories(ctx, store.UserMemoryQuery{Layer: "context", States: []string{"bad"}}); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("invalid state error = %v, want ErrInvalidInput", err)
	}

	createActivity := func(title, status, activityType string, capturedAt time.Time, tags []string) string {
		t.Helper()
		_, activity, err := alice.CreateActivityMemory(ctx, store.CreateUserMemoryActivityInput{
			Base: store.CreateUserMemoryInput{
				Title:          ptr(title),
				MemoryCategory: ptr("work"),
				CapturedAt:     &capturedAt,
			},
			Type:       activityType,
			Status:     status,
			Tags:       tags,
			CapturedAt: &capturedAt,
		})
		if err != nil {
			t.Fatalf("create activity %q: %v", title, err)
		}
		return activity.ID
	}
	createActivity("Alpha meeting", "pending", "meeting",
		baseTime.Add(7*time.Hour), []string{"alpha", "meeting"})
	createActivity("Beta call", "completed", "call",
		baseTime.Add(8*time.Hour), []string{"beta", "call"})

	activities, err := alice.QueryMemories(ctx, store.UserMemoryQuery{
		Layer:    "activity",
		Types:    []string{"meeting"},
		Statuses: []string{"pending"},
		Tags:     []string{"alpha"},
		Query:    "alpha",
	})
	if err != nil {
		t.Fatalf("activity query: %v", err)
	}
	if activities.Total != 1 || activities.Items[0].Activity == nil ||
		activities.Items[0].Activity.Type != "meeting" {
		t.Fatalf("activity query result = %+v", activities)
	}

	// Contexts created while a parent is hidden by the resolved layer must not surface.
	if _, err := alice.CreateMemory(ctx, store.CreateUserMemoryInput{
		ID:          "mem_hidden_layer",
		MemoryLayer: ptr("identity"),
	}); err != nil {
		t.Fatalf("create hidden-layer memory: %v", err)
	}
	execSQL(t, `INSERT INTO user_memories_contexts
		(id, user_id, user_memory_id, title)
		VALUES ('mem_hidden_context', 'alice', 'mem_hidden_layer', 'Hidden layer context')`)
	if hidden, err := alice.QueryMemories(ctx, store.UserMemoryQuery{Layer: "context"}); err != nil || hidden.Total != 4 {
		t.Fatalf("layer mismatch context query = (%+v, %v)", hidden, err)
	}

}

func ctx6MemoryID(t *testing.T, s *store.UserMemoryStore, contextID string) string {
	t.Helper()
	detail, err := s.FindMemoryDetail(testContext(t), "context", contextID)
	if err != nil || detail == nil || detail.Memory == nil {
		t.Fatalf("resolve context parent for %s: detail=%+v err=%v", contextID, detail, err)
	}
	return detail.Memory.ID
}

func floatPtr(value float64) *float64 {
	return &value
}

func intPtrTest(value int) *int {
	return &value
}

func boolPtrTest(value bool) *bool {
	return &value
}
