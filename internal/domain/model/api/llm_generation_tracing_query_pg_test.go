package api_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

func TestLLMGenerationTracingPGQueryReadLifecycle(t *testing.T) {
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

	const (
		teamRowID     = "11111111-1111-4111-8111-111111111111"
		teamRow2ID    = "22222222-2222-4222-8222-222222222222"
		otherWsRowID  = "33333333-3333-4333-8333-333333333333"
		personalRowID = "44444444-4444-4444-8444-444444444444"
		user2Personal = "55555555-5555-4555-8555-555555555555"
		parentRowID   = "66666666-6666-4666-8666-666666666666"
	)
	baseTime := time.Date(2026, 5, 22, 10, 0, 0, 0, time.UTC)

	// Full team row owned by user-1 in ws-1 with every column populated
	// except feedback (patched below).
	insertRichTracingRow(t, repo, tracing.Record{
		ID:               teamRowID,
		Scenario:         "home_brief",
		PromptVersion:    "v1.0",
		PromptHash:       "aaaaaa",
		SchemaName:       stringPtr("HomeBriefOutputSchema"),
		UserID:           "user-1",
		AgentID:          stringPtr("agent-1"),
		TopicID:          stringPtr("topic-1"),
		Trigger:          stringPtr("home_brief"),
		ParentTracingID:  stringPtr(parentRowID),
		Provider:         stringPtr("openai"),
		Model:            stringPtr("gpt-4o"),
		Success:          false,
		ErrorCode:        stringPtr("validation_failed"),
		ErrorDetail:      stringPtr("missing summary"),
		ValidationFailed: true,
		InputHash:        stringPtr("deadbeef"),
		InputHint:        stringPtr("hello world"),
		LatencyMs:        int32Ptr(420),
		InputTokens:      int32Ptr(120),
		OutputTokens:     int32Ptr(40),
		CostUSD:          stringPtr("0.00123456"),
		StorageKey:       stringPtr("s3://bucket/trace.json"),
		TraceID:          stringPtr("trace-1"),
		SpanID:           stringPtr("span-1"),
		Metadata:         map[string]any{"caller": "home_brief_handler", "retry": 1},
		WorkspaceID:      stringPtr("ws-1"),
	}, baseTime.Add(2*time.Minute))
	// Second row in ws-1 owned by user-2. metadata is forced to SQL NULL to
	// verify the unset Struct path; feedback_data starts as SQL NULL too.
	insertRichTracingRow(t, repo, tracing.Record{
		ID:            teamRow2ID,
		Scenario:      "topic_title",
		PromptVersion: "v1.0",
		PromptHash:    "bbbbbb",
		UserID:        "user-2",
		Success:       true,
		WorkspaceID:   stringPtr("ws-1"),
	}, baseTime.Add(4*time.Minute))
	if _, err := apiTestPool.Exec(ctx,
		"UPDATE llm_generation_tracing SET metadata = NULL WHERE id = $1::uuid", teamRow2ID); err != nil {
		t.Fatalf("null metadata: %v", err)
	}
	insertRichTracingRow(t, repo, tracing.Record{
		ID:            otherWsRowID,
		Scenario:      "home_brief",
		PromptVersion: "v1.0",
		PromptHash:    "cccccc",
		UserID:        "user-1",
		Success:       true,
		WorkspaceID:   stringPtr("ws-2"),
	}, baseTime.Add(6*time.Minute))
	insertRichTracingRow(t, repo, tracing.Record{
		ID:            personalRowID,
		Scenario:      "home_brief",
		PromptVersion: "v1.0",
		PromptHash:    "dddddd",
		UserID:        "user-1",
		Success:       true,
	}, baseTime.Add(8*time.Minute))
	insertRichTracingRow(t, repo, tracing.Record{
		ID:            user2Personal,
		Scenario:      "home_brief",
		PromptVersion: "v1.0",
		PromptHash:    "eeeeee",
		UserID:        "user-2",
		Success:       true,
	}, baseTime.Add(10*time.Minute))

	feedbackTime := fixedTime.Add(time.Hour)
	if _, err := repo.UpdateTracingFeedback(
		ctx,
		tracing.Scope{UserID: "user-1", WorkspaceID: "ws-1"},
		teamRowID,
		tracing.FeedbackUpdate{
			Data:      map[string]any{"accepted_text": "hello", "count": float64(2)},
			Score:     stringPtr("0.75"),
			Signal:    tracing.FeedbackSignalPositive,
			Source:    "explicit_thumbs",
			UpdatedAt: feedbackTime,
		},
	); err != nil {
		t.Fatalf("UpdateTracingFeedback: %v", err)
	}

	teamServer := startServer(t, svc, testActor(t, "user-1", "ws-1"))
	memberServer := startServer(t, svc, testActor(t, "user-2", "ws-1"))
	otherWsServer := startServer(t, svc, testActor(t, "user-1", "ws-2"))
	personalServer := startServer(t, svc, testActor(t, "user-1", ""))
	foreignPersonalServer := startServer(t, svc, testActor(t, "user-2", ""))

	t.Run("get returns full row with feedback fields in scope", func(t *testing.T) {
		resp, err := teamServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: teamRowID}))
		if err != nil {
			t.Fatalf("GetTracing: %v", err)
		}
		got := resp.Msg.GetTracing()
		if got == nil {
			t.Fatal("tracing is nil")
		}
		if got.GetId() != teamRowID || got.GetScenario() != "home_brief" ||
			got.GetPromptVersion() != "v1.0" || got.GetPromptHash() != "aaaaaa" ||
			got.GetUserId() != "user-1" || got.GetSuccess() || !got.GetValidationFailed() {
			t.Fatalf("required fields = %+v", got)
		}
		assertOptionalString(t, "schema_name", got.SchemaName, "HomeBriefOutputSchema")
		assertOptionalString(t, "agent_id", got.AgentId, "agent-1")
		assertOptionalString(t, "topic_id", got.TopicId, "topic-1")
		assertOptionalString(t, "trigger", got.Trigger, "home_brief")
		assertOptionalString(t, "parent_tracing_id", got.ParentTracingId, parentRowID)
		assertOptionalString(t, "provider", got.Provider, "openai")
		assertOptionalString(t, "model", got.Model, "gpt-4o")
		assertOptionalString(t, "error_code", got.ErrorCode, "validation_failed")
		assertOptionalString(t, "error_detail", got.ErrorDetail, "missing summary")
		assertOptionalString(t, "input_hash", got.InputHash, "deadbeef")
		assertOptionalString(t, "input_hint", got.InputHint, "hello world")
		assertOptionalString(t, "cost_usd", got.CostUsd, "0.00123456")
		assertOptionalString(t, "storage_key", got.StorageKey, "s3://bucket/trace.json")
		assertOptionalString(t, "trace_id", got.TraceId, "trace-1")
		assertOptionalString(t, "span_id", got.SpanId, "span-1")
		assertOptionalString(t, "workspace_id", got.WorkspaceId, "ws-1")
		assertOptionalString(t, "feedback_signal", got.FeedbackSignal, "positive")
		assertOptionalString(t, "feedback_score", got.FeedbackScore, "0.75")
		assertOptionalString(t, "feedback_source", got.FeedbackSource, "explicit_thumbs")
		if got.LatencyMs == nil || *got.LatencyMs != 420 ||
			got.InputTokens == nil || *got.InputTokens != 120 ||
			got.OutputTokens == nil || *got.OutputTokens != 40 {
			t.Fatalf("usage fields = %v/%v/%v", got.LatencyMs, got.InputTokens, got.OutputTokens)
		}
		if got.FeedbackData == nil ||
			got.FeedbackData.AsMap()["accepted_text"] != "hello" ||
			got.FeedbackData.AsMap()["count"] != float64(2) {
			t.Fatalf("feedback_data = %v", got.FeedbackData)
		}
		if got.FeedbackUpdatedAt == nil || !got.FeedbackUpdatedAt.AsTime().Equal(feedbackTime) {
			t.Fatalf("feedback_updated_at = %v, want %s", got.FeedbackUpdatedAt, feedbackTime)
		}
		if got.Metadata == nil || got.Metadata.AsMap()["caller"] != "home_brief_handler" ||
			got.Metadata.AsMap()["retry"] != float64(1) {
			t.Fatalf("metadata = %v", got.Metadata)
		}
		if got.CreatedAt == nil || !got.CreatedAt.AsTime().Equal(baseTime.Add(2*time.Minute)) {
			t.Fatalf("created_at = %v, want %s", got.CreatedAt, baseTime.Add(2*time.Minute))
		}
	})

	t.Run("team members share workspace rows and unset columns stay unset", func(t *testing.T) {
		resp, err := memberServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: teamRowID}))
		if err != nil {
			t.Fatalf("GetTracing member: %v", err)
		}
		if got := resp.Msg.GetTracing(); got.GetId() != teamRowID || got.FeedbackSignal == nil ||
			got.GetFeedbackSignal() != "positive" {
			t.Fatalf("member row = %+v", got)
		}

		resp, err = teamServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: teamRow2ID}))
		if err != nil {
			t.Fatalf("GetTracing teamRow2: %v", err)
		}
		got := resp.Msg.GetTracing()
		if got.GetUserId() != "user-2" || !got.GetSuccess() || got.GetValidationFailed() {
			t.Fatalf("teamRow2 required = %+v", got)
		}
		if got.SchemaName != nil || got.AgentId != nil || got.TopicId != nil || got.Trigger != nil ||
			got.ParentTracingId != nil || got.Provider != nil || got.Model != nil ||
			got.ErrorCode != nil || got.ErrorDetail != nil || got.InputHash != nil ||
			got.InputHint != nil || got.LatencyMs != nil || got.InputTokens != nil ||
			got.OutputTokens != nil || got.CostUsd != nil || got.StorageKey != nil ||
			got.FeedbackSignal != nil || got.FeedbackScore != nil || got.FeedbackSource != nil ||
			got.FeedbackData != nil || got.FeedbackUpdatedAt != nil ||
			got.TraceId != nil || got.SpanId != nil || got.Metadata != nil {
			t.Fatalf("nullable columns unexpectedly present: %+v", got)
		}
	})

	t.Run("scope isolation returns NotFound", func(t *testing.T) {
		cases := []struct {
			name   string
			server testServer
			id     string
		}{
			{name: "other workspace on ws-1 row", server: otherWsServer, id: teamRowID},
			{name: "ws-1 on ws-2 row", server: teamServer, id: otherWsRowID},
			{name: "ws-1 on personal row", server: teamServer, id: personalRowID},
			{name: "personal on ws-1 row", server: personalServer, id: teamRowID},
			{name: "foreign personal on personal row", server: foreignPersonalServer, id: personalRowID},
			{name: "unknown uuid", server: teamServer, id: "00000000-0000-4000-8000-000000000999"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := tc.server.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tc.id}))
				connectErr := requireCode(t, err, connect.CodeNotFound)
				if connectErr.Message() != "tracing row not found" {
					t.Fatalf("message = %q", connectErr.Message())
				}
			})
		}

		personalResp, err := personalServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: personalRowID}))
		if err != nil {
			t.Fatalf("GetTracing personal owner: %v", err)
		}
		if personalResp.Msg.GetTracing().WorkspaceId != nil {
			t.Fatalf("personal workspace_id = %q, want unset", *personalResp.Msg.GetTracing().WorkspaceId)
		}
		otherWsResp, err := otherWsServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: otherWsRowID}))
		if err != nil {
			t.Fatalf("GetTracing ws-2 owner: %v", err)
		}
		if otherWsResp.Msg.GetTracing().GetWorkspaceId() != "ws-2" {
			t.Fatalf("ws-2 workspace_id = %q", otherWsResp.Msg.GetTracing().GetWorkspaceId())
		}
		user2Resp, err := foreignPersonalServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: user2Personal}))
		if err != nil {
			t.Fatalf("GetTracing user-2 personal: %v", err)
		}
		if user2Resp.Msg.GetTracing().GetUserId() != "user-2" {
			t.Fatalf("user-2 personal user_id = %q", user2Resp.Msg.GetTracing().GetUserId())
		}
	})

	t.Run("feedback_data null versus empty object is preserved", func(t *testing.T) {
		before, err := teamServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: teamRow2ID}))
		if err != nil {
			t.Fatalf("GetTracing before feedback: %v", err)
		}
		if before.Msg.GetTracing().FeedbackData != nil || before.Msg.GetTracing().FeedbackUpdatedAt != nil {
			t.Fatalf("initial feedback fields = %v / %v", before.Msg.GetTracing().FeedbackData, before.Msg.GetTracing().FeedbackUpdatedAt)
		}

		now = fixedTime.Add(2 * time.Hour)
		if _, err := memberServer.client.RecordFeedback(ctx, connect.NewRequest(&modelv1.RecordFeedbackRequest{
			TracingId: teamRow2ID,
			Signal:    modelv1.FeedbackSignal_FEEDBACK_SIGNAL_NEUTRAL,
			Source:    "manual_edit",
			Score:     float64Ptr(0.5),
			Data:      &structpb.Struct{},
		})); err != nil {
			t.Fatalf("RecordFeedback empty data: %v", err)
		}
		after, err := teamServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: teamRow2ID}))
		if err != nil {
			t.Fatalf("GetTracing after feedback: %v", err)
		}
		got := after.Msg.GetTracing()
		if got.FeedbackData == nil || len(got.FeedbackData.GetFields()) != 0 {
			t.Fatalf("empty feedback_data = %v, want present empty Struct", got.FeedbackData)
		}
		assertOptionalString(t, "feedback_signal", got.FeedbackSignal, "neutral")
		assertOptionalString(t, "feedback_score", got.FeedbackScore, "0.50")
		assertOptionalString(t, "feedback_source", got.FeedbackSource, "manual_edit")
		if got.FeedbackUpdatedAt == nil || !got.FeedbackUpdatedAt.AsTime().Equal(now) {
			t.Fatalf("feedback_updated_at = %v, want %s", got.FeedbackUpdatedAt, now)
		}
	})

	t.Run("metadata empty object from insert is a present empty Struct", func(t *testing.T) {
		resp, err := personalServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: personalRowID}))
		if err != nil {
			t.Fatalf("GetTracing personal: %v", err)
		}
		got := resp.Msg.GetTracing()
		if got.Metadata == nil || len(got.Metadata.GetFields()) != 0 {
			t.Fatalf("metadata = %v, want present empty Struct", got.Metadata)
		}
	})

	t.Run("malformed id is InvalidArgument", func(t *testing.T) {
		_, err := teamServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: "not-a-uuid"}))
		requireCode(t, err, connect.CodeInvalidArgument)
	})

	t.Run("spoofed headers cannot cross scope", func(t *testing.T) {
		spoofServer := startServer(t, svc, testActor(t, "user-1", "ws-1"), withRequestHeaders(map[string]string{
			"X-User-Id":      "user-2",
			"X-Workspace-Id": "ws-2",
		}))
		_, err := spoofServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: otherWsRowID}))
		requireCode(t, err, connect.CodeNotFound)
		resp, err := spoofServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: teamRowID}))
		if err != nil {
			t.Fatalf("GetTracing spoofed own scope: %v", err)
		}
		if resp.Msg.GetTracing().GetId() != teamRowID {
			t.Fatalf("spoofed response = %+v", resp.Msg.GetTracing())
		}
	})

	t.Run("database failure maps to generic internal", func(t *testing.T) {
		brokenSvc, err := tracing.NewService(store.NewTracingRepository(nil), nil, nil)
		if err != nil {
			t.Fatalf("NewService broken: %v", err)
		}
		brokenServer := startServer(t, brokenSvc, testActor(t, "user-1", "ws-1"))
		_, err = brokenServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: teamRowID}))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		for _, leaked := range []string{"nil database", "SELECT", "sql", "pgx", "database"} {
			if strings.Contains(strings.ToLower(connectErr.Error()), strings.ToLower(leaked)) {
				t.Fatalf("internal error leaked %q: %q", leaked, connectErr.Error())
			}
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("internal error attached details: %+v", connectErr.Details())
		}
		_, err = brokenServer.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
		connectErr = requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("list message = %q", connectErr.Message())
		}
	})
}

func TestLLMGenerationTracingPGListRecentTracings(t *testing.T) {
	resetAPITracing(t)
	insertAPIWorkspace(t, "ws-1")
	insertAPIWorkspace(t, "ws-2")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	repo := store.NewTracingRepository(apiTestPool)
	svc, err := tracing.NewService(repo, nil, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	baseTime := time.Date(2026, 5, 22, 10, 0, 0, 0, time.UTC)
	const personalCount = 55
	for i := 1; i <= personalCount; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012x", i)
		insertRichTracingRow(t, repo, tracing.Record{
			ID:            id,
			Scenario:      "home_brief",
			PromptVersion: "v1.0",
			PromptHash:    "abcdef",
			UserID:        "user-a",
			Success:       true,
		}, baseTime.Add(time.Duration(i)*time.Minute))
	}
	// Workspace rows: shared across members of ws-1; ws-2 row isolated.
	wsIDs := []struct {
		id          string
		userID      string
		workspaceID string
		createdAt   time.Time
	}{
		{id: "aaaaaaaa-0000-4000-8000-000000000001", userID: "user-a", workspaceID: "ws-1", createdAt: baseTime.Add(100 * time.Minute)},
		{id: "aaaaaaaa-0000-4000-8000-000000000002", userID: "user-b", workspaceID: "ws-1", createdAt: baseTime.Add(101 * time.Minute)},
		{id: "aaaaaaaa-0000-4000-8000-000000000003", userID: "user-a", workspaceID: "ws-2", createdAt: baseTime.Add(102 * time.Minute)},
	}
	for _, row := range wsIDs {
		insertRichTracingRow(t, repo, tracing.Record{
			ID:            row.id,
			Scenario:      "home_brief",
			PromptVersion: "v1.0",
			PromptHash:    "abcdef",
			UserID:        row.userID,
			Success:       true,
			WorkspaceID:   stringPtr(row.workspaceID),
		}, row.createdAt)
	}

	personalServer := startServer(t, svc, testActor(t, "user-a", ""))
	teamServer := startServer(t, svc, testActor(t, "user-a", "ws-1"))
	memberServer := startServer(t, svc, testActor(t, "user-b", "ws-1"))
	otherWsServer := startServer(t, svc, testActor(t, "user-a", "ws-2"))
	emptyServer := startServer(t, svc, testActor(t, "user-c", ""))

	expectedPersonalID := func(i int) string {
		return fmt.Sprintf("00000000-0000-4000-8000-%012x", i)
	}
	assertDescending := func(t *testing.T, tracings []*modelv1.LlmGenerationTracing) {
		t.Helper()
		for i := 1; i < len(tracings); i++ {
			prev := tracings[i-1].GetCreatedAt().AsTime()
			cur := tracings[i].GetCreatedAt().AsTime()
			if cur.After(prev) {
				t.Fatalf("rows not ordered desc at %d: %s then %s", i, prev, cur)
			}
		}
	}

	t.Run("default limit is 50 newest-first", func(t *testing.T) {
		resp, err := personalServer.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
		if err != nil {
			t.Fatalf("ListRecentTracings default: %v", err)
		}
		got := resp.Msg.GetTracings()
		if len(got) != tracing.DefaultListLimit {
			t.Fatalf("len = %d, want %d", len(got), tracing.DefaultListLimit)
		}
		assertDescending(t, got)
		if got[0].GetId() != expectedPersonalID(personalCount) ||
			got[len(got)-1].GetId() != expectedPersonalID(personalCount-tracing.DefaultListLimit+1) {
			t.Fatalf("ids first=%s last=%s", got[0].GetId(), got[len(got)-1].GetId())
		}
		for _, row := range got {
			if row.GetUserId() != "user-a" {
				t.Fatalf("personal list leaked user %q", row.GetUserId())
			}
			if row.WorkspaceId != nil {
				t.Fatalf("personal list leaked workspace %q", *row.WorkspaceId)
			}
		}
	})

	t.Run("limit truncates and non-positive uses default", func(t *testing.T) {
		cases := []struct {
			name      string
			limit     *int32
			wantCount int
		}{
			{name: "limit 3", limit: int32Ptr(3), wantCount: 3},
			{name: "limit 0", limit: int32Ptr(0), wantCount: tracing.DefaultListLimit},
			{name: "limit negative", limit: int32Ptr(-5), wantCount: tracing.DefaultListLimit},
			{name: "limit max int32", limit: int32Ptr(1<<31 - 1), wantCount: personalCount},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				resp, err := personalServer.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{Limit: tc.limit}))
				if err != nil {
					t.Fatalf("ListRecentTracings: %v", err)
				}
				got := resp.Msg.GetTracings()
				if len(got) != tc.wantCount {
					t.Fatalf("len = %d, want %d", len(got), tc.wantCount)
				}
				assertDescending(t, got)
				if got[0].GetId() != expectedPersonalID(personalCount) {
					t.Fatalf("first id = %s, want newest personal row", got[0].GetId())
				}
			})
		}
	})

	t.Run("workspace scope is shared and isolated", func(t *testing.T) {
		for _, server := range []testServer{teamServer, memberServer} {
			resp, err := server.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{Limit: int32Ptr(10)}))
			if err != nil {
				t.Fatalf("ListRecentTracings ws-1: %v", err)
			}
			got := resp.Msg.GetTracings()
			if len(got) != 2 {
				t.Fatalf("ws-1 len = %d, want 2", len(got))
			}
			if got[0].GetId() != "aaaaaaaa-0000-4000-8000-000000000002" ||
				got[1].GetId() != "aaaaaaaa-0000-4000-8000-000000000001" {
				t.Fatalf("ws-1 order = %s, %s", got[0].GetId(), got[1].GetId())
			}
		}

		resp, err := otherWsServer.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{Limit: int32Ptr(10)}))
		if err != nil {
			t.Fatalf("ListRecentTracings ws-2: %v", err)
		}
		got := resp.Msg.GetTracings()
		if len(got) != 1 || got[0].GetId() != "aaaaaaaa-0000-4000-8000-000000000003" ||
			got[0].GetWorkspaceId() != "ws-2" {
			t.Fatalf("ws-2 rows = %+v", got)
		}
	})

	t.Run("empty result is an empty repeated field", func(t *testing.T) {
		resp, err := emptyServer.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
		if err != nil {
			t.Fatalf("ListRecentTracings empty: %v", err)
		}
		if len(resp.Msg.GetTracings()) != 0 {
			t.Fatalf("empty rows = %+v", resp.Msg.GetTracings())
		}
	})

	t.Run("order and fields survive round trip", func(t *testing.T) {
		// Add full fields to the newest ws-2 row and read it via list.
		if _, err := repo.UpdateTracingFeedback(ctx, tracing.Scope{UserID: "user-a", WorkspaceID: "ws-2"},
			"aaaaaaaa-0000-4000-8000-000000000003", tracing.FeedbackUpdate{
				Data:      map[string]any{"k": "v"},
				Score:     stringPtr("-1"),
				Signal:    tracing.FeedbackSignalNegative,
				Source:    "explicit_thumbs",
				UpdatedAt: baseTime.Add(200 * time.Minute),
			}); err != nil {
			t.Fatalf("UpdateTracingFeedback: %v", err)
		}
		resp, err := otherWsServer.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
		if err != nil {
			t.Fatalf("ListRecentTracings ws-2: %v", err)
		}
		got := resp.Msg.GetTracings()
		if len(got) != 1 {
			t.Fatalf("len = %d", len(got))
		}
		row := got[0]
		assertOptionalString(t, "feedback_signal", row.FeedbackSignal, "negative")
		assertOptionalString(t, "feedback_score", row.FeedbackScore, "-1.00")
		assertOptionalString(t, "feedback_source", row.FeedbackSource, "explicit_thumbs")
		if row.FeedbackData == nil || row.FeedbackData.AsMap()["k"] != "v" {
			t.Fatalf("feedback_data = %v", row.FeedbackData)
		}
		if row.FeedbackUpdatedAt == nil || !row.FeedbackUpdatedAt.AsTime().Equal(baseTime.Add(200*time.Minute)) {
			t.Fatalf("feedback_updated_at = %v", row.FeedbackUpdatedAt)
		}
	})
}

func insertRichTracingRow(t *testing.T, repo *store.TracingRepository, record tracing.Record, createdAt time.Time) {
	t.Helper()
	if _, err := repo.InsertTracing(context.Background(), record); err != nil {
		t.Fatalf("InsertTracing %s: %v", record.ID, err)
	}
	if _, err := apiTestPool.Exec(context.Background(),
		"UPDATE llm_generation_tracing SET created_at = $1 WHERE id = $2::uuid",
		createdAt, record.ID); err != nil {
		t.Fatalf("set created_at %s: %v", record.ID, err)
	}
}
