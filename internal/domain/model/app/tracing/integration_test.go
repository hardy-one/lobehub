package tracing_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

func TestTracingServiceIntegrationRecordFeedbackAndScope(t *testing.T) {
	resetTracing(t)
	insertWorkspace(t, "ws-1")
	insertWorkspace(t, "ws-2")

	repo := store.NewTracingRepository(tracingTestPool)
	logger, _ := discardLogger()
	fixedTime := time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC)
	feedbackTime := time.Date(2026, 5, 22, 12, 0, 0, 123_456_000, time.UTC)
	now := fixedTime
	id := "11111111-1111-4111-8111-111111111111"
	key := "s3://bucket/trace.json"
	recording := &recordingStore{key: &key}
	service, err := tracing.NewService(
		repo,
		recording,
		logger,
		tracing.WithClock(func() time.Time { return now }),
		tracing.WithUUIDGenerator(func() string { return id }),
	)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	input := []any{
		map[string]any{"role": "system", "content": "be helpful"},
		map[string]any{"role": "user", "content": "杭州天气"},
	}
	workspaceID := "ws-1"
	metadata := map[string]any{"caller": "home_brief_handler"}
	result, err := service.Record(context.Background(), tracing.RecordParams{
		AgentID:         strPtr("agent-1"),
		CostUSD:         strPtr("0.00123456"),
		InputTokens:     int32Ptr(120),
		LatencyMs:       int32Ptr(420),
		Metadata:        metadata,
		Model:           strPtr("gpt-4o"),
		OutputTokens:    int32Ptr(40),
		ParentTracingID: strPtr("22222222-2222-4222-8222-222222222222"),
		Payload: &tracing.GenerationCallPayload{
			Input:        input,
			Output:       map[string]any{"topic": "greeting"},
			Schema:       map[string]any{"type": "object"},
			SystemPrompt: strPtr("be helpful"),
		},
		PromptHash:    "aaaaaa",
		PromptVersion: "v1.0",
		Provider:      strPtr("openai"),
		Scenario:      "home_brief",
		SchemaName:    strPtr("HomeBriefOutputSchema"),
		SpanID:        strPtr("span-1"),
		Success:       true,
		TopicID:       strPtr("topic-1"),
		TraceID:       strPtr("trace-1"),
		Trigger:       strPtr("home_brief"),
		UserID:        "user-1",
		WorkspaceID:   &workspaceID,
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if result == nil || !result.Recorded || result.TracingID != id || result.StoreKey == nil || *result.StoreKey != key {
		t.Fatalf("Record result = %+v", result)
	}

	row, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"}, id)
	if err != nil {
		t.Fatalf("FindTracingByID: %v", err)
	}
	if row == nil {
		t.Fatal("inserted row not found")
	}
	expectedInputHash, err := tracing.ComputeInputHash(input)
	if err != nil {
		t.Fatalf("ComputeInputHash: %v", err)
	}
	if row.ID != id || row.Scenario != "home_brief" || row.PromptVersion != "v1.0" ||
		row.PromptHash != "aaaaaa" || row.SchemaName == nil || *row.SchemaName != "HomeBriefOutputSchema" {
		t.Fatalf("row identity fields = %+v", row)
	}
	if row.UserID != "user-1" || row.WorkspaceID == nil || *row.WorkspaceID != "ws-1" {
		t.Fatalf("row scope = user %q workspace %v", row.UserID, row.WorkspaceID)
	}
	if row.InputHash == nil || *row.InputHash != expectedInputHash {
		t.Fatalf("row input_hash = %v, want %s", row.InputHash, expectedInputHash)
	}
	if row.InputHint == nil || *row.InputHint != "杭州天气" {
		t.Fatalf("row input_hint = %v, want 杭州天气", row.InputHint)
	}
	if row.CostUSD == nil || *row.CostUSD != "0.00123456" {
		t.Fatalf("row cost_usd = %v, want 0.00123456", row.CostUSD)
	}
	if row.StorageKey == nil || *row.StorageKey != key {
		t.Fatalf("row storage_key = %v, want %s", row.StorageKey, key)
	}
	if row.Metadata["caller"] != "home_brief_handler" {
		t.Fatalf("row metadata = %#v", row.Metadata)
	}
	if row.ValidationFailed || !row.Success {
		t.Fatalf("row success/validation = %v/%v", row.Success, row.ValidationFailed)
	}
	if row.ParentTracingID == nil || *row.ParentTracingID != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("row parent_tracing_id = %v", row.ParentTracingID)
	}
	if row.AgentID == nil || *row.AgentID != "agent-1" || row.TopicID == nil || *row.TopicID != "topic-1" ||
		row.Trigger == nil || *row.Trigger != "home_brief" || row.Provider == nil || *row.Provider != "openai" ||
		row.Model == nil || *row.Model != "gpt-4o" || row.TraceID == nil || *row.TraceID != "trace-1" ||
		row.SpanID == nil || *row.SpanID != "span-1" {
		t.Fatalf("row optional columns = %+v", row)
	}
	if row.CreatedAt.IsZero() {
		t.Fatal("row created_at is zero")
	}

	var costText, metadataCaller string
	var validationFailed bool
	if err := tracingTestPool.QueryRow(context.Background(),
		`SELECT cost_usd::text, metadata->>'caller', validation_failed
		 FROM llm_generation_tracing WHERE id = $1::uuid`, id).Scan(
		&costText, &metadataCaller, &validationFailed); err != nil {
		t.Fatalf("query inserted row: %v", err)
	}
	if costText != "0.00123456" || metadataCaller != "home_brief_handler" || validationFailed {
		t.Fatalf("raw row = cost %q caller %q validation_failed %v", costText, metadataCaller, validationFailed)
	}

	if len(recording.calls) != 1 {
		t.Fatalf("payload store calls = %d, want 1", len(recording.calls))
	}
	payload := recording.calls[0]
	if payload.CreatedAt != fixedTime.UnixMilli() || payload.TracingID != id ||
		payload.Version != tracing.PayloadVersion || payload.Error != nil {
		t.Fatalf("captured payload = %+v", payload)
	}

	// Store failure: row is preserved, storage_key stays NULL, metadata gets store_error.
	now = fixedTime.Add(time.Minute)
	id = "33333333-3333-4333-8333-333333333333"
	recording.err = errors.New("S3 5xx")
	failureMeta := map[string]any{"caller": "home_brief_handler"}
	result, err = service.Record(context.Background(), tracing.RecordParams{
		CostUSD:          strPtr("0.5"),
		ErrorCode:        strPtr("validation_failed"),
		ErrorDetail:      strPtr("missing summary"),
		InputHint:        strPtr("override hint"),
		Metadata:         failureMeta,
		Model:            strPtr("gpt-4o"),
		Payload:          &tracing.GenerationCallPayload{Input: "bad input", RawOutput: strPtr("raw text")},
		PromptHash:       "bbbbbb",
		PromptVersion:    "v1.0",
		Provider:         strPtr("openai"),
		Scenario:         "topic_title",
		Success:          false,
		UserID:           "user-1",
		ValidationFailed: boolPtr(true),
		WorkspaceID:      &workspaceID,
	})
	if err != nil {
		t.Fatalf("Record(store failure): %v", err)
	}
	if result == nil || !result.Recorded || result.StoreKey != nil ||
		result.StoreError == nil || *result.StoreError != "S3 5xx" {
		t.Fatalf("Record(store failure) result = %+v", result)
	}
	failedRow, err := repo.FindTracingByID(
		context.Background(),
		tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"},
		id,
	)
	if err != nil || failedRow == nil {
		t.Fatalf("FindTracingByID(failed store) = (%+v, %v)", failedRow, err)
	}
	if failedRow.StorageKey != nil {
		t.Fatalf("storage_key = %q, want NULL", *failedRow.StorageKey)
	}
	if failedRow.Metadata["caller"] != "home_brief_handler" || failedRow.Metadata["store_error"] != "S3 5xx" {
		t.Fatalf("failed row metadata = %#v", failedRow.Metadata)
	}
	if _, mutated := failureMeta["store_error"]; mutated {
		t.Fatalf("caller metadata mutated: %#v", failureMeta)
	}
	if failedRow.ErrorCode == nil || *failedRow.ErrorCode != "validation_failed" ||
		failedRow.ErrorDetail == nil || *failedRow.ErrorDetail != "missing summary" ||
		!failedRow.ValidationFailed || failedRow.Success {
		t.Fatalf("failed row error fields = %+v", failedRow)
	}
	if failedRow.CostUSD == nil || *failedRow.CostUSD != "0.50000000" {
		t.Fatalf("failed row cost_usd = %v, want 0.50000000 (scale 8)", failedRow.CostUSD)
	}
	if failedRow.InputHint == nil || *failedRow.InputHint != "override hint" {
		t.Fatalf("failed row input_hint = %v", failedRow.InputHint)
	}
	if failedRow.FeedbackUpdatedAt != nil {
		t.Fatalf("feedback_updated_at = %v, want NULL before feedback", failedRow.FeedbackUpdatedAt)
	}

	// Disabled tracing does not insert rows.
	var beforeCount int
	if err := tracingTestPool.QueryRow(context.Background(),
		"SELECT count(*) FROM llm_generation_tracing").Scan(&beforeCount); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	disabled, err := tracing.NewService(repo, nil, logger)
	if err != nil {
		t.Fatalf("NewService(disabled): %v", err)
	}
	disabledResult, err := disabled.Record(context.Background(), tracing.RecordParams{
		PromptHash: "cccccc", PromptVersion: "v1.0", Scenario: "home_brief", Success: true, UserID: "user-1",
	})
	if err != nil || disabledResult != nil {
		t.Fatalf("disabled Record = (%+v, %v), want (nil, nil)", disabledResult, err)
	}
	var afterCount int
	if err := tracingTestPool.QueryRow(context.Background(),
		"SELECT count(*) FROM llm_generation_tracing").Scan(&afterCount); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if afterCount != beforeCount {
		t.Fatalf("disabled tracing inserted %d rows", afterCount-beforeCount)
	}

	// Feedback success + workspace scoping + personal isolation.
	now = feedbackTime
	data := map[string]any{"clicked_question_index": 1}
	err = service.RecordFeedback(context.Background(), "user-1", "ws-1",
		"11111111-1111-4111-8111-111111111111",
		tracing.FeedbackParams{
			Data:   data,
			Score:  strPtr("1"),
			Signal: tracing.FeedbackSignalPositive,
			Source: "explicit_thumbs",
		})
	if err != nil {
		t.Fatalf("RecordFeedback: %v", err)
	}
	updatedRow, err := repo.FindTracingByID(
		context.Background(),
		tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"},
		"11111111-1111-4111-8111-111111111111",
	)
	if err != nil || updatedRow == nil {
		t.Fatalf("FindTracingByID after feedback = (%+v, %v)", updatedRow, err)
	}
	if updatedRow.FeedbackSignal == nil || *updatedRow.FeedbackSignal != "positive" ||
		updatedRow.FeedbackSource == nil || *updatedRow.FeedbackSource != "explicit_thumbs" ||
		updatedRow.FeedbackScore == nil || *updatedRow.FeedbackScore != "1.00" {
		t.Fatalf("feedback fields = signal %v source %v score %v",
			updatedRow.FeedbackSignal, updatedRow.FeedbackSource, updatedRow.FeedbackScore)
	}
	if updatedRow.FeedbackData["clicked_question_index"] != float64(1) {
		t.Fatalf("feedback_data = %#v", updatedRow.FeedbackData)
	}
	if updatedRow.FeedbackUpdatedAt == nil || !updatedRow.FeedbackUpdatedAt.Equal(feedbackTime) {
		t.Fatalf("feedback_updated_at = %v, want %s", updatedRow.FeedbackUpdatedAt, feedbackTime)
	}

	// Omitting data preserves it; omitting score clears it.
	now = feedbackTime.Add(time.Minute)
	err = service.RecordFeedback(context.Background(), "user-1", "ws-1",
		"11111111-1111-4111-8111-111111111111",
		tracing.FeedbackParams{Signal: tracing.FeedbackSignalNegative, Source: "manual_edit"})
	if err != nil {
		t.Fatalf("RecordFeedback(without data): %v", err)
	}
	updatedRow, err = repo.FindTracingByID(
		context.Background(),
		tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"},
		"11111111-1111-4111-8111-111111111111",
	)
	if err != nil || updatedRow == nil {
		t.Fatalf("FindTracingByID after second feedback = (%+v, %v)", updatedRow, err)
	}
	if updatedRow.FeedbackData["clicked_question_index"] != float64(1) {
		t.Fatalf("feedback_data was not preserved: %#v", updatedRow.FeedbackData)
	}
	if updatedRow.FeedbackScore != nil {
		t.Fatalf("feedback_score = %q, want NULL", *updatedRow.FeedbackScore)
	}
	if updatedRow.FeedbackSignal == nil || *updatedRow.FeedbackSignal != "negative" ||
		updatedRow.FeedbackSource == nil || *updatedRow.FeedbackSource != "manual_edit" {
		t.Fatalf("second feedback fields = %+v", updatedRow)
	}

	// Team scope is workspace-level in the baseline (no visibility column):
	// another member of ws-1 can patch the row, while another workspace cannot.
	if err := service.RecordFeedback(context.Background(), "user-2", "ws-1",
		"11111111-1111-4111-8111-111111111111",
		tracing.FeedbackParams{Signal: tracing.FeedbackSignalNeutral, Source: "downstream_acceptance"}); err != nil {
		t.Fatalf("RecordFeedback team member: %v", err)
	}
	if err := service.RecordFeedback(context.Background(), "user-1", "ws-2",
		"11111111-1111-4111-8111-111111111111",
		tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "explicit_thumbs"}); !tracing.IsNotFound(err) {
		t.Fatalf("RecordFeedback other workspace error = %v, want ErrNotFound", err)
	}

	// Personal row is isolated by user AND workspace_id IS NULL.
	now = fixedTime.Add(2 * time.Minute)
	id = "44444444-4444-4444-8444-444444444444"
	recording.err = nil
	personalKey := "s3://bucket/personal.json"
	recording.key = &personalKey
	result, err = service.Record(context.Background(), tracing.RecordParams{
		PromptHash: "dddddd", PromptVersion: "v1.0", Scenario: "home_brief", Success: true, UserID: "user-1",
	})
	if err != nil || result == nil || !result.Recorded {
		t.Fatalf("Record personal = (%+v, %v)", result, err)
	}
	if err := service.RecordFeedback(context.Background(), "user-2", "",
		"44444444-4444-4444-8444-444444444444",
		tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "explicit_thumbs"}); !tracing.IsNotFound(err) {
		t.Fatalf("RecordFeedback foreign personal row error = %v, want ErrNotFound", err)
	}
	if err := service.RecordFeedback(context.Background(), "user-1", "ws-1",
		"44444444-4444-4444-8444-444444444444",
		tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "explicit_thumbs"}); !tracing.IsNotFound(err) {
		t.Fatalf("RecordFeedback personal row under team scope error = %v, want ErrNotFound", err)
	}
	personalRow, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-1"}, id)
	if err != nil || personalRow == nil {
		t.Fatalf("FindTracingByID(personal) = (%+v, %v)", personalRow, err)
	}
	if personalRow.FeedbackSignal != nil {
		t.Fatalf("foreign feedback updated personal row: %q", *personalRow.FeedbackSignal)
	}
	if found, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-2"}, id); err != nil || found != nil {
		t.Fatalf("FindTracingByID(user-2 personal) = (%+v, %v), want nil", found, err)
	}
	if found, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"}, id); err != nil || found != nil {
		t.Fatalf("FindTracingByID(team scope on personal) = (%+v, %v), want nil", found, err)
	}

	// Nonexistent vs malformed ids.
	if err := service.RecordFeedback(context.Background(), "user-1", "",
		"00000000-0000-4000-8000-000000000999",
		tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "explicit_thumbs"}); !errors.Is(err, tracing.ErrNotFound) {
		t.Fatalf("RecordFeedback missing row error = %v, want ErrNotFound", err)
	}
	if err := service.RecordFeedback(context.Background(), "user-1", "", "not-a-uuid",
		tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "explicit_thumbs"}); !tracing.IsInvalidInput(err) {
		t.Fatalf("RecordFeedback malformed id error = %v, want ErrInvalidInput", err)
	}

	// Database failures map to typed DB errors without leaking the cause.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	err = service.RecordFeedback(canceledCtx, "user-1", "ws-1",
		"11111111-1111-4111-8111-111111111111",
		tracing.FeedbackParams{Signal: tracing.FeedbackSignalPositive, Source: "explicit_thumbs"})
	if !tracing.IsDBFailure(err) || !errors.Is(err, context.Canceled) {
		t.Fatalf("RecordFeedback canceled ctx error = %v, want typed DB failure wrapping context.Canceled", err)
	}
	if strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("typed DB failure message leaks cause: %q", err.Error())
	}
	if _, err := service.FindByID(canceledCtx, "user-1", "ws-1", "11111111-1111-4111-8111-111111111111"); !tracing.IsDBFailure(err) {
		t.Fatalf("FindByID canceled ctx error = %v, want typed DB failure", err)
	}
	if _, err := service.ListRecent(canceledCtx, "user-1", "ws-1", 10); !tracing.IsDBFailure(err) {
		t.Fatalf("ListRecent canceled ctx error = %v, want typed DB failure", err)
	}
}

func TestTracingServiceIntegrationListRecent(t *testing.T) {
	resetTracing(t)
	insertWorkspace(t, "ws-1")

	repo := store.NewTracingRepository(tracingTestPool)
	logger, _ := discardLogger()
	service, err := tracing.NewService(repo, nil, logger)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	baseTime := time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC)
	ws1 := "ws-1"
	rows := []struct {
		id          string
		userID      string
		workspaceID *string
		createdAt   time.Time
	}{
		{id: "00000000-0000-4000-8000-000000000001", userID: "user-a", createdAt: baseTime},
		{id: "00000000-0000-4000-8000-000000000002", userID: "user-a", createdAt: baseTime.Add(2 * time.Minute)},
		{id: "00000000-0000-4000-8000-000000000003", userID: "user-a", createdAt: baseTime.Add(time.Minute)},
		{id: "00000000-0000-4000-8000-000000000004", userID: "user-b", createdAt: baseTime.Add(5 * time.Minute)},
		{id: "00000000-0000-4000-8000-000000000005", userID: "user-a", workspaceID: &ws1, createdAt: baseTime.Add(4 * time.Minute)},
		{id: "00000000-0000-4000-8000-000000000006", userID: "user-b", workspaceID: &ws1, createdAt: baseTime.Add(3 * time.Minute)},
	}
	for _, row := range rows {
		if _, err := repo.InsertTracing(context.Background(), tracing.Record{
			ID:            row.id,
			Scenario:      "home_brief",
			PromptVersion: "v1.0",
			PromptHash:    "abcdef",
			UserID:        row.userID,
			Success:       true,
			WorkspaceID:   row.workspaceID,
		}); err != nil {
			t.Fatalf("InsertTracing %s: %v", row.id, err)
		}
		if _, err := tracingTestPool.Exec(context.Background(),
			"UPDATE llm_generation_tracing SET created_at = $1 WHERE id = $2::uuid",
			row.createdAt, row.id); err != nil {
			t.Fatalf("set created_at %s: %v", row.id, err)
		}
	}

	ids := func(records []tracing.Record) []string {
		out := make([]string, 0, len(records))
		for _, record := range records {
			out = append(out, record.ID)
		}
		return out
	}
	assertIDs := func(t *testing.T, got []tracing.Record, want ...string) {
		t.Helper()
		gotIDs := ids(got)
		if len(gotIDs) != len(want) {
			t.Fatalf("ids = %v, want %v", gotIDs, want)
		}
		for i := range want {
			if gotIDs[i] != want[i] {
				t.Fatalf("ids = %v, want %v", gotIDs, want)
			}
		}
	}

	personal, err := service.ListRecent(context.Background(), "user-a", "", 10)
	if err != nil {
		t.Fatalf("ListRecent personal: %v", err)
	}
	assertIDs(t, personal,
		"00000000-0000-4000-8000-000000000002",
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000001",
	)

	limited, err := service.ListRecent(context.Background(), "user-a", "", 2)
	if err != nil {
		t.Fatalf("ListRecent limit 2: %v", err)
	}
	assertIDs(t, limited,
		"00000000-0000-4000-8000-000000000002",
		"00000000-0000-4000-8000-000000000003",
	)

	defaultLimited, err := service.ListRecent(context.Background(), "user-a", "", 0)
	if err != nil {
		t.Fatalf("ListRecent default: %v", err)
	}
	assertIDs(t, defaultLimited,
		"00000000-0000-4000-8000-000000000002",
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000001",
	)

	team, err := service.ListRecent(context.Background(), "user-a", "ws-1", 10)
	if err != nil {
		t.Fatalf("ListRecent team: %v", err)
	}
	assertIDs(t, team,
		"00000000-0000-4000-8000-000000000005",
		"00000000-0000-4000-8000-000000000006",
	)

	teamOtherUser, err := service.ListRecent(context.Background(), "user-b", "ws-1", 10)
	if err != nil {
		t.Fatalf("ListRecent team other user: %v", err)
	}
	assertIDs(t, teamOtherUser,
		"00000000-0000-4000-8000-000000000005",
		"00000000-0000-4000-8000-000000000006",
	)

	otherWorkspace, err := service.ListRecent(context.Background(), "user-a", "ws-2", 10)
	if err != nil {
		t.Fatalf("ListRecent other workspace: %v", err)
	}
	if len(otherWorkspace) != 0 {
		t.Fatalf("ListRecent other workspace = %v, want empty", ids(otherWorkspace))
	}

	otherPersonal, err := service.ListRecent(context.Background(), "user-b", "", 10)
	if err != nil {
		t.Fatalf("ListRecent other personal: %v", err)
	}
	assertIDs(t, otherPersonal, "00000000-0000-4000-8000-000000000004")

	if found, err := service.FindByID(context.Background(), "user-b", "",
		"00000000-0000-4000-8000-000000000001"); err != nil || found != nil {
		t.Fatalf("FindByID cross-user = (%+v, %v), want nil", found, err)
	}
	if found, err := service.FindByID(context.Background(), "user-b", "ws-1",
		"00000000-0000-4000-8000-000000000005"); err != nil || found == nil {
		t.Fatalf("FindByID same workspace = (%+v, %v), want row", found, err)
	}
	if found, err := service.FindByID(context.Background(), "user-a", "ws-2",
		"00000000-0000-4000-8000-000000000005"); err != nil || found != nil {
		t.Fatalf("FindByID other workspace = (%+v, %v), want nil", found, err)
	}
}

func TestTracingServiceIntegrationConcurrentRecordWithFileStore(t *testing.T) {
	resetTracing(t)

	repo := store.NewTracingRepository(tracingTestPool)
	fileStore, err := tracing.NewFileTracingStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileTracingStore: %v", err)
	}
	logger, _ := discardLogger()
	service, err := tracing.NewService(repo, fileStore, logger)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	const workers = 12
	var wg sync.WaitGroup
	results := make([]*tracing.RecordResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			result, recordErr := service.Record(context.Background(), tracing.RecordParams{
				Metadata:      map[string]any{"worker": index},
				Payload:       &tracing.GenerationCallPayload{Input: fmt.Sprintf("input-%d", index)},
				PromptHash:    "abcdef",
				PromptVersion: "v1.0",
				Scenario:      "concurrent",
				Success:       true,
				UserID:        fmt.Sprintf("user-%d", index),
			})
			if recordErr != nil {
				errs <- recordErr
				return
			}
			results[index] = result
		}(i)
	}
	wg.Wait()
	close(errs)
	for recordErr := range errs {
		t.Fatalf("concurrent Record: %v", recordErr)
	}

	seen := make(map[string]struct{}, workers)
	for i, result := range results {
		if result == nil || !result.Recorded || result.TracingID == "" {
			t.Fatalf("result[%d] = %+v", i, result)
		}
		if _, exists := seen[result.TracingID]; exists {
			t.Fatalf("duplicate tracing id %s", result.TracingID)
		}
		seen[result.TracingID] = struct{}{}
		if result.StoreKey != nil || result.StoreError != nil {
			t.Fatalf("result[%d] store = (%v, %v), want local nil key and no error",
				i, result.StoreKey, result.StoreError)
		}
		row, findErr := service.FindByID(
			context.Background(),
			fmt.Sprintf("user-%d", i),
			"",
			result.TracingID,
		)
		if findErr != nil || row == nil {
			t.Fatalf("FindByID result[%d] = (%+v, %v)", i, row, findErr)
		}
		if row.InputHint == nil || *row.InputHint != fmt.Sprintf("input-%d", i) {
			t.Fatalf("row[%d] input_hint = %v", i, row.InputHint)
		}
		if row.StorageKey != nil {
			t.Fatalf("row[%d] storage_key = %q, want NULL", i, *row.StorageKey)
		}
	}

	var rowCount int
	if err := tracingTestPool.QueryRow(context.Background(),
		"SELECT count(*) FROM llm_generation_tracing").Scan(&rowCount); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rowCount != workers {
		t.Fatalf("row count = %d, want %d", rowCount, workers)
	}

	jsonFiles := 0
	tmpFiles := 0
	err = filepath.WalkDir(fileStore.Root(), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".trace-") || strings.HasPrefix(entry.Name(), ".latest-") {
			tmpFiles++
			return nil
		}
		if entry.Name() != "latest.json" && strings.HasSuffix(entry.Name(), ".json") {
			jsonFiles++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk file store: %v", err)
	}
	if jsonFiles != workers {
		t.Fatalf("saved payload files = %d, want %d", jsonFiles, workers)
	}
	if tmpFiles != 0 {
		t.Fatalf("temporary files left behind: %d", tmpFiles)
	}
	if _, err := os.Stat(filepath.Join(fileStore.Root(), "latest.json")); err != nil {
		t.Fatalf("latest.json missing: %v", err)
	}
}
