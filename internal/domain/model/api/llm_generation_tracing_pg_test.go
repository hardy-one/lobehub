package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

func resetAPITracing(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, table := range []string{"llm_generation_tracing", "workspaces", "users"} {
		if _, err := apiTestPool.Exec(ctx, "DELETE FROM "+table); err != nil {
			t.Fatalf("delete %s: %v", table, err)
		}
	}
}

func insertAPIWorkspace(t *testing.T, id string) {
	t.Helper()
	ctx := context.Background()
	if _, err := apiTestPool.Exec(ctx,
		`INSERT INTO users (id) VALUES ('owner') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatalf("insert workspace owner user: %v", err)
	}
	if _, err := apiTestPool.Exec(ctx,
		`INSERT INTO workspaces (id, slug, name, primary_owner_id) VALUES ($1, $2, $3, 'owner')`, id, id, id); err != nil {
		t.Fatalf("insert workspace %s: %v", id, err)
	}
}

func insertTracingRow(t *testing.T, repo *store.TracingRepository, id, userID string, workspaceID *string) {
	t.Helper()
	if _, err := repo.InsertTracing(context.Background(), tracing.Record{
		ID:            id,
		Scenario:      "home_brief",
		PromptVersion: "v1.0",
		PromptHash:    "abcdef",
		UserID:        userID,
		Success:       true,
		WorkspaceID:   workspaceID,
	}); err != nil {
		t.Fatalf("InsertTracing %s: %v", id, err)
	}
}

func stringPtr(value string) *string {
	return &value
}

func TestLLMGenerationTracingPGRecordFeedbackLifecycle(t *testing.T) {
	resetAPITracing(t)
	insertAPIWorkspace(t, "ws-1")
	insertAPIWorkspace(t, "ws-2")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	repo := store.NewTracingRepository(apiTestPool)
	fixedTime := time.Date(2026, 5, 22, 12, 0, 0, 123_456_000, time.UTC)
	now := fixedTime
	svc, err := tracing.NewService(repo, nil, nil,
		tracing.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	server := startServer(t, svc, testActor(t, "user-1", "ws-1"))

	const (
		teamRowID     = "11111111-1111-4111-8111-111111111111"
		teamRow2ID    = "22222222-2222-4222-8222-222222222222"
		otherWsRowID  = "33333333-3333-4333-8333-333333333333"
		personalRowID = "44444444-4444-4444-8444-444444444444"
	)
	insertTracingRow(t, repo, teamRowID, "user-1", stringPtr("ws-1"))
	insertTracingRow(t, repo, teamRow2ID, "user-2", stringPtr("ws-1"))
	insertTracingRow(t, repo, otherWsRowID, "user-1", stringPtr("ws-2"))
	insertTracingRow(t, repo, personalRowID, "user-1", nil)

	teamScope := tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"}
	findRow := func(t *testing.T, scope tracing.Scope, id string) *tracing.Record {
		t.Helper()
		row, err := repo.FindTracingByID(context.Background(), scope, id)
		if err != nil {
			t.Fatalf("FindTracingByID %s: %v", id, err)
		}
		if row == nil {
			t.Fatalf("row %s not found in scope %+v", id, scope)
		}
		return row
	}

	t.Run("success persists feedback fields", func(t *testing.T) {
		data, err := structpb.NewStruct(map[string]any{
			"accepted_text": "hello",
			"count":         2,
		})
		if err != nil {
			t.Fatalf("NewStruct: %v", err)
		}
		resp, err := server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: teamRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
			Score:     float64Ptr(0.75),
			Data:      data,
		}))
		if err != nil {
			t.Fatalf("RecordFeedback: %v", err)
		}
		if !resp.Msg.GetOk() {
			t.Fatalf("ok = false, want true")
		}
		row := findRow(t, teamScope, teamRowID)
		if row.FeedbackSignal == nil || *row.FeedbackSignal != "positive" ||
			row.FeedbackSource == nil || *row.FeedbackSource != "explicit_thumbs" ||
			row.FeedbackScore == nil || *row.FeedbackScore != "0.75" {
			t.Fatalf("feedback columns = signal %v source %v score %v",
				row.FeedbackSignal, row.FeedbackSource, row.FeedbackScore)
		}
		if row.FeedbackData["accepted_text"] != "hello" || row.FeedbackData["count"] != float64(2) {
			t.Fatalf("feedback_data = %#v", row.FeedbackData)
		}
		if row.FeedbackUpdatedAt == nil || !row.FeedbackUpdatedAt.Equal(fixedTime) {
			t.Fatalf("feedback_updated_at = %v, want %s", row.FeedbackUpdatedAt, fixedTime)
		}
	})

	t.Run("omitted data preserved and omitted score cleared", func(t *testing.T) {
		now = fixedTime.Add(time.Minute)
		resp, err := server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: teamRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEGATIVE,
			Source:    "manual_edit",
		}))
		if err != nil {
			t.Fatalf("RecordFeedback second: %v", err)
		}
		if !resp.Msg.GetOk() {
			t.Fatalf("ok = false, want true")
		}
		row := findRow(t, teamScope, teamRowID)
		if row.FeedbackData["accepted_text"] != "hello" || row.FeedbackData["count"] != float64(2) {
			t.Fatalf("feedback_data was not preserved: %#v", row.FeedbackData)
		}
		if row.FeedbackScore != nil {
			t.Fatalf("feedback_score = %q, want NULL", *row.FeedbackScore)
		}
		if row.FeedbackSignal == nil || *row.FeedbackSignal != "negative" ||
			row.FeedbackSource == nil || *row.FeedbackSource != "manual_edit" {
			t.Fatalf("second feedback columns = signal %v source %v",
				row.FeedbackSignal, row.FeedbackSource)
		}
		if row.FeedbackUpdatedAt == nil || !row.FeedbackUpdatedAt.Equal(now) {
			t.Fatalf("feedback_updated_at = %v, want %s", row.FeedbackUpdatedAt, now)
		}
	})

	t.Run("explicit empty data overwrites previous data", func(t *testing.T) {
		now = fixedTime.Add(2 * time.Minute)
		resp, err := server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: teamRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEUTRAL,
			Source:    "downstream_acceptance",
			Score:     float64Ptr(-1),
			Data:      &structpb.Struct{},
		}))
		if err != nil {
			t.Fatalf("RecordFeedback third: %v", err)
		}
		if !resp.Msg.GetOk() {
			t.Fatalf("ok = false, want true")
		}
		row := findRow(t, teamScope, teamRowID)
		if row.FeedbackData == nil || len(row.FeedbackData) != 0 {
			t.Fatalf("feedback_data = %#v, want empty object", row.FeedbackData)
		}
		if row.FeedbackScore == nil || *row.FeedbackScore != "-1.00" {
			t.Fatalf("feedback_score = %v, want -1.00", row.FeedbackScore)
		}
		if row.FeedbackSignal == nil || *row.FeedbackSignal != "neutral" ||
			row.FeedbackSource == nil || *row.FeedbackSource != "downstream_acceptance" {
			t.Fatalf("third feedback columns = signal %v source %v",
				row.FeedbackSignal, row.FeedbackSource)
		}
	})

	t.Run("team scope is workspace-level not per-user", func(t *testing.T) {
		memberServer := startServer(t, svc, testActor(t, "user-2", "ws-1"))
		resp, err := memberServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: teamRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "usage_in_followup",
		}))
		if err != nil {
			t.Fatalf("RecordFeedback team member: %v", err)
		}
		if !resp.Msg.GetOk() {
			t.Fatalf("ok = false, want true")
		}
		row := findRow(t, tracing.Scope{UserID: "user-2", WorkspaceID: "ws-1"}, teamRowID)
		if row.FeedbackSource == nil || *row.FeedbackSource != "usage_in_followup" {
			t.Fatalf("feedback_source = %v", row.FeedbackSource)
		}
	})

	t.Run("cross workspace and cross user are not found", func(t *testing.T) {
		otherWsServer := startServer(t, svc, testActor(t, "user-1", "ws-2"))
		_, err := otherWsServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: teamRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEGATIVE,
			Source:    "other_workspace_attempt",
		}))
		connectErr := requireCode(t, err, connect.CodeNotFound)
		if connectErr.Message() != "tracing row not found" {
			t.Fatalf("message = %q", connectErr.Message())
		}

		// Personal row is isolated by user and workspace_id IS NULL.
		personalServer := startServer(t, svc, testActor(t, "user-1", ""))
		resp, err := personalServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: personalRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
		}))
		if err != nil {
			t.Fatalf("RecordFeedback personal: %v", err)
		}
		if !resp.Msg.GetOk() {
			t.Fatalf("personal ok = false, want true")
		}
		if row := findRow(t, tracing.Scope{UserID: "user-1"}, personalRowID); row.FeedbackSignal == nil || *row.FeedbackSignal != "positive" {
			t.Fatalf("personal feedback_signal = %v", row.FeedbackSignal)
		}

		foreignPersonal := startServer(t, svc, testActor(t, "user-2", ""))
		_, err = foreignPersonal.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: personalRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEGATIVE,
			Source:    "foreign_personal_attempt",
		}))
		requireCode(t, err, connect.CodeNotFound)

		teamOnPersonal, err := server.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: personalRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEGATIVE,
			Source:    "team_on_personal_attempt",
		}))
		if err == nil {
			t.Fatalf("team scope on personal row succeeded: %+v", teamOnPersonal)
		}
		requireCode(t, err, connect.CodeNotFound)

		unknownServer := startServer(t, svc, testActor(t, "user-1", "ws-1"))
		_, err = unknownServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: "00000000-0000-4000-8000-000000000999",
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
		}))
		requireCode(t, err, connect.CodeNotFound)

		if row := findRow(t, teamScope, teamRowID); row.FeedbackSource == nil || *row.FeedbackSource != "usage_in_followup" {
			t.Fatalf("cross workspace attempt mutated row: %v", row.FeedbackSource)
		}
	})

	t.Run("spoofed headers cannot cross scope", func(t *testing.T) {
		spoofServer := startServer(t, svc, testActor(t, "user-1", "ws-1"), withRequestHeaders(map[string]string{
			"X-User-Id":      "user-2",
			"X-Workspace-Id": "ws-2",
		}))
		_, err := spoofServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: otherWsRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "spoofed_ws2_attempt",
		}))
		requireCode(t, err, connect.CodeNotFound)

		resp, err := spoofServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: teamRow2ID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "spoofed_headers_ws1",
		}))
		if err != nil {
			t.Fatalf("RecordFeedback spoofed ws1: %v", err)
		}
		if !resp.Msg.GetOk() {
			t.Fatalf("spoofed ws1 ok = false, want true")
		}
		if row := findRow(t, tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"}, teamRow2ID); row.FeedbackSource == nil || *row.FeedbackSource != "spoofed_headers_ws1" {
			t.Fatalf("ws1 row feedback_source = %v", row.FeedbackSource)
		}
		if row := findRow(t, tracing.Scope{UserID: "user-1", WorkspaceID: "ws-2"}, otherWsRowID); row.FeedbackSignal != nil {
			t.Fatalf("ws2 row was mutated through spoofed headers: %v", *row.FeedbackSignal)
		}
	})

	t.Run("database failure maps to generic internal", func(t *testing.T) {
		brokenSvc, err := tracing.NewService(store.NewTracingRepository(nil), nil, nil)
		if err != nil {
			t.Fatalf("NewService broken: %v", err)
		}
		brokenServer := startServer(t, brokenSvc, testActor(t, "user-1", "ws-1"))
		_, err = brokenServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: teamRowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
		}))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q, want generic internal error", connectErr.Message())
		}
		for _, leaked := range []string{"nil database", "SELECT", "sql", "pgx", "database"} {
			if strings.Contains(strings.ToLower(connectErr.Error()), strings.ToLower(leaked)) {
				t.Fatalf("internal error leaked %q: %q", leaked, connectErr.Error())
			}
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("internal error must not attach details: %+v", connectErr.Details())
		}
	})
}

func TestLLMGenerationTracingPGInvalidInputDoesNotMutate(t *testing.T) {
	resetAPITracing(t)
	insertAPIWorkspace(t, "ws-1")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	repo := store.NewTracingRepository(apiTestPool)
	const rowID = "55555555-5555-4555-8555-555555555555"
	insertTracingRow(t, repo, rowID, "user-1", stringPtr("ws-1"))

	svc, err := tracing.NewService(repo, nil, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	server := startServer(t, svc, testActor(t, "user-1", "ws-1"))

	cases := []*modelv1.RecordFeedbackRequest{
		{
			TracingId: rowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_UNSPECIFIED,
			Source:    "explicit_thumbs",
		},
		{
			TracingId: rowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "",
		},
		{
			TracingId: "not-a-uuid",
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
		},
		{
			TracingId: rowID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_POSITIVE,
			Source:    "explicit_thumbs",
			Score:     float64Ptr(1.5),
		},
	}
	for _, req := range cases {
		_, err := server.client.RecordFeedback(ctx, connect.NewRequest(req))
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	row, err := repo.FindTracingByID(context.Background(), tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"}, rowID)
	if err != nil || row == nil {
		t.Fatalf("FindTracingByID = (%+v, %v)", row, err)
	}
	if row.FeedbackSignal != nil || row.FeedbackSource != nil || row.FeedbackScore != nil || row.FeedbackData != nil {
		t.Fatalf("invalid input mutated feedback columns: %+v", row)
	}
}
