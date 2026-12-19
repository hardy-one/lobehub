package api_test

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	modelv1connect "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model/modelv1connect"
	"github.com/hardy-one/lobehub-native/internal/domain/model/api"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/tracing"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func int32Ptr(value int32) *int32 { return &value }

func TestLLMGenerationTracingGetTracingRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const tracingID = "11111111-1111-4111-8111-111111111111"
	createdAt := time.Date(2026, 5, 22, 11, 22, 33, 444_000_000, time.UTC)
	feedbackAt := time.Date(2026, 5, 22, 12, 0, 0, 123_456_000, time.UTC)
	fake := &fakeService{findRecord: &tracing.Record{
		ID:                tracingID,
		Scenario:          "home_brief",
		PromptVersion:     "v1.0",
		PromptHash:        "aaaaaa",
		SchemaName:        stringPtr("HomeBriefOutputSchema"),
		UserID:            "user_1",
		AgentID:           stringPtr("agent-1"),
		TopicID:           stringPtr("topic-1"),
		Trigger:           stringPtr("home_brief"),
		ParentTracingID:   stringPtr("22222222-2222-4222-8222-222222222222"),
		Provider:          stringPtr("openai"),
		Model:             stringPtr("gpt-4o"),
		Success:           true,
		ErrorCode:         stringPtr("validation_failed"),
		ErrorDetail:       stringPtr("missing summary"),
		ValidationFailed:  true,
		InputHash:         stringPtr("deadbeef"),
		InputHint:         stringPtr("hello world"),
		LatencyMs:         int32Ptr(420),
		InputTokens:       int32Ptr(120),
		OutputTokens:      int32Ptr(40),
		CostUSD:           stringPtr("0.00123456"),
		StorageKey:        stringPtr("s3://bucket/trace.json"),
		FeedbackSignal:    stringPtr("positive"),
		FeedbackScore:     stringPtr("0.75"),
		FeedbackSource:    stringPtr("explicit_thumbs"),
		FeedbackData:      map[string]any{"accepted_text": "hello", "count": float64(2)},
		FeedbackUpdatedAt: &feedbackAt,
		TraceID:           stringPtr("trace-1"),
		SpanID:            stringPtr("span-1"),
		Metadata:          map[string]any{"caller": "home_brief_handler"},
		CreatedAt:         createdAt,
		WorkspaceID:       stringPtr("ws_1"),
	}}
	server := startServer(t, fake, testActor(t, "user_1", "ws_1"))

	resp, err := server.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tracingID}))
	if err != nil {
		t.Fatalf("GetTracing: %v", err)
	}
	if len(fake.findCalls) != 1 {
		t.Fatalf("find calls = %d, want 1", len(fake.findCalls))
	}
	if call := fake.findCalls[0]; call.userID != "user_1" || call.workspaceID != "ws_1" || call.tracingID != tracingID {
		t.Fatalf("find call = %+v", call)
	}

	got := resp.Msg.GetTracing()
	if got == nil {
		t.Fatal("tracing is nil")
	}
	if got.GetId() != tracingID || got.GetScenario() != "home_brief" ||
		got.GetPromptVersion() != "v1.0" || got.GetPromptHash() != "aaaaaa" ||
		got.GetUserId() != "user_1" || !got.GetSuccess() || !got.GetValidationFailed() {
		t.Fatalf("required fields mismatch: %+v", got)
	}
	assertOptionalString(t, "schema_name", got.SchemaName, "HomeBriefOutputSchema")
	assertOptionalString(t, "agent_id", got.AgentId, "agent-1")
	assertOptionalString(t, "topic_id", got.TopicId, "topic-1")
	assertOptionalString(t, "trigger", got.Trigger, "home_brief")
	assertOptionalString(t, "parent_tracing_id", got.ParentTracingId, "22222222-2222-4222-8222-222222222222")
	assertOptionalString(t, "provider", got.Provider, "openai")
	assertOptionalString(t, "model", got.Model, "gpt-4o")
	assertOptionalString(t, "error_code", got.ErrorCode, "validation_failed")
	assertOptionalString(t, "error_detail", got.ErrorDetail, "missing summary")
	assertOptionalString(t, "input_hash", got.InputHash, "deadbeef")
	assertOptionalString(t, "input_hint", got.InputHint, "hello world")
	assertOptionalString(t, "cost_usd", got.CostUsd, "0.00123456")
	assertOptionalString(t, "storage_key", got.StorageKey, "s3://bucket/trace.json")
	assertOptionalString(t, "feedback_signal", got.FeedbackSignal, "positive")
	assertOptionalString(t, "feedback_score", got.FeedbackScore, "0.75")
	assertOptionalString(t, "feedback_source", got.FeedbackSource, "explicit_thumbs")
	assertOptionalString(t, "trace_id", got.TraceId, "trace-1")
	assertOptionalString(t, "span_id", got.SpanId, "span-1")
	assertOptionalString(t, "workspace_id", got.WorkspaceId, "ws_1")
	if got.LatencyMs == nil || *got.LatencyMs != 420 ||
		got.InputTokens == nil || *got.InputTokens != 120 ||
		got.OutputTokens == nil || *got.OutputTokens != 40 {
		t.Fatalf("usage fields = %v/%v/%v", got.LatencyMs, got.InputTokens, got.OutputTokens)
	}
	if got.FeedbackData == nil {
		t.Fatal("feedback_data is nil")
	}
	feedbackData := got.FeedbackData.AsMap()
	if feedbackData["accepted_text"] != "hello" || feedbackData["count"] != float64(2) {
		t.Fatalf("feedback_data = %#v", feedbackData)
	}
	if got.Metadata == nil || got.Metadata.AsMap()["caller"] != "home_brief_handler" {
		t.Fatalf("metadata = %v", got.Metadata)
	}
	if got.FeedbackUpdatedAt == nil || !got.FeedbackUpdatedAt.AsTime().Equal(feedbackAt) ||
		got.FeedbackUpdatedAt.AsTime().UnixNano() != feedbackAt.UnixNano() {
		t.Fatalf("feedback_updated_at = %v, want %s", got.FeedbackUpdatedAt, feedbackAt)
	}
	if got.CreatedAt == nil || !got.CreatedAt.AsTime().Equal(createdAt) ||
		got.CreatedAt.AsTime().UnixNano() != createdAt.UnixNano() {
		t.Fatalf("created_at = %v, want %s", got.CreatedAt, createdAt)
	}

	t.Run("maps full record from real service", func(t *testing.T) {
		record := *fake.findRecord
		repo := &fakeRepository{findResult: &record}
		svc, err := tracing.NewService(repo, nil, nil)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		realServer := startServer(t, svc, testActor(t, "user_1", "ws_1"))
		realResp, err := realServer.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tracingID}))
		if err != nil {
			t.Fatalf("GetTracing real service: %v", err)
		}
		if repo.findScope.UserID != "user_1" || repo.findScope.WorkspaceID != "ws_1" || repo.findID != tracingID {
			t.Fatalf("repo FindTracingByID = scope %+v id %q", repo.findScope, repo.findID)
		}
		if realResp.Msg.GetTracing().CostUsd == nil ||
			realResp.Msg.GetTracing().GetCostUsd() != "0.00123456" {
			t.Fatalf("cost_usd = %v", realResp.Msg.GetTracing().CostUsd)
		}
	})
}

func TestLLMGenerationTracingGetTracingNilAndEmptyPresence(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const tracingID = "11111111-1111-4111-8111-111111111111"
	createdAt := time.Date(2026, 5, 22, 11, 22, 33, 0, time.UTC)
	emptyString := ""
	zero := int32(0)

	cases := []struct {
		name   string
		record tracing.Record
		check  func(t *testing.T, got *modelv1.LlmGenerationTracing)
	}{
		{
			name: "nil optional fields and nil maps stay unset",
			record: tracing.Record{
				ID:            tracingID,
				Scenario:      "home_brief",
				PromptVersion: "v1.0",
				PromptHash:    "aaaaaa",
				UserID:        "user_1",
				CreatedAt:     createdAt,
			},
			check: func(t *testing.T, got *modelv1.LlmGenerationTracing) {
				t.Helper()
				if got.SchemaName != nil || got.AgentId != nil || got.TopicId != nil ||
					got.Trigger != nil || got.ParentTracingId != nil || got.Provider != nil ||
					got.Model != nil || got.ErrorCode != nil || got.ErrorDetail != nil ||
					got.InputHash != nil || got.InputHint != nil || got.LatencyMs != nil ||
					got.InputTokens != nil || got.OutputTokens != nil || got.CostUsd != nil ||
					got.StorageKey != nil || got.FeedbackSignal != nil || got.FeedbackScore != nil ||
					got.FeedbackSource != nil || got.FeedbackData != nil ||
					got.FeedbackUpdatedAt != nil || got.TraceId != nil || got.SpanId != nil ||
					got.Metadata != nil || got.WorkspaceId != nil {
					t.Fatalf("nil record fields were not preserved as unset: %+v", got)
				}
				if got.Success || got.ValidationFailed {
					t.Fatalf("required booleans = %v/%v, want false", got.Success, got.ValidationFailed)
				}
				if got.CreatedAt == nil || !got.CreatedAt.AsTime().Equal(createdAt) {
					t.Fatalf("created_at = %v, want %s", got.CreatedAt, createdAt)
				}
			},
		},
		{
			name: "explicit empty values and empty objects preserve presence",
			record: tracing.Record{
				ID:            tracingID,
				Scenario:      "home_brief",
				PromptVersion: "v1.0",
				PromptHash:    "aaaaaa",
				UserID:        "user_1",
				InputHint:     &emptyString,
				LatencyMs:     &zero,
				FeedbackData:  map[string]any{},
				Metadata:      map[string]any{},
				CreatedAt:     createdAt,
			},
			check: func(t *testing.T, got *modelv1.LlmGenerationTracing) {
				t.Helper()
				if got.InputHint == nil || *got.InputHint != "" {
					t.Fatalf("explicit empty input_hint lost presence: %v", got.InputHint)
				}
				if got.LatencyMs == nil || *got.LatencyMs != 0 {
					t.Fatalf("explicit zero latency_ms lost presence: %v", got.LatencyMs)
				}
				if got.FeedbackData == nil || len(got.FeedbackData.GetFields()) != 0 {
					t.Fatalf("explicit empty feedback_data = %v, want present empty Struct", got.FeedbackData)
				}
				if got.Metadata == nil || len(got.Metadata.GetFields()) != 0 {
					t.Fatalf("explicit empty metadata = %v, want present empty Struct", got.Metadata)
				}
			},
		},
		{
			name: "zero created_at encodes as year 1 timestamp",
			record: tracing.Record{
				ID:            tracingID,
				Scenario:      "home_brief",
				PromptVersion: "v1.0",
				PromptHash:    "aaaaaa",
				UserID:        "user_1",
			},
			check: func(t *testing.T, got *modelv1.LlmGenerationTracing) {
				t.Helper()
				if got.CreatedAt == nil || got.CreatedAt.AsTime().Year() != 1 ||
					!got.CreatedAt.AsTime().IsZero() {
					t.Fatalf("zero created_at = %v", got.CreatedAt)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeService{findRecord: &tc.record}
			server := startServer(t, fake, testActor(t, "user_1", ""))
			resp, err := server.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tracingID}))
			if err != nil {
				t.Fatalf("GetTracing: %v", err)
			}
			tc.check(t, resp.Msg.GetTracing())
			if call := fake.findCalls[0]; call.workspaceID != "" {
				t.Fatalf("personal workspace scope = %q, want empty", call.workspaceID)
			}
		})
	}
}

func TestLLMGenerationTracingListRecentTracingsMappingAndLimits(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	createdAt := time.Date(2026, 5, 22, 11, 0, 0, 0, time.UTC)
	fake := &fakeService{listRecords: []tracing.Record{
		{ID: "00000000-0000-4000-8000-000000000002", Scenario: "b", CreatedAt: createdAt.Add(time.Minute), CostUSD: stringPtr("12.34000000")},
		{ID: "00000000-0000-4000-8000-000000000001", Scenario: "a", CreatedAt: createdAt},
	}}
	server := startServer(t, fake, testActor(t, "user_1", "ws_1"))

	resp, err := server.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
	if err != nil {
		t.Fatalf("ListRecentTracings: %v", err)
	}
	if len(fake.listCalls) != 1 || fake.listCalls[0].userID != "user_1" ||
		fake.listCalls[0].workspaceID != "ws_1" || fake.listCalls[0].limit != 0 {
		t.Fatalf("list call = %+v", fake.listCalls)
	}
	tracings := resp.Msg.GetTracings()
	if len(tracings) != 2 {
		t.Fatalf("tracings = %d, want 2", len(tracings))
	}
	if tracings[0].GetId() != "00000000-0000-4000-8000-000000000002" ||
		tracings[1].GetId() != "00000000-0000-4000-8000-000000000001" {
		t.Fatalf("order = %s, %s", tracings[0].GetId(), tracings[1].GetId())
	}
	assertOptionalString(t, "cost_usd", tracings[0].CostUsd, "12.34000000")
	if tracings[0].GetCreatedAt() == nil || !tracings[0].GetCreatedAt().AsTime().Equal(createdAt.Add(time.Minute)) {
		t.Fatalf("created_at = %v", tracings[0].GetCreatedAt())
	}

	limits := []struct {
		name     string
		limit    *int32
		wantCall int
	}{
		{name: "unset", limit: nil, wantCall: 0},
		{name: "zero", limit: int32Ptr(0), wantCall: 0},
		{name: "negative", limit: int32Ptr(-3), wantCall: -3},
		{name: "positive", limit: int32Ptr(7), wantCall: 7},
		{name: "max int32", limit: int32Ptr(math.MaxInt32), wantCall: math.MaxInt32},
	}
	for _, tc := range limits {
		t.Run(tc.name, func(t *testing.T) {
			fake.listCalls = nil
			_, err := server.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{Limit: tc.limit}))
			if err != nil {
				t.Fatalf("ListRecentTracings: %v", err)
			}
			if len(fake.listCalls) != 1 || fake.listCalls[0].limit != tc.wantCall {
				t.Fatalf("limit passed = %+v, want %d", fake.listCalls, tc.wantCall)
			}
		})
	}

	t.Run("nil repository list encodes as empty repeated", func(t *testing.T) {
		repo := &fakeRepository{listResult: nil}
		svc, err := tracing.NewService(repo, nil, nil)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		realServer := startServer(t, svc, testActor(t, "user_1", "ws_1"))
		emptyResp, err := realServer.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
		if err != nil {
			t.Fatalf("ListRecentTracings(empty): %v", err)
		}
		if len(emptyResp.Msg.GetTracings()) != 0 {
			t.Fatalf("tracings = %+v, want empty", emptyResp.Msg.GetTracings())
		}
		if repo.listScope.UserID != "user_1" || repo.listScope.WorkspaceID != "ws_1" ||
			repo.listLimit != tracing.DefaultListLimit {
			t.Fatalf("repo list = scope %+v limit %d", repo.listScope, repo.listLimit)
		}
	})

	t.Run("real service normalizes limit like 649", func(t *testing.T) {
		cases := []struct {
			name      string
			limit     *int32
			wantLimit int
		}{
			{name: "unset", limit: nil, wantLimit: tracing.DefaultListLimit},
			{name: "zero", limit: int32Ptr(0), wantLimit: tracing.DefaultListLimit},
			{name: "negative", limit: int32Ptr(-3), wantLimit: tracing.DefaultListLimit},
			{name: "positive", limit: int32Ptr(7), wantLimit: 7},
			{name: "max int32", limit: int32Ptr(math.MaxInt32), wantLimit: math.MaxInt32},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				repo := &fakeRepository{}
				svc, err := tracing.NewService(repo, nil, nil)
				if err != nil {
					t.Fatalf("NewService: %v", err)
				}
				realServer := startServer(t, svc, testActor(t, "user_1", ""))
				if _, err := realServer.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{Limit: tc.limit})); err != nil {
					t.Fatalf("ListRecentTracings: %v", err)
				}
				if repo.listLimit != tc.wantLimit {
					t.Fatalf("repo limit = %d, want %d", repo.listLimit, tc.wantLimit)
				}
			})
		}
	})
}

func TestLLMGenerationTracingQueryUnauthenticated(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const tracingID = "11111111-1111-4111-8111-111111111111"
	anonymousPrincipal, err := kernel.NewAnonymousPrincipal()
	if err != nil {
		t.Fatalf("NewAnonymousPrincipal: %v", err)
	}
	anonymousActor, err := kernel.NewActorContext(anonymousPrincipal)
	if err != nil {
		t.Fatalf("NewActorContext(anonymous): %v", err)
	}
	webhookPrincipal, err := kernel.NewWebhookPrincipal()
	if err != nil {
		t.Fatalf("NewWebhookPrincipal: %v", err)
	}
	webhookActor, err := kernel.NewActorContext(webhookPrincipal)
	if err != nil {
		t.Fatalf("NewActorContext(webhook): %v", err)
	}

	actors := []struct {
		name  string
		actor *kernel.ActorContext
	}{
		{name: "no actor", actor: nil},
		{name: "anonymous", actor: anonymousActor},
		{name: "webhook", actor: webhookActor},
	}
	for _, tc := range actors {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeService{findRecord: &tracing.Record{ID: tracingID}}
			server := startServer(t, fake, tc.actor)

			_, err := server.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tracingID}))
			connectErr := requireCode(t, err, connect.CodeUnauthenticated)
			if connectErr.Message() != "authentication required" {
				t.Fatalf("message = %q", connectErr.Message())
			}
			_, err = server.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
			requireCode(t, err, connect.CodeUnauthenticated)
			if len(fake.findCalls) != 0 || len(fake.listCalls) != 0 {
				t.Fatalf("service called without valid actor: %+v %+v", fake.findCalls, fake.listCalls)
			}
		})
	}
}

func TestLLMGenerationTracingGetTracingValidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cases := []struct {
		name string
		req  *modelv1.GetTracingRequest
	}{
		{name: "empty tracing id", req: &modelv1.GetTracingRequest{}},
		{name: "malformed tracing id", req: &modelv1.GetTracingRequest{TracingId: "not-a-uuid"}},
		{name: "whitespace tracing id", req: &modelv1.GetTracingRequest{TracingId: "   "}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeService{}
			server := startServer(t, fake, testActor(t, "user_1", "ws_1"))
			_, err := server.client.GetTracing(ctx, connect.NewRequest(tc.req))
			requireCode(t, err, connect.CodeInvalidArgument)
			if len(fake.findCalls) != 0 {
				t.Fatalf("invalid request reached service: %+v", fake.findCalls)
			}
		})
	}
}

func TestLLMGenerationTracingQueryErrorMapping(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const tracingID = "11111111-1111-4111-8111-111111111111"
	actor := testActor(t, "user_1", "ws_1")

	t.Run("missing row returns NotFound", func(t *testing.T) {
		fake := &fakeService{findRecord: nil}
		server := startServer(t, fake, actor)
		_, err := server.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tracingID}))
		connectErr := requireCode(t, err, connect.CodeNotFound)
		if connectErr.Message() != "tracing row not found" {
			t.Fatalf("message = %q", connectErr.Message())
		}
		if len(fake.findCalls) != 1 {
			t.Fatalf("find calls = %d, want 1", len(fake.findCalls))
		}
	})

	errCases := []struct {
		name    string
		err     error
		want    connect.Code
		message string
	}{
		{
			name:    "service not found",
			err:     &tracing.Error{Kind: tracing.ErrorKindNotFound, Message: "tracing row not found"},
			want:    connect.CodeNotFound,
			message: "tracing row not found",
		},
		{
			name:    "service invalid input",
			err:     &tracing.Error{Kind: tracing.ErrorKindInvalidInput, Message: "tracingId must be a valid UUID"},
			want:    connect.CodeInvalidArgument,
			message: "tracingId must be a valid UUID",
		},
		{
			name:    "service db failure",
			err:     &tracing.Error{Kind: tracing.ErrorKindDBFailure, Message: "tracing storage unavailable"},
			want:    connect.CodeInternal,
			message: "internal error",
		},
		{
			name:    "unknown error",
			err:     errors.New("unexpected raw error"),
			want:    connect.CodeInternal,
			message: "internal error",
		},
	}
	for _, tc := range errCases {
		t.Run(tc.name+"/get", func(t *testing.T) {
			fake := &fakeService{findErr: tc.err}
			server := startServer(t, fake, actor)
			_, err := server.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tracingID}))
			connectErr := requireCode(t, err, tc.want)
			if connectErr.Message() != tc.message {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.message)
			}
			if tc.want == connect.CodeInternal {
				if strings.Contains(connectErr.Error(), "tracing storage") ||
					strings.Contains(connectErr.Error(), "unexpected raw error") {
					t.Fatalf("internal error leaked cause: %q", connectErr.Error())
				}
				if len(connectErr.Details()) != 0 {
					t.Fatalf("internal error attached details: %+v", connectErr.Details())
				}
			}
		})
		t.Run(tc.name+"/list", func(t *testing.T) {
			fake := &fakeService{listErr: tc.err}
			server := startServer(t, fake, actor)
			_, err := server.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
			connectErr := requireCode(t, err, tc.want)
			if connectErr.Message() != tc.message {
				t.Fatalf("message = %q, want %q", connectErr.Message(), tc.message)
			}
		})
	}

	t.Run("real service db failure maps to generic internal", func(t *testing.T) {
		repo := &fakeRepository{
			findErr: errors.New("SELECT secret_column FROM private_table: connection refused"),
			listErr: errors.New("SELECT secret_column FROM private_table: connection refused"),
		}
		svc, err := tracing.NewService(repo, nil, nil)
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		server := startServer(t, svc, actor)

		_, err = server.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tracingID}))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q, want generic internal error", connectErr.Message())
		}
		for _, leaked := range []string{"SELECT", "secret_column", "private_table", "connection refused", "tracing storage"} {
			if strings.Contains(connectErr.Error(), leaked) {
				t.Fatalf("internal error leaked %q: %q", leaked, connectErr.Error())
			}
		}
		if len(connectErr.Details()) != 0 {
			t.Fatalf("internal error attached details: %+v", connectErr.Details())
		}

		_, err = server.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
		connectErr = requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("list message = %q, want generic internal error", connectErr.Message())
		}
		for _, leaked := range []string{"SELECT", "secret_column", "private_table", "connection refused", "tracing storage"} {
			if strings.Contains(connectErr.Error(), leaked) {
				t.Fatalf("list internal error leaked %q: %q", leaked, connectErr.Error())
			}
		}
	})

	t.Run("unconvertible struct maps to generic internal", func(t *testing.T) {
		fake := &fakeService{findRecord: &tracing.Record{
			ID:       tracingID,
			Metadata: map[string]any{"bad": func() {}},
		}}
		server := startServer(t, fake, actor)
		_, err := server.client.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{TracingId: tracingID}))
		connectErr := requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("message = %q", connectErr.Message())
		}

		fake.listRecords = []tracing.Record{{ID: tracingID, FeedbackData: map[string]any{"bad": make(chan int)}}}
		_, err = server.client.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
		connectErr = requireCode(t, err, connect.CodeInternal)
		if connectErr.Message() != "internal error" {
			t.Fatalf("list message = %q", connectErr.Message())
		}
	})
}

func TestLLMGenerationTracingQueryNilRequestAndNilServiceDoNotPanic(t *testing.T) {
	ctx := kernel.WithActorContext(context.Background(), testActor(t, "user_1", "ws_1"))
	fake := &fakeService{}
	handler := api.NewLLMGenerationTracingHandler(fake)

	_, err := handler.GetTracing(ctx, nil)
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = handler.ListRecentTracings(ctx, nil)
	requireCode(t, err, connect.CodeInvalidArgument)

	nilServiceHandler := api.NewLLMGenerationTracingHandler(nil)
	_, err = nilServiceHandler.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{}))
	requireCode(t, err, connect.CodeInternal)
	_, err = nilServiceHandler.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
	requireCode(t, err, connect.CodeInternal)

	var nilHandler *api.LLMGenerationTracingHandler
	_, err = nilHandler.GetTracing(ctx, connect.NewRequest(&modelv1.GetTracingRequest{}))
	requireCode(t, err, connect.CodeInternal)
	_, err = nilHandler.ListRecentTracings(ctx, connect.NewRequest(&modelv1.ListRecentTracingsRequest{}))
	requireCode(t, err, connect.CodeInternal)
}

func TestLLMGenerationTracingQueryProtoJSONRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const tracingID = "11111111-1111-4111-8111-111111111111"
	createdAt := time.Date(2026, 5, 22, 11, 22, 33, 0, time.UTC)
	fake := &fakeService{findRecord: &tracing.Record{
		ID:            tracingID,
		Scenario:      "home_brief",
		PromptVersion: "v1.0",
		PromptHash:    "aaaaaa",
		UserID:        "user_json",
		CostUSD:       stringPtr("0.00123456"),
		FeedbackData:  map[string]any{},
		Metadata:      map[string]any{"retry": float64(1)},
		CreatedAt:     createdAt,
		WorkspaceID:   stringPtr("ws_json"),
	}}
	server := startServer(t, fake, testActor(t, "user_json", "ws_json"), connect.WithProtoJSON())

	rawReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		server.url+"/"+modelv1connect.LLMGenerationTracingServiceName+"/GetTracing",
		strings.NewReader(`{"tracingId":"`+tracingID+`"}`))
	if err != nil {
		t.Fatalf("new raw request: %v", err)
	}
	rawReq.Header.Set("Content-Type", "application/json")
	rawReq.Header.Set("Connect-Protocol-Version", "1")
	rawResp, err := server.h2c.Do(rawReq)
	if err != nil {
		t.Fatalf("raw JSON request: %v", err)
	}
	defer rawResp.Body.Close()
	body, err := io.ReadAll(rawResp.Body)
	if err != nil {
		t.Fatalf("read raw response: %v", err)
	}
	if rawResp.StatusCode != http.StatusOK {
		t.Fatalf("raw status = %d body=%s", rawResp.StatusCode, body)
	}
	text := string(body)
	for _, want := range []string{`"costUsd":"0.00123456"`, `"feedbackData":{}`, `"metadata":{"retry":1}`, `"scenario":"home_brief"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("raw response %s missing %s", text, want)
		}
	}
}

func assertOptionalString(t *testing.T, name string, got *string, want string) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s is nil, want %q", name, want)
	}
	if *got != want {
		t.Fatalf("%s = %q, want %q", name, *got, want)
	}
}
