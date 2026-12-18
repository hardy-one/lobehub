package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

func TestRepositoryInsertFindRoundTrip(t *testing.T) {
	resetStoreTracing(t)
	insertStoreWorkspace(t, "ws-1")

	repo := store.NewTracingRepository(storeTestPool)
	parentID := "22222222-2222-4222-8222-222222222222"
	workspaceID := "ws-1"
	record := tracing.Record{
		ID:               "11111111-1111-4111-8111-111111111111",
		Scenario:         "home_brief",
		PromptVersion:    "v1.0",
		PromptHash:       "ab1fc3",
		SchemaName:       storeStrPtr("HomeBriefOutputSchema"),
		UserID:           "user-a",
		AgentID:          storeStrPtr("agent-1"),
		TopicID:          storeStrPtr("topic-1"),
		Trigger:          storeStrPtr("home_brief"),
		ParentTracingID:  &parentID,
		Provider:         storeStrPtr("openai"),
		Model:            storeStrPtr("gpt-4o"),
		Success:          true,
		ValidationFailed: true,
		InputHash:        storeStrPtr("input-hash"),
		InputHint:        storeStrPtr("hello hint"),
		LatencyMs:        storeInt32Ptr(420),
		InputTokens:      storeInt32Ptr(120),
		OutputTokens:     storeInt32Ptr(40),
		CostUSD:          storeStrPtr("0.00123456"),
		TraceID:          storeStrPtr("trace-1"),
		SpanID:           storeStrPtr("span-1"),
		Metadata:         map[string]any{"caller": "test", "nested": map[string]any{"n": float64(1)}},
		WorkspaceID:      &workspaceID,
	}

	inserted, err := repo.InsertTracing(context.Background(), record)
	if err != nil {
		t.Fatalf("InsertTracing: %v", err)
	}
	if inserted.ID != record.ID || inserted.CreatedAt.IsZero() {
		t.Fatalf("InsertTracing result = %+v", inserted)
	}

	got, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a", WorkspaceID: "ws-1"}, record.ID)
	if err != nil {
		t.Fatalf("FindTracingByID: %v", err)
	}
	if got == nil {
		t.Fatal("FindTracingByID returned nil")
	}
	if got.Scenario != record.Scenario || got.PromptVersion != record.PromptVersion ||
		got.PromptHash != record.PromptHash || !samePtrString(got.SchemaName, record.SchemaName) ||
		got.UserID != record.UserID || !samePtrString(got.AgentID, record.AgentID) ||
		!samePtrString(got.TopicID, record.TopicID) || !samePtrString(got.Trigger, record.Trigger) ||
		!samePtrString(got.ParentTracingID, record.ParentTracingID) ||
		!samePtrString(got.Provider, record.Provider) || !samePtrString(got.Model, record.Model) {
		t.Fatalf("identity columns mismatch:\ngot  %+v\nwant %+v", got, record)
	}
	if got.Success != record.Success || got.ValidationFailed != record.ValidationFailed ||
		!samePtrString(got.InputHash, record.InputHash) || !samePtrString(got.InputHint, record.InputHint) ||
		!samePtrInt32(got.LatencyMs, record.LatencyMs) || !samePtrInt32(got.InputTokens, record.InputTokens) ||
		!samePtrInt32(got.OutputTokens, record.OutputTokens) || !samePtrString(got.CostUSD, record.CostUSD) {
		t.Fatalf("result/usage columns mismatch:\ngot  %+v\nwant %+v", got, record)
	}
	if !samePtrString(got.TraceID, record.TraceID) || !samePtrString(got.SpanID, record.SpanID) ||
		!samePtrString(got.WorkspaceID, record.WorkspaceID) {
		t.Fatalf("audit/scope columns mismatch:\ngot  %+v\nwant %+v", got, record)
	}
	if !reflect.DeepEqual(got.Metadata, record.Metadata) {
		t.Fatalf("metadata = %#v, want %#v", got.Metadata, record.Metadata)
	}
	if got.StorageKey != nil || got.FeedbackSignal != nil || got.FeedbackScore != nil ||
		got.FeedbackSource != nil || got.FeedbackData != nil || got.FeedbackUpdatedAt != nil ||
		got.ErrorCode != nil || got.ErrorDetail != nil {
		t.Fatalf("unexpected nullable defaults: %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Fatal("created_at is zero")
	}

	var costText, metadataText, workspaceText string
	var validationFailed bool
	if err := storeTestPool.QueryRow(context.Background(),
		`SELECT cost_usd::text, metadata::text, workspace_id, validation_failed
		 FROM llm_generation_tracing WHERE id = $1::uuid`, record.ID).Scan(
		&costText, &metadataText, &workspaceText, &validationFailed); err != nil {
		t.Fatalf("query raw row: %v", err)
	}
	if costText != "0.00123456" {
		t.Fatalf("cost_usd::text = %q, want 0.00123456", costText)
	}
	if workspaceText != "ws-1" || !validationFailed {
		t.Fatalf("raw scope/flag = workspace %q validation_failed %v", workspaceText, validationFailed)
	}
	if metadataText == "" {
		t.Fatal("raw metadata is empty")
	}

	// Personal row: nil metadata defaults to {} and workspace_id stays NULL.
	personal := tracing.Record{
		ID:            "33333333-3333-4333-8333-333333333333",
		Scenario:      "home_brief",
		PromptVersion: "v1.0",
		PromptHash:    "abcdef",
		UserID:        "user-a",
		Success:       true,
		CostUSD:       storeStrPtr("0.001"),
		Metadata:      nil,
	}
	if _, err := repo.InsertTracing(context.Background(), personal); err != nil {
		t.Fatalf("InsertTracing(personal): %v", err)
	}
	personalRow, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, personal.ID)
	if err != nil || personalRow == nil {
		t.Fatalf("FindTracingByID(personal) = (%+v, %v)", personalRow, err)
	}
	if personalRow.WorkspaceID != nil {
		t.Fatalf("personal workspace_id = %q, want nil", *personalRow.WorkspaceID)
	}
	if personalRow.CostUSD == nil || *personalRow.CostUSD != "0.00100000" {
		t.Fatalf("personal cost_usd = %v, want 0.00100000 (numeric scale 8)", personalRow.CostUSD)
	}
	if personalRow.Metadata == nil || len(personalRow.Metadata) != 0 {
		t.Fatalf("personal metadata = %#v, want {}", personalRow.Metadata)
	}

	var workspaceIsNull bool
	var metadataJSON string
	if err := storeTestPool.QueryRow(context.Background(),
		`SELECT workspace_id IS NULL, metadata::text FROM llm_generation_tracing WHERE id = $1::uuid`,
		personal.ID).Scan(&workspaceIsNull, &metadataJSON); err != nil {
		t.Fatalf("query personal raw row: %v", err)
	}
	if !workspaceIsNull || metadataJSON != "{}" {
		t.Fatalf("personal raw row = workspace null %v metadata %q", workspaceIsNull, metadataJSON)
	}

	// ID defaulting when omitted.
	generated, err := repo.InsertTracing(context.Background(), tracing.Record{
		Scenario:      "home_brief",
		PromptVersion: "v1.0",
		PromptHash:    "abcdef",
		UserID:        "user-a",
		Success:       true,
	})
	if err != nil {
		t.Fatalf("InsertTracing(no id): %v", err)
	}
	if _, parseErr := uuid.Parse(generated.ID); parseErr != nil {
		t.Fatalf("generated id %q: %v", generated.ID, parseErr)
	}

	// Repository errors are returned, not swallowed.
	if _, err := repo.InsertTracing(context.Background(), personal); err == nil {
		t.Fatal("expected duplicate id insert to fail")
	}
	duplicateParent := personal
	duplicateParent.ID = "44444444-4444-4444-8444-444444444444"
	duplicateParent.ParentTracingID = storeStrPtr("not-a-uuid")
	if _, err := repo.InsertTracing(context.Background(), duplicateParent); err == nil {
		t.Fatal("expected invalid parent uuid to fail")
	}
	unknownWorkspace := personal
	unknownWorkspace.ID = "55555555-5555-4555-8555-555555555555"
	unknownWorkspace.WorkspaceID = storeStrPtr("does-not-exist")
	if _, err := repo.InsertTracing(context.Background(), unknownWorkspace); err == nil {
		t.Fatal("expected FK violation for unknown workspace to fail")
	}
	badNumeric := personal
	badNumeric.ID = "66666666-6666-4666-8666-666666666666"
	badNumeric.CostUSD = storeStrPtr("not-a-number")
	if _, err := repo.InsertTracing(context.Background(), badNumeric); err == nil {
		t.Fatal("expected invalid numeric to fail")
	}
	overflowNumeric := personal
	overflowNumeric.ID = "77777777-7777-4777-8777-777777777777"
	overflowNumeric.CostUSD = storeStrPtr("10000")
	if _, err := repo.InsertTracing(context.Background(), overflowNumeric); err == nil {
		t.Fatal("expected numeric(12,8) overflow to fail")
	}
	if _, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, "not-a-uuid"); err == nil {
		t.Fatal("expected malformed id lookup to fail")
	}
}

func TestRepositoryUpdateStorage(t *testing.T) {
	resetStoreTracing(t)
	repo := store.NewTracingRepository(storeTestPool)
	record := tracing.Record{
		ID:            "11111111-1111-4111-8111-111111111111",
		Scenario:      "home_brief",
		PromptVersion: "v1.0",
		PromptHash:    "abcdef",
		UserID:        "user-a",
		Success:       true,
		Metadata:      map[string]any{"initial": "yes"},
	}
	if _, err := repo.InsertTracing(context.Background(), record); err != nil {
		t.Fatalf("InsertTracing: %v", err)
	}

	key := "s3://bucket/key.json"
	rows, err := repo.UpdateTracingStorage(context.Background(), record.ID, tracing.StorageUpdate{
		StorageKey: &key,
		Metadata:   map[string]any{"caller": "handler"},
	})
	if err != nil || rows != 1 {
		t.Fatalf("UpdateTracingStorage = (%d, %v), want (1, nil)", rows, err)
	}
	got, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, record.ID)
	if err != nil || got == nil {
		t.Fatalf("FindTracingByID = (%+v, %v)", got, err)
	}
	if got.StorageKey == nil || *got.StorageKey != key {
		t.Fatalf("storage_key = %v, want %s", got.StorageKey, key)
	}
	if !reflect.DeepEqual(got.Metadata, map[string]any{"caller": "handler"}) {
		t.Fatalf("metadata = %#v", got.Metadata)
	}

	rows, err = repo.UpdateTracingStorage(context.Background(), record.ID, tracing.StorageUpdate{
		StorageKey: nil,
		Metadata:   nil,
	})
	if err != nil || rows != 1 {
		t.Fatalf("UpdateTracingStorage(nil) = (%d, %v), want (1, nil)", rows, err)
	}
	got, err = repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, record.ID)
	if err != nil || got == nil {
		t.Fatalf("FindTracingByID after nil update = (%+v, %v)", got, err)
	}
	if got.StorageKey != nil {
		t.Fatalf("storage_key = %q, want NULL", *got.StorageKey)
	}
	if got.Metadata == nil || len(got.Metadata) != 0 {
		t.Fatalf("metadata = %#v, want {}", got.Metadata)
	}

	rows, err = repo.UpdateTracingStorage(context.Background(), "99999999-9999-4999-8999-999999999999",
		tracing.StorageUpdate{Metadata: map[string]any{}})
	if err != nil || rows != 0 {
		t.Fatalf("UpdateTracingStorage(missing) = (%d, %v), want (0, nil)", rows, err)
	}
	if _, err := repo.UpdateTracingStorage(context.Background(), "not-a-uuid",
		tracing.StorageUpdate{}); err == nil {
		t.Fatal("expected malformed id error")
	}
	if _, err := repo.UpdateTracingStorage(context.Background(), record.ID,
		tracing.StorageUpdate{Metadata: map[string]any{"bad": func() {}}}); err == nil {
		t.Fatal("expected unmarshalable metadata error")
	}
	got, err = repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, record.ID)
	if err != nil || got == nil {
		t.Fatalf("FindTracingByID after failed update = (%+v, %v)", got, err)
	}
	if len(got.Metadata) != 0 || got.StorageKey != nil {
		t.Fatalf("failed metadata update changed row: %+v", got)
	}
}

func TestRepositoryUpdateFeedbackScopeAndSemantics(t *testing.T) {
	resetStoreTracing(t)
	insertStoreWorkspace(t, "ws-1")
	insertStoreWorkspace(t, "ws-2")

	repo := store.NewTracingRepository(storeTestPool)
	ws1 := "ws-1"
	ws2 := "ws-2"
	rows := []tracing.Record{
		{ID: "00000000-0000-4000-8000-000000000001", UserID: "user-a"},
		{ID: "00000000-0000-4000-8000-000000000002", UserID: "user-b"},
		{ID: "00000000-0000-4000-8000-000000000003", UserID: "user-a", WorkspaceID: &ws1},
		{ID: "00000000-0000-4000-8000-000000000004", UserID: "user-b", WorkspaceID: &ws1},
		{ID: "00000000-0000-4000-8000-000000000005", UserID: "user-a", WorkspaceID: &ws2},
	}
	for _, row := range rows {
		row.Scenario = "home_brief"
		row.PromptVersion = "v1.0"
		row.PromptHash = "abcdef"
		row.Success = true
		if _, err := repo.InsertTracing(context.Background(), row); err != nil {
			t.Fatalf("InsertTracing %s: %v", row.ID, err)
		}
	}

	updatedAt := time.Date(2026, 5, 22, 12, 0, 0, 123_456_000, time.UTC)
	updated, err := repo.UpdateTracingFeedback(
		context.Background(),
		tracing.Scope{UserID: "user-a"},
		rows[0].ID,
		tracing.FeedbackUpdate{
			Data:      map[string]any{"clicked_question_index": float64(1)},
			Score:     storeStrPtr("1"),
			Signal:    tracing.FeedbackSignalPositive,
			Source:    "explicit_thumbs",
			UpdatedAt: updatedAt,
		},
	)
	if err != nil || !updated {
		t.Fatalf("UpdateTracingFeedback = (%v, %v), want (true, nil)", updated, err)
	}
	got, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, rows[0].ID)
	if err != nil || got == nil {
		t.Fatalf("FindTracingByID: (%+v, %v)", got, err)
	}
	if got.FeedbackSignal == nil || *got.FeedbackSignal != "positive" ||
		got.FeedbackSource == nil || *got.FeedbackSource != "explicit_thumbs" ||
		got.FeedbackScore == nil || *got.FeedbackScore != "1.00" {
		t.Fatalf("feedback fields = %+v", got)
	}
	if !reflect.DeepEqual(got.FeedbackData, map[string]any{"clicked_question_index": float64(1)}) {
		t.Fatalf("feedback_data = %#v", got.FeedbackData)
	}
	if got.FeedbackUpdatedAt == nil || !got.FeedbackUpdatedAt.Equal(updatedAt) {
		t.Fatalf("feedback_updated_at = %v, want %s", got.FeedbackUpdatedAt, updatedAt)
	}

	// Omitted data preserves the previous jsonb; nil score clears the column.
	secondUpdatedAt := updatedAt.Add(time.Minute)
	updated, err = repo.UpdateTracingFeedback(
		context.Background(),
		tracing.Scope{UserID: "user-a"},
		rows[0].ID,
		tracing.FeedbackUpdate{
			Signal:    tracing.FeedbackSignalNegative,
			Source:    "manual_edit",
			UpdatedAt: secondUpdatedAt,
		},
	)
	if err != nil || !updated {
		t.Fatalf("second UpdateTracingFeedback = (%v, %v)", updated, err)
	}
	got, err = repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, rows[0].ID)
	if err != nil || got == nil {
		t.Fatalf("FindTracingByID(second): (%+v, %v)", got, err)
	}
	if !reflect.DeepEqual(got.FeedbackData, map[string]any{"clicked_question_index": float64(1)}) {
		t.Fatalf("feedback_data not preserved: %#v", got.FeedbackData)
	}
	if got.FeedbackScore != nil {
		t.Fatalf("feedback_score = %q, want NULL", *got.FeedbackScore)
	}
	if got.FeedbackSignal == nil || *got.FeedbackSignal != "negative" ||
		got.FeedbackSource == nil || *got.FeedbackSource != "manual_edit" ||
		got.FeedbackUpdatedAt == nil || !got.FeedbackUpdatedAt.Equal(secondUpdatedAt) {
		t.Fatalf("second feedback fields = %+v", got)
	}

	// An explicitly empty map replaces the data with {}.
	updated, err = repo.UpdateTracingFeedback(
		context.Background(),
		tracing.Scope{UserID: "user-a"},
		rows[0].ID,
		tracing.FeedbackUpdate{
			Data:      map[string]any{},
			Signal:    tracing.FeedbackSignalNeutral,
			Source:    "downstream_acceptance",
			UpdatedAt: secondUpdatedAt,
		},
	)
	if err != nil || !updated {
		t.Fatalf("empty map UpdateTracingFeedback = (%v, %v)", updated, err)
	}
	got, err = repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, rows[0].ID)
	if err != nil || got == nil {
		t.Fatalf("FindTracingByID(empty map): (%+v, %v)", got, err)
	}
	if got.FeedbackData == nil || len(got.FeedbackData) != 0 {
		t.Fatalf("feedback_data = %#v, want empty map", got.FeedbackData)
	}

	// Personal scope isolation: wrong user and missing id do not match.
	for _, tc := range []struct {
		name  string
		scope tracing.Scope
		id    string
	}{
		{name: "other user personal", scope: tracing.Scope{UserID: "user-b"}, id: rows[0].ID},
		{name: "personal scope on team row", scope: tracing.Scope{UserID: "user-a"}, id: rows[2].ID},
		{name: "other workspace", scope: tracing.Scope{UserID: "user-a", WorkspaceID: "ws-2"}, id: rows[2].ID},
		{name: "missing id", scope: tracing.Scope{UserID: "user-a"}, id: "99999999-9999-4999-8999-999999999999"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			updated, err := repo.UpdateTracingFeedback(context.Background(), tc.scope, tc.id, tracing.FeedbackUpdate{
				Signal:    tracing.FeedbackSignalPositive,
				Source:    "explicit_thumbs",
				UpdatedAt: secondUpdatedAt,
			})
			if err != nil || updated {
				t.Fatalf("UpdateTracingFeedback = (%v, %v), want (false, nil)", updated, err)
			}
		})
	}
	foreignRow, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-b"}, rows[0].ID)
	if err != nil || foreignRow != nil {
		t.Fatalf("FindTracingByID cross-user = (%+v, %v), want nil", foreignRow, err)
	}

	// Team scope is workspace-level in the baseline: another member can patch
	// the row, and the team row is invisible in other workspaces/personal scope.
	updated, err = repo.UpdateTracingFeedback(
		context.Background(),
		tracing.Scope{UserID: "user-b", WorkspaceID: "ws-1"},
		rows[2].ID,
		tracing.FeedbackUpdate{
			Data:      map[string]any{"by": "user-b"},
			Score:     storeStrPtr("0.5"),
			Signal:    tracing.FeedbackSignalPositive,
			Source:    "usage_in_followup",
			UpdatedAt: updatedAt,
		},
	)
	if err != nil || !updated {
		t.Fatalf("team UpdateTracingFeedback = (%v, %v), want (true, nil)", updated, err)
	}
	teamRow, err := repo.FindTracingByID(
		context.Background(),
		tracing.Scope{UserID: "user-b", WorkspaceID: "ws-1"},
		rows[2].ID,
	)
	if err != nil || teamRow == nil {
		t.Fatalf("team FindTracingByID = (%+v, %v)", teamRow, err)
	}
	if teamRow.FeedbackSignal == nil || *teamRow.FeedbackSignal != "positive" ||
		teamRow.FeedbackScore == nil || *teamRow.FeedbackScore != "0.50" ||
		teamRow.FeedbackData["by"] != "user-b" {
		t.Fatalf("team feedback fields = %+v", teamRow)
	}
	if found, err := repo.FindTracingByID(
		context.Background(),
		tracing.Scope{UserID: "user-a", WorkspaceID: "ws-2"},
		rows[2].ID,
	); err != nil || found != nil {
		t.Fatalf("FindTracingByID(other workspace) = (%+v, %v), want nil", found, err)
	}
	if found, err := repo.FindTracingByID(
		context.Background(),
		tracing.Scope{UserID: "user-a"},
		rows[2].ID,
	); err != nil || found != nil {
		t.Fatalf("FindTracingByID(personal on team row) = (%+v, %v), want nil", found, err)
	}

	if _, err := repo.UpdateTracingFeedback(
		context.Background(),
		tracing.Scope{UserID: "user-a"},
		"not-a-uuid",
		tracing.FeedbackUpdate{Signal: tracing.FeedbackSignalPositive, Source: "s"},
	); err == nil {
		t.Fatal("expected malformed id error")
	}
	if _, err := repo.UpdateTracingFeedback(
		context.Background(),
		tracing.Scope{UserID: "user-a"},
		rows[0].ID,
		tracing.FeedbackUpdate{
			Score:     storeStrPtr("not-a-number"),
			Signal:    tracing.FeedbackSignalPositive,
			Source:    "s",
			UpdatedAt: updatedAt,
		},
	); err == nil {
		t.Fatal("expected invalid numeric score error")
	}
}

func TestRepositoryListRecentScopeAndLimit(t *testing.T) {
	resetStoreTracing(t)
	insertStoreWorkspace(t, "ws-1")
	insertStoreWorkspace(t, "ws-2")

	repo := store.NewTracingRepository(storeTestPool)
	ws1 := "ws-1"
	ws2 := "ws-2"
	baseTime := time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC)
	rows := []struct {
		id          string
		userID      string
		workspaceID *string
		createdAt   time.Time
	}{
		{"00000000-0000-4000-8000-000000000001", "user-a", nil, baseTime},
		{"00000000-0000-4000-8000-000000000002", "user-a", nil, baseTime.Add(2 * time.Minute)},
		{"00000000-0000-4000-8000-000000000003", "user-a", nil, baseTime.Add(time.Minute)},
		{"00000000-0000-4000-8000-000000000004", "user-b", nil, baseTime.Add(5 * time.Minute)},
		{"00000000-0000-4000-8000-000000000005", "user-a", &ws1, baseTime.Add(4 * time.Minute)},
		{"00000000-0000-4000-8000-000000000006", "user-b", &ws1, baseTime.Add(3 * time.Minute)},
		{"00000000-0000-4000-8000-000000000007", "user-a", &ws1, baseTime.Add(6 * time.Minute)},
		{"00000000-0000-4000-8000-000000000008", "user-a", &ws2, baseTime.Add(7 * time.Minute)},
	}
	for i, row := range rows {
		if _, err := repo.InsertTracing(context.Background(), tracing.Record{
			ID:            row.id,
			Scenario:      "home_brief",
			PromptVersion: "v1.0",
			PromptHash:    "abcdef",
			UserID:        row.userID,
			Success:       true,
			Metadata:      map[string]any{"index": float64(i)},
			WorkspaceID:   row.workspaceID,
		}); err != nil {
			t.Fatalf("InsertTracing %s: %v", row.id, err)
		}
		if _, err := storeTestPool.Exec(context.Background(),
			"UPDATE llm_generation_tracing SET created_at = $1 WHERE id = $2::uuid",
			row.createdAt, row.id); err != nil {
			t.Fatalf("set created_at %s: %v", row.id, err)
		}
	}

	rowIDs := func(records []tracing.Record) []string {
		ids := make([]string, 0, len(records))
		for _, record := range records {
			ids = append(ids, record.ID)
		}
		return ids
	}
	assertIDs := func(t *testing.T, got []tracing.Record, want ...string) {
		t.Helper()
		gotIDs := rowIDs(got)
		if !reflect.DeepEqual(gotIDs, want) {
			t.Fatalf("ids = %v, want %v", gotIDs, want)
		}
	}

	personal, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-a"}, 10)
	if err != nil {
		t.Fatalf("ListRecentTracing(personal): %v", err)
	}
	assertIDs(t, personal,
		"00000000-0000-4000-8000-000000000002",
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000001",
	)
	if len(personal[0].Metadata) != 1 || personal[0].Metadata["index"] != float64(1) {
		t.Fatalf("listed metadata = %#v", personal[0].Metadata)
	}

	limited, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-a"}, 2)
	if err != nil {
		t.Fatalf("ListRecentTracing(limit=2): %v", err)
	}
	assertIDs(t, limited,
		"00000000-0000-4000-8000-000000000002",
		"00000000-0000-4000-8000-000000000003",
	)

	defaultLimited, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-a"}, 0)
	if err != nil {
		t.Fatalf("ListRecentTracing(limit=0): %v", err)
	}
	if len(defaultLimited) != 3 {
		t.Fatalf("default limit returned %d rows, want 3", len(defaultLimited))
	}

	otherPersonal, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-b"}, 10)
	if err != nil {
		t.Fatalf("ListRecentTracing(other personal): %v", err)
	}
	assertIDs(t, otherPersonal, "00000000-0000-4000-8000-000000000004")

	team, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-a", WorkspaceID: "ws-1"}, 10)
	if err != nil {
		t.Fatalf("ListRecentTracing(team): %v", err)
	}
	assertIDs(t, team,
		"00000000-0000-4000-8000-000000000007",
		"00000000-0000-4000-8000-000000000005",
		"00000000-0000-4000-8000-000000000006",
	)

	teamFromOtherMember, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-b", WorkspaceID: "ws-1"}, 10)
	if err != nil {
		t.Fatalf("ListRecentTracing(team member): %v", err)
	}
	assertIDs(t, teamFromOtherMember,
		"00000000-0000-4000-8000-000000000007",
		"00000000-0000-4000-8000-000000000005",
		"00000000-0000-4000-8000-000000000006",
	)

	teamLimited, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-a", WorkspaceID: "ws-1"}, 1)
	if err != nil {
		t.Fatalf("ListRecentTracing(team limit=1): %v", err)
	}
	assertIDs(t, teamLimited, "00000000-0000-4000-8000-000000000007")

	otherWorkspace, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-a", WorkspaceID: "ws-2"}, 10)
	if err != nil {
		t.Fatalf("ListRecentTracing(other workspace): %v", err)
	}
	assertIDs(t, otherWorkspace, "00000000-0000-4000-8000-000000000008")

	empty, err := repo.ListRecentTracing(context.Background(), tracing.Scope{UserID: "user-c"}, 10)
	if err != nil {
		t.Fatalf("ListRecentTracing(empty): %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty list = %#v, want non-nil empty slice", empty)
	}
}

func TestRepositoryNumericPrecisionAndScale(t *testing.T) {
	resetStoreTracing(t)
	repo := store.NewTracingRepository(storeTestPool)
	rows := []struct {
		id      string
		costUSD string
		want    string
	}{
		{"00000000-0000-4000-8000-000000000101", "0.1", "0.10000000"},
		{"00000000-0000-4000-8000-000000000102", "0.123456789", "0.12345679"},
		{"00000000-0000-4000-8000-000000000103", "-12.3456789", "-12.34567890"},
		{"00000000-0000-4000-8000-000000000104", "9999.99999999", "9999.99999999"},
	}
	for _, tc := range rows {
		cost := tc.costUSD
		if _, err := repo.InsertTracing(context.Background(), tracing.Record{
			ID:            tc.id,
			Scenario:      "home_brief",
			PromptVersion: "v1.0",
			PromptHash:    "abcdef",
			UserID:        "user-a",
			Success:       true,
			CostUSD:       &cost,
		}); err != nil {
			t.Fatalf("InsertTracing(%s): %v", tc.costUSD, err)
		}
		got, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, tc.id)
		if err != nil || got == nil {
			t.Fatalf("FindTracingByID(%s) = (%+v, %v)", tc.costUSD, got, err)
		}
		if got.CostUSD == nil || *got.CostUSD != tc.want {
			t.Fatalf("cost_usd(%s) = %v, want %s", tc.costUSD, got.CostUSD, tc.want)
		}
	}

	// Feedback score is numeric(3,2): Postgres rounds to two decimal places.
	updated, err := repo.UpdateTracingFeedback(
		context.Background(),
		tracing.Scope{UserID: "user-a"},
		rows[0].id,
		tracing.FeedbackUpdate{
			Score:     storeStrPtr("1.235"),
			Signal:    tracing.FeedbackSignalPositive,
			Source:    "explicit_thumbs",
			UpdatedAt: time.Now(),
		},
	)
	if err != nil || !updated {
		t.Fatalf("UpdateTracingFeedback = (%v, %v)", updated, err)
	}
	got, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-a"}, rows[0].id)
	if err != nil || got == nil {
		t.Fatalf("FindTracingByID = (%+v, %v)", got, err)
	}
	if got.FeedbackScore == nil || *got.FeedbackScore != "1.24" {
		t.Fatalf("feedback_score = %v, want 1.24", got.FeedbackScore)
	}
}

func TestRepositoryNilDBAndCanceledContext(t *testing.T) {
	ctx := context.Background()
	var nilRepo *store.TracingRepository
	if _, err := nilRepo.InsertTracing(ctx, tracing.Record{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil InsertTracing error = %v, want ErrNilDB", err)
	}
	if _, err := nilRepo.UpdateTracingStorage(ctx, "", tracing.StorageUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil UpdateTracingStorage error = %v, want ErrNilDB", err)
	}
	if _, err := nilRepo.UpdateTracingFeedback(ctx, tracing.Scope{}, "", tracing.FeedbackUpdate{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil UpdateTracingFeedback error = %v, want ErrNilDB", err)
	}
	if _, err := nilRepo.FindTracingByID(ctx, tracing.Scope{}, ""); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil FindTracingByID error = %v, want ErrNilDB", err)
	}
	if _, err := nilRepo.ListRecentTracing(ctx, tracing.Scope{}, 10); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("nil ListRecentTracing error = %v, want ErrNilDB", err)
	}

	repo := store.NewTracingRepository(nil)
	if _, err := repo.InsertTracing(ctx, tracing.Record{}); !errors.Is(err, store.ErrNilDB) {
		t.Fatalf("New(nil) InsertTracing error = %v, want ErrNilDB", err)
	}

	live := store.NewTracingRepository(storeTestPool)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := live.InsertTracing(canceled, tracing.Record{
		ID: "11111111-1111-4111-8111-111111111111", Scenario: "s", PromptVersion: "v1", PromptHash: "abcdef", UserID: "u", Success: true,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled InsertTracing error = %v, want context.Canceled", err)
	}
	if _, err := live.UpdateTracingStorage(canceled, "11111111-1111-4111-8111-111111111111", tracing.StorageUpdate{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpdateTracingStorage error = %v, want context.Canceled", err)
	}
	if _, err := live.UpdateTracingFeedback(canceled, tracing.Scope{UserID: "u"}, "11111111-1111-4111-8111-111111111111", tracing.FeedbackUpdate{
		Signal: tracing.FeedbackSignalPositive, Source: "s",
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled UpdateTracingFeedback error = %v, want context.Canceled", err)
	}
	if _, err := live.FindTracingByID(canceled, tracing.Scope{UserID: "u"}, "11111111-1111-4111-8111-111111111111"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled FindTracingByID error = %v, want context.Canceled", err)
	}
	if _, err := live.ListRecentTracing(canceled, tracing.Scope{UserID: "u"}, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ListRecentTracing error = %v, want context.Canceled", err)
	}
}

func storeStrPtr(value string) *string { return &value }

func storeInt32Ptr(value int32) *int32 { return &value }

func samePtrString(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func samePtrInt32(left, right *int32) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}
