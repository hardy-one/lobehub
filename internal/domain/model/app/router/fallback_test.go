package router_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app/router"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func twoOptionRouter(options ...router.Option) router.Router {
	if len(options) == 0 {
		options = []router.Option{
			{ID: "channel-a", Provider: "openai", APIKey: "key-a"},
			{ID: "channel-b", Provider: "openai", APIKey: "key-b"},
		}
	}
	return router.Router{
		ID:       "router-1",
		Provider: "openai",
		Models:   []string{"model-x"},
		Options:  options,
	}
}

func TestFallbackAcrossOptions(t *testing.T) {
	t.Run("first failure falls back to second success", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				return upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit exceeded")
			}
			if err := emit(protocol.Usage{
				PromptTokens:     10,
				CompletionTokens: 5,
				TotalTokens:      15,
			}); err != nil {
				return err
			}
			return emitText(emit, "recovered")
		}}
		runtime := mustRuntime(t, router.Options{
			ID:      "runtime-1",
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
		})
		sink := &eventSink{}
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), sink.emit)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if result.Serving == nil || result.Serving.ChannelID != "channel-b" {
			t.Fatalf("serving = %#v", result.Serving)
		}
		if len(result.Attempts) != 2 {
			t.Fatalf("attempts = %d, want 2", len(result.Attempts))
		}
		first, second := result.Attempts[0], result.Attempts[1]
		if first.Outcome != router.OutcomeFailed || first.Success || first.ChannelID != "channel-a" {
			t.Fatalf("first attempt = %#v", first)
		}
		if first.ErrorKind != string(app.ErrorKindUpstreamHTTP) ||
			first.ErrorType != providers.ErrorRateLimitExceeded ||
			first.StatusCode != 429 {
			t.Fatalf("first error details = %#v", first)
		}
		if second.Outcome != router.OutcomeCompleted || !second.Success ||
			second.ChannelID != "channel-b" {
			t.Fatalf("second attempt = %#v", second)
		}
		if first.RequestID == "" || first.RequestID != second.RequestID {
			t.Fatalf("request ids = %q / %q", first.RequestID, second.RequestID)
		}
		if first.AttemptID == second.AttemptID {
			t.Fatalf("attempt ids must differ: %q", first.AttemptID)
		}
		if first.RuntimeID != "runtime-1" || first.RouterID != "router-1" ||
			first.OptionIndex != 0 || second.OptionIndex != 1 {
			t.Fatalf("attempt identity = %#v / %#v", first, second)
		}
		if result.TotalUsage.TotalTokens != 15 ||
			result.ServingUsage == nil || result.ServingUsage.TotalTokens != 15 {
			t.Fatalf("usage = %#v serving=%#v", result.TotalUsage, result.ServingUsage)
		}
		events := sink.snapshot()
		if len(events) != 3 {
			t.Fatalf("events = %#v", events)
		}
		if _, ok := events[0].(protocol.Usage); !ok {
			t.Fatalf("event 0 = %#v, want Usage", events[0])
		}
		if delta, ok := events[1].(protocol.TextDelta); !ok || delta.Text != "recovered" {
			t.Fatalf("event 1 = %#v", events[1])
		}
		if done, ok := events[2].(protocol.Done); !ok || done.FinishReason != "stop" {
			t.Fatalf("event 2 = %#v", events[2])
		}
	})

	t.Run("multi-hop fallback preserves order", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			switch call {
			case 1:
				return &app.Error{
					Kind:       app.ErrorKindUpstreamHTTP,
					StatusCode: 500,
					ErrorType:  providers.ErrorProviderBiz,
					Message:    "server error",
				}
			case 2:
				return &app.Error{
					Kind:      app.ErrorKindUpstreamNetwork,
					ErrorType: providers.ErrorProviderNetwork,
					Message:   "connection reset",
				}
			default:
				return emitText(emit, "third")
			}
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter(
				router.Option{ID: "a", Provider: "openai"},
				router.Option{ID: "b", Provider: "openai"},
				router.Option{ID: "c", Provider: "openai"},
			)},
		})
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"a", "b", "c"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if len(result.Attempts) != 3 ||
			result.Attempts[0].Outcome != router.OutcomeFailed ||
			result.Attempts[1].Outcome != router.OutcomeFailed ||
			result.Attempts[2].Outcome != router.OutcomeCompleted {
			t.Fatalf("outcomes = %#v", result.Attempts)
		}
	})
}

func TestNonRetryableStopsFallback(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantReason string
	}{
		{
			name: "context window exceeded error type",
			err: &app.Error{
				Kind:       app.ErrorKindUpstreamHTTP,
				StatusCode: 400,
				ErrorType:  providers.ErrorContextWindowExceeded,
				Message:    "too many input tokens",
			},
		},
		{
			name: "request payload context length message",
			err: &app.Error{
				Kind:       app.ErrorKindUpstreamHTTP,
				StatusCode: 400,
				ErrorType:  providers.ErrorProviderBiz,
				Message:    "This model maximum input length is 128000 tokens. Please reduce your input.",
			},
		},
		{
			name: "invalid response format schema",
			err: &app.Error{
				Kind:      app.ErrorKindUpstreamHTTP,
				ErrorType: providers.ErrorProviderBiz,
				Message:   "Invalid schema for response_format 'json_schema': schema must be a JSON Schema.",
			},
		},
		{
			name: "image decoding failure",
			err: &app.Error{
				Kind:       app.ErrorKindUpstreamHTTP,
				StatusCode: 400,
				ErrorType:  providers.ErrorProviderBiz,
				Message:    "Failed to decode image data. Please make sure the image is valid.",
			},
			wantReason: "imageDecode",
		},
		{
			name: "content filter category",
			err: &app.Error{
				Kind:       app.ErrorKindUpstreamHTTP,
				StatusCode: 400,
				Category:   protocol.ErrorCategoryContentFilter,
				ErrorType:  providers.ErrorProviderBiz,
				Message:    "blocked by policy",
			},
		},
		{
			name: "invalid request input",
			err: &app.Error{
				Kind:       app.ErrorKindUpstreamHTTP,
				StatusCode: 400,
				ErrorType:  providers.ErrorProviderBiz,
				Message:    "unsupported parameter temperature",
			},
		},
		{
			name: "unsupported protocol configuration",
			err: &app.Error{
				Kind:    app.ErrorKindUnsupportedProtocol,
				Message: "protocol not supported",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, _ protocol.EmitFunc) error {
				calls++
				return tc.err
			}}
			runtime := mustRuntime(t, router.Options{
				Invoker: invoker,
				Routers: []router.Router{twoOptionRouter()},
			})
			result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
			if calls != 1 {
				t.Fatalf("calls = %d, want 1", calls)
			}
			if err != tc.err {
				t.Fatalf("error = %#v, want original %#v", err, tc.err)
			}
			if result == nil || len(result.Attempts) != 1 {
				t.Fatalf("result = %#v", result)
			}
			attempt := result.Attempts[0]
			if !attempt.NonRetryable || attempt.NonRetryableReason != tc.wantReason {
				t.Fatalf("nonRetryable = %v reason=%q", attempt.NonRetryable, attempt.NonRetryableReason)
			}
		})
	}

	t.Run("fallback status overrides terminal image phrase", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				return &app.Error{
					Kind:       app.ErrorKindUpstreamHTTP,
					StatusCode: 429,
					ErrorType:  providers.ErrorProviderBiz,
					Message:    "Unable to process input image",
				}
			}
			return emitText(emit, "ok")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
		})
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if result.Attempts[0].NonRetryable || result.Attempts[0].NonRetryableReason != "" {
			t.Fatalf("first attempt = %#v", result.Attempts[0])
		}
	})

	t.Run("channel-specific auth error still falls back", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				return &app.Error{
					Kind:       app.ErrorKindUpstreamHTTP,
					StatusCode: 400,
					ErrorType:  providers.ErrorInvalidAPIKey,
					Message:    "Unauthorized: invalid API key",
				}
			}
			return emitText(emit, "ok")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
		})
		if _, err := runtime.Chat(context.Background(), textRequest("model-x"), nil); err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
			t.Fatalf("attempted = %v", seen)
		}
	})
}

func TestShouldStopFallback(t *testing.T) {
	t.Run("stops immediately when callback returns true", func(t *testing.T) {
		firstErr := upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit")
		calls := 0
		var got router.StopFallbackRequest
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(_ int, _ appInvokeInput, _ protocol.EmitFunc) error {
				calls++
				return firstErr
			}},
			Routers: []router.Router{twoOptionRouter()},
			ShouldStopFallback: func(
				_ context.Context,
				req router.StopFallbackRequest,
			) (bool, error) {
				got = req
				return true, nil
			},
		})
		request := textRequest("model-x")
		request.Metadata = map[string]any{"traceId": "trace-stop"}
		_, err := runtime.Chat(context.Background(), request, nil)
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
		if err != firstErr {
			t.Fatalf("error = %#v, want original", err)
		}
		if got.Model != "model-x" || got.OptionIndex != 0 ||
			got.Error != firstErr || got.Metadata["traceId"] != "trace-stop" {
			t.Fatalf("stop request = %#v", got)
		}
	})

	t.Run("callback failure continues fallback", func(t *testing.T) {
		seen := []string{}
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
				seen = append(seen, attemptChannel(input))
				if call == 1 {
					return upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit")
				}
				return emitText(emit, "ok")
			}},
			Routers: []router.Router{twoOptionRouter()},
			ShouldStopFallback: func(context.Context, router.StopFallbackRequest) (bool, error) {
				return false, errors.New("policy store down")
			},
		})
		if _, err := runtime.Chat(context.Background(), textRequest("model-x"), nil); err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
			t.Fatalf("attempted = %v", seen)
		}
	})
}

func TestAllAttemptsFailedTypedError(t *testing.T) {
	firstErr := upstreamHTTP(429, providers.ErrorRateLimitExceeded, "first limit")
	secondErr := upstreamHTTP(503, providers.ErrorProviderBiz, "second capacity")
	calls := 0
	runtime := mustRuntime(t, router.Options{
		Invoker: &scriptedInvoker{fn: func(_ int, _ appInvokeInput, _ protocol.EmitFunc) error {
			calls++
			if calls == 1 {
				return firstErr
			}
			return secondErr
		}},
		Routers: []router.Router{twoOptionRouter()},
	})
	result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
	if !router.IsKind(err, router.ErrorKindAllAttemptsFailed) {
		t.Fatalf("error = %v, want all_attempts_failed", err)
	}
	if !errors.Is(err, secondErr) {
		t.Fatalf("error does not wrap the last attempt error: %v", err)
	}
	typed, _ := router.AsError(err)
	if typed == nil || len(typed.Attempts) != 2 || result == nil || len(result.Attempts) != 2 {
		t.Fatalf("typed=%#v result=%#v", typed, result)
	}
	if result.Serving != nil {
		t.Fatalf("serving must be nil: %#v", result.Serving)
	}
}

func TestSameOptionRetry(t *testing.T) {
	t.Run("replays empty attempt on same option then succeeds", func(t *testing.T) {
		seen := []string{}
		var retryContexts []router.RetryContext
		var discarded []router.AttemptRecord
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				if err := emit(protocol.Usage{
					PromptTokens: 100,
					TotalTokens:  100,
				}); err != nil {
					return err
				}
				return emitEmpty(emit, nil)
			}
			if err := emit(protocol.Usage{
				PromptTokens:     2,
				CompletionTokens: 3,
				TotalTokens:      5,
			}); err != nil {
				return err
			}
			return emitText(emit, "answer")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				return true, nil
			},
			ShouldRetryChatAttempt: func(
				_ context.Context,
				record router.AttemptRecord,
				retry router.RetryContext,
			) (bool, error) {
				retryContexts = append(retryContexts, retry)
				return record.Outcome == router.OutcomeEmpty && retry.RetryCount < 1, nil
			},
			OnAttemptDiscarded: func(_ context.Context, record router.AttemptRecord) error {
				discarded = append(discarded, record)
				return nil
			},
		})
		sink := &eventSink{}
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), sink.emit)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-a"}) {
			t.Fatalf("attempted = %v, want same option twice", seen)
		}
		if len(retryContexts) != 1 || retryContexts[0].RetryCount != 0 ||
			retryContexts[0].Elapsed < 0 {
			t.Fatalf("retry contexts = %#v", retryContexts)
		}
		if len(discarded) != 1 {
			t.Fatalf("discarded = %#v", discarded)
		}
		if discarded[0].Outcome != router.OutcomeEmpty || discarded[0].ChannelID != "channel-a" ||
			discarded[0].Usage == nil || discarded[0].Usage.TotalTokens != 100 {
			t.Fatalf("discarded record = %#v", discarded[0])
		}
		if len(result.Attempts) != 2 || !result.Attempts[0].Discarded ||
			result.Attempts[0].DiscardedReason != "retry" ||
			result.Attempts[1].Outcome != router.OutcomeCompleted {
			t.Fatalf("attempts = %#v", result.Attempts)
		}
		if result.TotalUsage.TotalTokens != 105 {
			t.Fatalf("total usage = %#v, want 105", result.TotalUsage)
		}
		events := sink.snapshot()
		if len(events) != 3 {
			t.Fatalf("events = %#v, want usage, text, done only from winning attempt", events)
		}
		if delta, ok := events[1].(protocol.TextDelta); !ok || delta.Text != "answer" {
			t.Fatalf("event 1 = %#v", events[1])
		}
	})

	t.Run("stops after callback retry budget and commits empty", func(t *testing.T) {
		seen := []string{}
		retryCounts := []int{}
		var discarded []router.AttemptRecord
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			return emitEmpty(emit, usageRecord(10, 0, 10, 0, 0, 0))
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(_ context.Context, record router.AttemptRecord) (bool, error) {
				return record.Usage == nil, nil
			},
			ShouldRetryChatAttempt: func(
				_ context.Context,
				_ router.AttemptRecord,
				retry router.RetryContext,
			) (bool, error) {
				retryCounts = append(retryCounts, retry.RetryCount)
				return retry.RetryCount < 2, nil
			},
			OnAttemptDiscarded: func(_ context.Context, record router.AttemptRecord) error {
				discarded = append(discarded, record)
				return nil
			},
		})
		sink := &eventSink{}
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), sink.emit)
		if !router.IsKind(err, router.ErrorKindEmptyCompletion) {
			t.Fatalf("error = %v, want empty_completion", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-a", "channel-a"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if !reflect.DeepEqual(retryCounts, []int{0, 1, 2}) {
			t.Fatalf("retry counts = %v", retryCounts)
		}
		if len(discarded) != 2 {
			t.Fatalf("discarded count = %d", len(discarded))
		}
		if result == nil || len(result.Attempts) != 3 || result.TotalUsage.TotalTokens != 30 {
			t.Fatalf("result = %#v", result)
		}
		if typed, _ := router.AsError(err); typed == nil || len(typed.Attempts) != 3 {
			t.Fatalf("typed error attempts = %#v", typed)
		}
		if len(sink.snapshot()) != 0 {
			t.Fatalf("terminal empty must not emit events: %#v", sink.snapshot())
		}
	})

	t.Run("does not retry after visible output", func(t *testing.T) {
		retryCalled := false
		fallbackCalled := false
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			if err := emit(protocol.TextDelta{Text: "partial"}); err != nil {
				return err
			}
			return upstreamStream("disconnected")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				fallbackCalled = true
				return true, nil
			},
			ShouldRetryChatAttempt: func(
				context.Context,
				router.AttemptRecord,
				router.RetryContext,
			) (bool, error) {
				retryCalled = true
				return true, nil
			},
		})
		sink := &eventSink{}
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), sink.emit)
		if err == nil {
			t.Fatal("expected stream error")
		}
		var appErr *app.Error
		if !errors.As(err, &appErr) || appErr.Kind != app.ErrorKindUpstreamStream {
			t.Fatalf("error = %#v, want upstream_stream app error", err)
		}
		if retryCalled || fallbackCalled {
			t.Fatalf("retryCalled=%v fallbackCalled=%v", retryCalled, fallbackCalled)
		}
		if len(result.Attempts) != 1 || result.Attempts[0].Outcome != router.OutcomeInterrupted ||
			!result.Attempts[0].Committed {
			t.Fatalf("attempts = %#v", result.Attempts)
		}
		events := sink.snapshot()
		if len(events) != 1 {
			t.Fatalf("events = %#v", events)
		}
	})

	t.Run("interrupted before visible output retries same option", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				if err := emit(protocol.Usage{PromptTokens: 4, TotalTokens: 4}); err != nil {
					return err
				}
				return upstreamStream("connection dropped")
			}
			return emitText(emit, "recovered")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				return true, nil
			},
			ShouldRetryChatAttempt: func(
				_ context.Context,
				record router.AttemptRecord,
				_ router.RetryContext,
			) (bool, error) {
				return record.Outcome == router.OutcomeInterrupted, nil
			},
		})
		sink := &eventSink{}
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), sink.emit)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-a"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if len(result.Attempts) != 2 ||
			result.Attempts[0].Outcome != router.OutcomeInterrupted ||
			result.Attempts[1].Outcome != router.OutcomeCompleted {
			t.Fatalf("attempts = %#v", result.Attempts)
		}
		events := sink.snapshot()
		if len(events) != 2 {
			t.Fatalf("events = %#v, discarded attempt leaked events", events)
		}
	})

	t.Run("pinned route allows same-option retry but not cross-option fallback", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				return emitEmpty(emit, nil)
			}
			return emitText(emit, "ok")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				return true, nil
			},
			ShouldRetryChatAttempt: func(
				_ context.Context,
				_ router.AttemptRecord,
				retry router.RetryContext,
			) (bool, error) {
				return retry.RetryCount == 0, nil
			},
		})
		request := textRequest("model-x")
		request.PinnedRoute = &router.PinnedRoute{RouterID: "router-1", ChannelID: "channel-a"}
		result, err := runtime.Chat(context.Background(), request, nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-a"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if result.Serving.ChannelID != "channel-a" {
			t.Fatalf("serving = %q", result.Serving.ChannelID)
		}
	})
}

func TestStreamFallbackBoundaries(t *testing.T) {
	t.Run("empty first route falls back to second", func(t *testing.T) {
		seen := []string{}
		var discarded []router.AttemptRecord
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				return emitEmpty(emit, usageRecord(7, 0, 7, 0, 0, 0))
			}
			return emitText(emit, "recovered")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(
				_ context.Context,
				record router.AttemptRecord,
			) (bool, error) {
				return record.Outcome == router.OutcomeEmpty, nil
			},
			OnAttemptDiscarded: func(_ context.Context, record router.AttemptRecord) error {
				discarded = append(discarded, record)
				return nil
			},
		})
		sink := &eventSink{}
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), sink.emit)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if len(discarded) != 1 || discarded[0].DiscardedReason != "fallback" ||
			discarded[0].Usage == nil || discarded[0].Usage.TotalTokens != 7 {
			t.Fatalf("discarded = %#v", discarded)
		}
		events := sink.snapshot()
		if len(events) != 2 {
			t.Fatalf("events = %#v, want only second attempt output", events)
		}
		if delta, ok := events[0].(protocol.TextDelta); !ok || delta.Text != "recovered" {
			t.Fatalf("event 0 = %#v", events[0])
		}
		if result.TotalUsage.TotalTokens != 7 || result.ServingUsage != nil {
			t.Fatalf("usage total=%#v serving=%#v", result.TotalUsage, result.ServingUsage)
		}
	})

	t.Run("interrupted before output falls back to second route", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				if err := emit(protocol.Usage{PromptTokens: 3, TotalTokens: 3}); err != nil {
					return err
				}
				return upstreamStream("disconnected before output")
			}
			return emitText(emit, "recovered")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				return true, nil
			},
		})
		sink := &eventSink{}
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), sink.emit)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if len(result.Attempts) != 2 ||
			result.Attempts[0].Outcome != router.OutcomeInterrupted ||
			result.Attempts[1].Outcome != router.OutcomeCompleted {
			t.Fatalf("attempts = %#v", result.Attempts)
		}
		if events := sink.snapshot(); len(events) != 2 {
			t.Fatalf("events = %#v, discarded attempt leaked events", events)
		}
	})

	t.Run("reasoning output commits unless held", func(t *testing.T) {
		t.Run("default reasoning commits and blocks fallback", func(t *testing.T) {
			fallbackCalled := false
			invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
				if err := emit(protocol.ReasoningDelta{Text: "thinking"}); err != nil {
					return err
				}
				return upstreamStream("disconnected")
			}}
			runtime := mustRuntime(t, router.Options{
				Invoker: invoker,
				Routers: []router.Router{twoOptionRouter()},
				ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
					fallbackCalled = true
					return true, nil
				},
			})
			sink := &eventSink{}
			result, err := runtime.Chat(context.Background(), textRequest("model-x"), sink.emit)
			if err == nil {
				t.Fatal("expected stream error")
			}
			if fallbackCalled {
				t.Fatal("fallback must not run after committed reasoning")
			}
			if len(result.Attempts) != 1 || !result.Attempts[0].Committed {
				t.Fatalf("attempts = %#v", result.Attempts)
			}
			if events := sink.snapshot(); len(events) != 1 {
				t.Fatalf("events = %#v", events)
			}
		})

		t.Run("held reasoning does not commit and can fall back", func(t *testing.T) {
			seen := []string{}
			invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
				seen = append(seen, attemptChannel(input))
				if call == 1 {
					if err := emit(protocol.ReasoningDelta{Text: "provisional thinking"}); err != nil {
						return err
					}
					return upstreamStream("disconnected")
				}
				return emitText(emit, "final answer")
			}}
			runtime := mustRuntime(t, router.Options{
				Invoker: invoker,
				Routers: []router.Router{twoOptionRouter()},
				IsImageOutputModel: func(_ context.Context, modelID string) (bool, error) {
					return modelID == "image-model", nil
				},
				ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
					return true, nil
				},
			})
			sink := &eventSink{}
			result, err := runtime.Chat(context.Background(), textRequest("image-model"), sink.emit)
			if err != nil {
				t.Fatalf("chat: %v", err)
			}
			if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
				t.Fatalf("attempted = %v", seen)
			}
			events := sink.snapshot()
			if len(events) != 2 {
				t.Fatalf("events = %#v", events)
			}
			for _, event := range events {
				if delta, ok := event.(protocol.ReasoningDelta); ok && delta.Text == "provisional thinking" {
					t.Fatal("held reasoning from discarded attempt leaked")
				}
			}
			if result.Serving.ChannelID != "channel-b" {
				t.Fatalf("serving = %q", result.Serving.ChannelID)
			}
		})
	})

	t.Run("tool call output commits", func(t *testing.T) {
		fallbackCalled := false
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			if err := emit(protocol.ToolCallDelta{
				Index:     0,
				ID:        "tool-1",
				Name:      "lookup",
				Arguments: "{}",
			}); err != nil {
				return err
			}
			return upstreamStream("disconnected")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				fallbackCalled = true
				return true, nil
			},
		})
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
		if err == nil {
			t.Fatal("expected stream error")
		}
		if fallbackCalled || len(result.Attempts) != 1 || !result.Attempts[0].Committed {
			t.Fatalf("fallback=%v attempts=%#v", fallbackCalled, result.Attempts)
		}
	})

	t.Run("stream fallback disabled keeps terminal empty and interrupted local", func(t *testing.T) {
		t.Run("empty", func(t *testing.T) {
			calls := 0
			invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
				calls++
				return emitEmpty(emit, usageRecord(5, 0, 5, 0, 0, 0))
			}}
			runtime := mustRuntime(t, router.Options{
				Invoker: invoker,
				Routers: []router.Router{twoOptionRouter()},
			})
			result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
			if !router.IsKind(err, router.ErrorKindEmptyCompletion) {
				t.Fatalf("error = %v, want empty_completion", err)
			}
			if calls != 1 || len(result.Attempts) != 1 ||
				result.Attempts[0].Outcome != router.OutcomeEmpty {
				t.Fatalf("calls=%d attempts=%#v", calls, result.Attempts)
			}
			if result.TotalUsage.TotalTokens != 5 {
				t.Fatalf("usage = %#v", result.TotalUsage)
			}
		})

		t.Run("interrupted", func(t *testing.T) {
			calls := 0
			streamErr := upstreamStream("disconnected")
			invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, _ protocol.EmitFunc) error {
				calls++
				return streamErr
			}}
			runtime := mustRuntime(t, router.Options{
				Invoker: invoker,
				Routers: []router.Router{twoOptionRouter()},
			})
			result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
			if err != streamErr {
				t.Fatalf("error = %#v, want original stream error", err)
			}
			if calls != 1 || len(result.Attempts) != 1 ||
				result.Attempts[0].Outcome != router.OutcomeInterrupted {
				t.Fatalf("calls=%d attempts=%#v", calls, result.Attempts)
			}
		})

		t.Run("pre-response error still falls back", func(t *testing.T) {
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
			})
			if _, err := runtime.Chat(context.Background(), textRequest("model-x"), nil); err != nil {
				t.Fatalf("chat: %v", err)
			}
			if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
				t.Fatalf("attempted = %v", seen)
			}
		})
	})

	t.Run("fallback and retry callback errors fall through safely", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(call int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if call == 1 {
				return emitEmpty(emit, nil)
			}
			return emitText(emit, "ok")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldRetryChatAttempt: func(
				context.Context,
				router.AttemptRecord,
				router.RetryContext,
			) (bool, error) {
				return false, errors.New("retry policy down")
			},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				return true, nil
			},
		})
		if _, err := runtime.Chat(context.Background(), textRequest("model-x"), nil); err != nil {
			t.Fatalf("chat: %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a", "channel-b"}) {
			t.Fatalf("attempted = %v", seen)
		}
	})

	t.Run("shouldFallback error stops terminal empty", func(t *testing.T) {
		calls := 0
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			calls++
			return emitEmpty(emit, nil)
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				return false, errors.New("fallback policy down")
			},
		})
		_, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
		if !router.IsKind(err, router.ErrorKindEmptyCompletion) {
			t.Fatalf("error = %v, want empty_completion", err)
		}
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	})

	t.Run("non-streaming empty body completes and flushes buffered events", func(t *testing.T) {
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			if err := emit(protocol.Usage{PromptTokens: 1, TotalTokens: 1}); err != nil {
				return err
			}
			return emit(protocol.Done{FinishReason: "stop"})
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				t.Fatal("stream fallback callback must not run for non-streaming completion")
				return false, nil
			},
		})
		request := textRequest("model-x")
		request.Stream = boolPtr(false)
		sink := &eventSink{}
		result, err := runtime.Chat(context.Background(), request, sink.emit)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving == nil || result.Serving.Outcome != router.OutcomeCompleted ||
			result.Serving.Streaming {
			t.Fatalf("serving = %#v", result.Serving)
		}
		if events := sink.snapshot(); len(events) != 2 {
			t.Fatalf("events = %#v", events)
		}
	})

	t.Run("terminal empty with all options exhausted returns typed empty with attempts", func(t *testing.T) {
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			return emitEmpty(emit, nil)
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				return true, nil
			},
		})
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
		if !router.IsKind(err, router.ErrorKindEmptyCompletion) {
			t.Fatalf("error = %v, want empty_completion", err)
		}
		typed, _ := router.AsError(err)
		if typed == nil || len(typed.Attempts) != 2 || len(result.Attempts) != 2 {
			t.Fatalf("typed = %#v result = %#v", typed, result)
		}
	})

	t.Run("refusal finish reason returns model refusal error", func(t *testing.T) {
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			return emit(protocol.Done{FinishReason: "refusal"})
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
		})
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
		if !router.IsKind(err, router.ErrorKindModelRefusal) {
			t.Fatalf("error = %v, want model_refusal", err)
		}
		if result.Attempts[0].Outcome != router.OutcomeEmpty ||
			result.Attempts[0].FinishReason != "refusal" {
			t.Fatalf("attempt = %#v", result.Attempts[0])
		}
	})
}

func TestCancellationAndTimeout(t *testing.T) {
	t.Run("already canceled context does not start an attempt", func(t *testing.T) {
		invoker := &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
			t.Fatal("invoker must not run")
			return nil
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				t.Fatal("fallback must not be consulted")
				return false, nil
			},
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		result, err := runtime.Chat(ctx, textRequest("model-x"), nil)
		if !router.IsKind(err, router.ErrorKindCanceled) || !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want typed canceled", err)
		}
		if len(result.Attempts) != 0 || invoker.count() != 0 {
			t.Fatalf("attempts = %d calls = %d", len(result.Attempts), invoker.count())
		}
	})

	t.Run("cancellation during attempt stops fallback", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var attempts []router.AttemptRecord
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			cancel()
			return &app.Error{Kind: app.ErrorKindCanceled, Message: "request canceled", Err: context.Canceled}
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				t.Fatal("fallback must not be consulted after cancellation")
				return false, nil
			},
			ShouldRetryChatAttempt: func(
				context.Context,
				router.AttemptRecord,
				router.RetryContext,
			) (bool, error) {
				t.Fatal("retry must not be consulted after cancellation")
				return false, nil
			},
			OnAttempt: func(_ context.Context, record router.AttemptRecord) error {
				attempts = append(attempts, record)
				return nil
			},
		})
		result, err := runtime.Chat(ctx, textRequest("model-x"), nil)
		if !router.IsKind(err, router.ErrorKindCanceled) || !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want typed canceled", err)
		}
		if !reflect.DeepEqual(seen, []string{"channel-a"}) {
			t.Fatalf("attempted = %v", seen)
		}
		if len(result.Attempts) != 1 || result.Attempts[0].Outcome != router.OutcomeCancelled {
			t.Fatalf("attempts = %#v", result.Attempts)
		}
		if len(attempts) != 1 || attempts[0].Outcome != router.OutcomeCancelled {
			t.Fatalf("onAttempt = %#v", attempts)
		}
	})

	t.Run("deadline exceeded returns typed canceled", func(t *testing.T) {
		invoker := &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
			return context.DeadlineExceeded
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
		})
		result, err := runtime.Chat(context.Background(), textRequest("model-x"), nil)
		if !router.IsKind(err, router.ErrorKindCanceled) ||
			!errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want typed deadline canceled", err)
		}
		if !stringsContains(err.Error(), "deadline exceeded") {
			t.Fatalf("error text = %q", err.Error())
		}
		if len(result.Attempts) != 1 || result.Attempts[0].Outcome != router.OutcomeCancelled ||
			result.Attempts[0].ErrorKind != string(router.ErrorKindCanceled) {
			t.Fatalf("attempts = %#v", result.Attempts)
		}
	})

	t.Run("cancellation after partial output keeps emitted data", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			if err := emit(protocol.TextDelta{Text: "partial"}); err != nil {
				return err
			}
			cancel()
			return context.Canceled
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
			ShouldFallbackChatAttempt: func(context.Context, router.AttemptRecord) (bool, error) {
				t.Fatal("fallback must not be consulted")
				return false, nil
			},
		})
		sink := &eventSink{}
		result, err := runtime.Chat(ctx, textRequest("model-x"), sink.emit)
		if !router.IsKind(err, router.ErrorKindCanceled) || !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want canceled", err)
		}
		if len(result.Attempts) != 1 || result.Attempts[0].Outcome != router.OutcomeCancelled ||
			!result.Attempts[0].Committed {
			t.Fatalf("attempts = %#v", result.Attempts)
		}
		if events := sink.snapshot(); len(events) != 1 {
			t.Fatalf("events = %#v", events)
		}
	})

	t.Run("slow upstream canceled by context deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
		defer cancel()
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, _ protocol.EmitFunc) error {
			<-ctx.Done()
			return ctx.Err()
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{twoOptionRouter()},
		})
		_, err := runtime.Chat(ctx, textRequest("model-x"), nil)
		if !router.IsKind(err, router.ErrorKindCanceled) ||
			!errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want canceled deadline", err)
		}
	})
}
