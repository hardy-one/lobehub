package router_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/router"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func TestAttemptRecordFieldsAndConfigurationMerge(t *testing.T) {
	invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
		if err := emit(protocol.Usage{
			PromptTokens:     12,
			CompletionTokens: 8,
			TotalTokens:      20,
			CachedTokens:     4,
			CacheWriteTokens: 1,
			ReasoningTokens:  2,
		}); err != nil {
			return err
		}
		return emitText(emit, "hello")
	}}
	var recorded []router.AttemptRecord
	var successes []router.RouteSuccess
	runtime := mustRuntime(t, router.Options{
		ID:          "runtime-1",
		APIKey:      "runtime-key",
		BaseURL:     "https://runtime.example/v1",
		UserID:      "runtime-user",
		WorkspaceID: "runtime-workspace",
		DefaultHeaders: map[string]string{
			"X-Runtime": "runtime",
			"X-Shared":  "runtime",
		},
		ModelParams: router.ModelParams{
			Temperature: floatPtr(0.1),
			MaxTokens:   intPtr(64),
		},
		Invoker: invoker,
		Routers: []router.Router{{
			ID:       "router-1",
			Name:     "Primary",
			APIType:  "openai",
			Provider: "openai",
			Models:   []string{"model-x"},
			APIKey:   "router-key",
			BaseURL:  "https://router.example/v1",
			DefaultHeaders: map[string]string{
				"X-Router": "router",
				"X-Shared": "router",
			},
			ModelParams: router.ModelParams{
				Temperature: floatPtr(0.2),
				MaxTokens:   intPtr(128),
			},
			ProviderParams: map[string]any{"region": "us-east"},
			Options: []router.Option{{
				ID:       "channel-1",
				Remark:   "primary",
				APIKey:   "option-key",
				BaseURL:  "https://channel.example/v1",
				APIType:  "openai",
				Provider: "openai",
				DefaultHeaders: map[string]string{
					"X-Channel": "channel",
					"X-Shared":  "channel",
				},
				ModelParams: router.ModelParams{
					Temperature: floatPtr(0.7),
				},
				ProviderParams: map[string]any{"partition": "p1"},
				Weight:         floatPtr(70),
			}},
		}},
		OnAttempt: func(_ context.Context, record router.AttemptRecord) error {
			recorded = append(recorded, record)
			return nil
		},
		OnRouteSuccess: func(_ context.Context, event router.RouteSuccess) error {
			successes = append(successes, event)
			return nil
		},
	})

	request := textRequest("model-x")
	request.Metadata = map[string]any{"traceId": "trace-1", "topicId": "tpc_1"}
	request.UserID = "user-1"
	request.WorkspaceID = "workspace-1"
	request.Headers = map[string]string{"x-request": "request", "x-shared": "request"}

	result, err := runtime.Chat(context.Background(), request, nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}

	calls := invoker.snapshot()
	if len(calls) != 1 {
		t.Fatalf("invoker calls = %d, want 1", len(calls))
	}
	input := calls[0]
	if input.Provider != "openai" || input.Model != "model-x" {
		t.Fatalf("input identity = %#v", input)
	}
	if input.Credentials.APIKey != "option-key" ||
		input.Credentials.BaseURL != "https://channel.example/v1" {
		t.Fatalf("credentials = %#v", input.Credentials)
	}
	if input.UserID != "user-1" || input.WorkspaceID != "workspace-1" {
		t.Fatalf("input user/workspace = %q/%q", input.UserID, input.WorkspaceID)
	}
	if input.Attempt == nil {
		t.Fatal("attempt attribution missing from InvokeInput")
	}
	if input.Attempt.RequestID != result.RequestID ||
		input.Attempt.AttemptID != result.Attempts[0].AttemptID ||
		input.Attempt.RuntimeID != "runtime-1" ||
		input.Attempt.RouterID != "router-1" ||
		input.Attempt.ChannelID != "channel-1" ||
		input.Attempt.OptionIndex != 0 {
		t.Fatalf("input attempt = %#v", input.Attempt)
	}
	if input.Attempt.Metadata["traceId"] != "trace-1" ||
		input.Attempt.Metadata["topicId"] != "tpc_1" {
		t.Fatalf("input attempt metadata = %#v", input.Attempt.Metadata)
	}
	if !input.Request.Stream {
		t.Fatal("chat should default to streaming")
	}
	if input.Request.Temperature == nil || *input.Request.Temperature != 0.7 {
		t.Fatalf("temperature = %v, want option default 0.7", input.Request.Temperature)
	}
	if input.Request.MaxTokens == nil || *input.Request.MaxTokens != 128 {
		t.Fatalf("max tokens = %v, want router default 128", input.Request.MaxTokens)
	}
	wantHeaders := map[string]string{
		"X-Runtime": "runtime",
		"X-Router":  "router",
		"X-Channel": "channel",
		"X-Request": "request",
		"X-Shared":  "request",
	}
	if !reflect.DeepEqual(input.ExtraHeaders, wantHeaders) {
		t.Fatalf("headers = %#v, want %#v", input.ExtraHeaders, wantHeaders)
	}

	if len(recorded) != 1 {
		t.Fatalf("onAttempt calls = %d, want 1", len(recorded))
	}
	record := recorded[0]
	if record.RuntimeID != "runtime-1" || record.RouterID != "router-1" ||
		record.ChannelID != "channel-1" || record.OptionIndex != 0 ||
		record.APIType != "openai" || record.Provider != "openai" ||
		record.Model != "model-x" || record.Remark != "primary" ||
		record.UserID != "user-1" || !record.Streaming {
		t.Fatalf("attempt identity = %#v", record)
	}
	if record.Outcome != router.OutcomeCompleted || !record.Success || !record.Committed ||
		record.Error != nil || record.FinishReason != "stop" {
		t.Fatalf("attempt outcome = %#v", record)
	}
	if record.StartedAt.IsZero() || record.CompletedAt.IsZero() ||
		record.CompletedAt.Before(record.StartedAt) || record.Duration < 0 {
		t.Fatalf("attempt timings = %#v", record)
	}
	if record.Weight == nil || *record.Weight != 70 {
		t.Fatalf("attempt weight = %v", record.Weight)
	}
	if record.Usage == nil || record.Usage.PromptTokens != 12 ||
		record.Usage.CompletionTokens != 8 || record.Usage.TotalTokens != 20 ||
		record.Usage.CachedTokens != 4 || record.Usage.CacheWriteTokens != 1 ||
		record.Usage.ReasoningTokens != 2 {
		t.Fatalf("attempt usage = %#v", record.Usage)
	}
	if record.ProviderParams["region"] != "us-east" ||
		record.ProviderParams["partition"] != "p1" {
		t.Fatalf("provider params = %#v", record.ProviderParams)
	}
	if record.Metadata["traceId"] != "trace-1" || record.Metadata["topicId"] != "tpc_1" {
		t.Fatalf("attempt metadata = %#v", record.Metadata)
	}

	// Request metadata is cloned into the attempt and input attribution.
	request.Metadata["topicId"] = "mutated"
	if result.Attempts[0].Metadata["topicId"] != "tpc_1" ||
		input.Attempt.Metadata["topicId"] != "tpc_1" {
		t.Fatalf("metadata mutation leaked: result=%#v input=%#v",
			result.Attempts[0].Metadata, input.Attempt.Metadata)
	}

	if len(successes) != 1 {
		t.Fatalf("onRouteSuccess calls = %d, want 1", len(successes))
	}
	success := successes[0]
	if success.ChannelID != "channel-1" || success.FirstChannelID != "channel-1" ||
		success.RouterID != "router-1" || success.RuntimeID != "runtime-1" ||
		success.Method != router.MethodChat || success.Model != "model-x" ||
		success.UserID != "user-1" || !success.Weighted || success.Attempts != 1 ||
		success.ChannelWeight == nil || *success.ChannelWeight != 70 {
		t.Fatalf("route success = %#v", success)
	}
	if success.Metadata["traceId"] != "trace-1" {
		t.Fatalf("route success metadata = %#v", success.Metadata)
	}
}

func TestRequestValuesOverrideModelDefaults(t *testing.T) {
	invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
		return emitText(emit, "ok")
	}}
	runtime := mustRuntime(t, router.Options{
		Invoker:     invoker,
		ModelParams: router.ModelParams{Temperature: floatPtr(0.1), MaxTokens: intPtr(10)},
		Routers: []router.Router{{
			ID:       "router-1",
			Provider: "openai",
			Models:   []string{"model-x"},
			Options: []router.Option{{
				ID: "channel-1",
				ModelParams: router.ModelParams{
					Temperature: floatPtr(0.5),
					MaxTokens:   intPtr(20),
					Stream:      boolPtr(false),
				},
			}},
		}},
	})
	request := textRequest("model-x")
	request.Request.Temperature = floatPtr(0.9)
	request.Request.MaxTokens = intPtr(99)
	request.Stream = boolPtr(true)
	if _, err := runtime.Chat(context.Background(), request, nil); err != nil {
		t.Fatalf("chat: %v", err)
	}
	input := invoker.snapshot()[0]
	if *input.Request.Temperature != 0.9 || *input.Request.MaxTokens != 99 ||
		!input.Request.Stream {
		t.Fatalf("request merge = %#v", input.Request)
	}
}

func TestAttemptOutcomes(t *testing.T) {
	cases := []struct {
		name      string
		run       func(ctx context.Context, emit protocol.EmitFunc) error
		outcome   router.AttemptOutcome
		wantError bool
		errorKind string
	}{
		{
			name: "completed",
			run: func(_ context.Context, emit protocol.EmitFunc) error {
				return emitText(emit, "ok")
			},
			outcome: router.OutcomeCompleted,
		},
		{
			name: "empty",
			run: func(_ context.Context, emit protocol.EmitFunc) error {
				return emitEmpty(emit, nil)
			},
			outcome:   router.OutcomeEmpty,
			wantError: true,
			errorKind: string(router.ErrorKindEmptyCompletion),
		},
		{
			name: "interrupted",
			run: func(_ context.Context, emit protocol.EmitFunc) error {
				if err := emit(protocol.Usage{PromptTokens: 1, TotalTokens: 1}); err != nil {
					return err
				}
				return upstreamStream("connection reset")
			},
			outcome:   router.OutcomeInterrupted,
			wantError: true,
			errorKind: string(app.ErrorKindUpstreamStream),
		},
		{
			name: "failed",
			run: func(context.Context, protocol.EmitFunc) error {
				return upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit")
			},
			outcome:   router.OutcomeFailed,
			wantError: true,
			errorKind: string(app.ErrorKindUpstreamHTTP),
		},
		{
			name: "cancelled",
			run: func(ctx context.Context, _ protocol.EmitFunc) error {
				cancel, ok := ctx.Value(cancelKey{}).(context.CancelFunc)
				if ok {
					cancel()
				}
				return ctx.Err()
			},
			outcome:   router.OutcomeCancelled,
			wantError: true,
			errorKind: string(router.ErrorKindCanceled),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var cancel context.CancelFunc
			if tc.outcome == router.OutcomeCancelled {
				ctx, cancel = context.WithCancel(ctx)
				defer cancel()
				ctx = context.WithValue(ctx, cancelKey{}, cancel)
			}
			runtime := mustRuntime(t, router.Options{
				Invoker: &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
					return tc.run(ctx, emit)
				}},
				Routers: []router.Router{twoOptionRouter(
					router.Option{ID: "channel-a", Provider: "openai"},
				)},
			})
			result, err := runtime.Chat(ctx, textRequest("model-x"), nil)
			if (err != nil) != tc.wantError {
				t.Fatalf("error = %v, wantError=%v", err, tc.wantError)
			}
			if result == nil || len(result.Attempts) != 1 {
				t.Fatalf("result = %#v", result)
			}
			attempt := result.Attempts[0]
			if attempt.Outcome != tc.outcome {
				t.Fatalf("outcome = %q, want %q", attempt.Outcome, tc.outcome)
			}
			if tc.outcome == router.OutcomeCompleted {
				if !attempt.Success || attempt.Error != nil || attempt.ErrorKind != "" {
					t.Fatalf("completed attempt = %#v", attempt)
				}
				return
			}
			if attempt.Success {
				t.Fatalf("failed outcome marked success: %#v", attempt)
			}
			if attempt.ErrorKind != tc.errorKind {
				t.Fatalf("errorKind = %q, want %q", attempt.ErrorKind, tc.errorKind)
			}
		})
	}
}

type cancelKey struct{}

func TestUsageAggregationAcrossAttempts(t *testing.T) {
	seen := []string{}
	invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
		seen = append(seen, attemptChannel(input))
		switch call {
		case 1:
			if err := emit(protocol.Usage{
				PromptTokens:     11,
				CompletionTokens: 1,
				TotalTokens:      12,
				CachedTokens:     2,
				CacheWriteTokens: 3,
				ReasoningTokens:  4,
			}); err != nil {
				return err
			}
			return upstreamStream("interrupted")
		case 2:
			return emitEmpty(emit, usageRecord(20, 2, 22, 5, 6, 7))
		default:
			if err := emit(protocol.Usage{
				PromptTokens:     3,
				CompletionTokens: 4,
				TotalTokens:      7,
				CachedTokens:     1,
				CacheWriteTokens: 1,
				ReasoningTokens:  1,
			}); err != nil {
				return err
			}
			return emitText(emit, "ok")
		}
	}}
	runtime := mustRuntime(t, router.Options{
		Invoker: invoker,
		Routers: []router.Router{twoOptionRouter(
			router.Option{ID: "a", Provider: "openai", Weight: floatPtr(10)},
			router.Option{ID: "b", Provider: "openai"},
			router.Option{ID: "c", Provider: "openai"},
		)},
		ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
			return true, nil
		},
	})
	result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if !reflect.DeepEqual(seen, []string{"a", "b", "c"}) {
		t.Fatalf("attempted = %v", seen)
	}
	wantOutcomes := []router.AttemptOutcome{
		router.OutcomeInterrupted,
		router.OutcomeEmpty,
		router.OutcomeCompleted,
	}
	for i, want := range wantOutcomes {
		if result.Attempts[i].Outcome != want {
			t.Fatalf("attempt %d outcome = %q, want %q", i, result.Attempts[i].Outcome, want)
		}
	}
	if result.Attempts[0].Usage == nil || result.Attempts[0].Usage.TotalTokens != 12 ||
		result.Attempts[1].Usage == nil || result.Attempts[1].Usage.TotalTokens != 22 ||
		result.Attempts[2].Usage == nil || result.Attempts[2].Usage.TotalTokens != 7 {
		t.Fatalf("attempt usages = %#v", result.Attempts)
	}
	wantTotal := model.TokenUsage{
		PromptTokens:     34,
		CompletionTokens: 7,
		TotalTokens:      41,
		CachedTokens:     8,
		CacheWriteTokens: 10,
		ReasoningTokens:  12,
	}
	if result.TotalUsage != wantTotal {
		t.Fatalf("total usage = %#v, want %#v", result.TotalUsage, wantTotal)
	}
	if got := router.AggregateUsage(result.Attempts); got != wantTotal {
		t.Fatalf("aggregate usage = %#v, want %#v", got, wantTotal)
	}
	if result.ServingUsage == nil || *result.ServingUsage != (model.TokenUsage{
		PromptTokens:     3,
		CompletionTokens: 4,
		TotalTokens:      7,
		CachedTokens:     1,
		CacheWriteTokens: 1,
		ReasoningTokens:  1,
	}) {
		t.Fatalf("serving usage = %#v", result.ServingUsage)
	}
	if sum := router.AddTokenUsage(
		model.TokenUsage{PromptTokens: 1, TotalTokens: 1},
		model.TokenUsage{CompletionTokens: 2, TotalTokens: 2},
	); sum.PromptTokens != 1 || sum.CompletionTokens != 2 || sum.TotalTokens != 3 {
		t.Fatalf("AddTokenUsage = %#v", sum)
	}
}

func TestCallbackFailuresAndPanicsDoNotBreakRouting(t *testing.T) {
	seen := []string{}
	invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
		seen = append(seen, attemptChannel(input))
		if call == 1 {
			return upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit")
		}
		return emitText(emit, "ok")
	}}
	runtime := mustRuntime(t, router.Options{
		Invoker: invoker,
		Routers: []router.Router{twoOptionRouter()},
		ShouldStopFallback: func(context.Context, router.StopFallbackRequest) (bool, error) {
			panic("policy boom")
		},
		OnAttempt: func(context.Context, router.AttemptRecord) error {
			panic("attempt observer boom")
		},
		OnRouteSuccess: func(context.Context, router.RouteSuccess) error {
			return errors.New("affinity storage down")
		},
	})
	result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
		t.Fatalf("attempted = %v", seen)
	}
	if result.Serving == nil || result.Serving.ChannelID != "channel-b" {
		t.Fatalf("serving = %#v", result.Serving)
	}
}

func TestMaxSameOptionRetriesCap(t *testing.T) {
	calls := 0
	runtime := mustRuntime(t, router.Options{
		Invoker: &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			calls++
			return emitEmpty(emit, nil)
		}},
		Routers: []router.Router{twoOptionRouter(
			router.Option{ID: "channel-a", Provider: "openai"},
		)},
		ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
			return true, nil
		},
		ShouldRetryChatAttempt: func(
			context.Context,
			router.AttemptRecord,
			router.RetryContext,
		) (bool, error) {
			return true, nil
		},
		MaxSameOptionRetries: 2,
	})
	result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
	if !router.IsKind(err, router.ErrorKindEmptyCompletion) {
		t.Fatalf("error = %v, want empty_completion", err)
	}
	if calls != 3 || len(result.Attempts) != 3 {
		t.Fatalf("calls = %d attempts = %d, want 3", calls, len(result.Attempts))
	}
}

func TestIsNonRetryable(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		stop   bool
		reason string
	}{
		{
			name: "rate limit falls back",
			err:  upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit"),
			stop: false,
		},
		{
			name: "context window stops",
			err:  upstreamHTTP(400, providers.ErrorContextWindowExceeded, "context length exceeded"),
			stop: true,
		},
		{
			name:   "image decode stops with reason",
			err:    upstreamHTTP(400, providers.ErrorProviderBiz, "Failed to decode image data"),
			stop:   true,
			reason: "imageDecode",
		},
		{
			name: "429 image phrase still falls back",
			err:  upstreamHTTP(429, providers.ErrorProviderBiz, "Unable to process input image"),
			stop: false,
		},
		{
			name: "content filter code stops",
			err: &app.Error{
				Kind:       app.ErrorKindUpstreamHTTP,
				StatusCode: 400,
				Code:       "content_filter",
				ErrorType:  providers.ErrorProviderBiz,
				Message:    "blocked",
			},
			stop: true,
		},
		{
			name: "invalid api key error type falls back",
			err: &app.Error{
				Kind:       app.ErrorKindUpstreamHTTP,
				StatusCode: 400,
				ErrorType:  providers.ErrorInvalidAPIKey,
				Message:    "Unauthorized",
			},
			stop: false,
		},
		{
			name: "plain unsupported parameter stops",
			err:  errors.New("unsupported parameter temperature"),
			stop: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stop, reason := router.IsNonRetryable(tc.err)
			if stop != tc.stop || reason != tc.reason {
				t.Fatalf("IsNonRetryable = (%v, %q), want (%v, %q)",
					stop, reason, tc.stop, tc.reason)
			}
		})
	}
}

func TestProtocolErrorClassification(t *testing.T) {
	err := &protocol.Error{
		Category: protocol.ErrorCategoryRateLimit,
		Message:  "slow down",
	}
	if stop, _ := router.IsNonRetryable(err); stop {
		t.Fatal("protocol rate limit error should allow fallback")
	}
	err = &protocol.Error{
		Category: protocol.ErrorCategoryContextLength,
		Message:  "context length exceeded",
	}
	if stop, _ := router.IsNonRetryable(err); !stop {
		t.Fatal("protocol context length error should stop fallback")
	}
}
