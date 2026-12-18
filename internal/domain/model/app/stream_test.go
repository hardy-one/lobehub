package app_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func TestEndToEndStreamsOpenAIChatAndAnthropic(t *testing.T) {
	cases := []struct {
		name          string
		provider      string
		model         string
		stream        string
		wantPath      string
		wantAuthName  string
		wantAuthValue string
		wantEvents    []protocol.Event
		wantUsage     model.TokenUsage
	}{
		{
			name:          "openai_chat",
			provider:      "chat",
			model:         "m-chat",
			stream:        openAIChatSuccessStream,
			wantPath:      "/chat/completions",
			wantAuthName:  "Authorization",
			wantAuthValue: "Bearer " + testAPIKey,
			wantEvents: []protocol.Event{
				protocol.ReasoningDelta{Text: "think "},
				protocol.TextDelta{Text: "Hel"},
				protocol.TextDelta{Text: "lo"},
				protocol.Done{FinishReason: "stop"},
				protocol.Usage{
					PromptTokens:     12,
					CompletionTokens: 8,
					TotalTokens:      20,
					CachedTokens:     4,
					ReasoningTokens:  2,
				},
			},
			wantUsage: model.TokenUsage{
				PromptTokens:     12,
				CompletionTokens: 8,
				TotalTokens:      20,
				CachedTokens:     4,
				ReasoningTokens:  2,
			},
		},
		{
			name:          "anthropic",
			provider:      "claude",
			model:         "claude-sonnet-4-5",
			stream:        anthropicSuccessStream,
			wantPath:      "/v1/messages",
			wantAuthName:  "x-api-key",
			wantAuthValue: testAPIKey,
			wantEvents: []protocol.Event{
				protocol.TextDelta{Text: "Hi"},
				protocol.Usage{
					PromptTokens:     35,
					CompletionTokens: 5,
					TotalTokens:      40,
					CachedTokens:     20,
					CacheWriteTokens: 5,
				},
				protocol.Done{FinishReason: "stop"},
			},
			wantUsage: model.TokenUsage{
				PromptTokens:     35,
				CompletionTokens: 5,
				TotalTokens:      40,
				CachedTokens:     20,
				CacheWriteTokens: 5,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				gotPath string
				gotAuth string
				gotCT   string
			)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotAuth = r.Header.Get(tc.wantAuthName)
				gotCT = r.Header.Get("Content-Type")
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.stream)
			}))
			t.Cleanup(server.Close)

			usage := &recordingUsageRecorder{}
			invoker, err := app.New(app.Options{
				Registry:      engineRegistry(t),
				HTTPClient:    server.Client(),
				SSRFClient:    allowLoopbackSSRF(t),
				UsageRecorder: usage,
				Logger:        discardLogger(),
			})
			if err != nil {
				t.Fatalf("new invoker: %v", err)
			}

			var events []protocol.Event
			err = invoker.Invoke(context.Background(), app.InvokeInput{
				Provider: tc.provider,
				Model:    tc.model,
				Credentials: model.Credential{
					APIKey:  testAPIKey,
					BaseURL: server.URL,
				},
				Request: protocol.Request{
					Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hello"}},
					Stream:   true,
				},
			}, func(event protocol.Event) error {
				events = append(events, event)
				return nil
			})
			if err != nil {
				t.Fatalf("invoke: %v", err)
			}

			if !reflect.DeepEqual(events, tc.wantEvents) {
				t.Fatalf("events = %#v, want %#v", events, tc.wantEvents)
			}
			if gotPath != tc.wantPath {
				t.Fatalf("request path = %q, want %q", gotPath, tc.wantPath)
			}
			if gotAuth != tc.wantAuthValue {
				t.Fatalf("%s header = %q, want %q", tc.wantAuthName, gotAuth, tc.wantAuthValue)
			}
			if gotCT != "application/json" {
				t.Fatalf("Content-Type = %q, want application/json", gotCT)
			}

			records := waitForRecords(t, invoker, usage)
			if len(records) != 1 {
				t.Fatalf("usage records = %d, want 1", len(records))
			}
			record := records[0]
			if record.Outcome != model.UsageOutcomeSuccess {
				t.Fatalf("outcome = %q, want success", record.Outcome)
			}
			if record.Usage == nil || !reflect.DeepEqual(*record.Usage, tc.wantUsage) {
				t.Fatalf("usage = %#v, want %#v", record.Usage, tc.wantUsage)
			}
		})
	}
}

func TestHTTPErrorMappingHitAndMiss(t *testing.T) {
	registry := newRegistry(t, map[string]string{
		"mapped": manifestTOML(
			"mapped",
			"openai_chat",
			strings.Join([]string{
				`default_base_url = "https://mapped.example.test/v1"`,
				`auth_scheme = "bearer"`,
				`[[error_mapping]]`,
				`http_status = 401`,
				`error_type = "invalid_api_key"`,
				`[[error_mapping]]`,
				`http_status = 429`,
				`code = "rate_limit_exceeded"`,
				`error_type = "provider_biz_error"`,
				`[[error_mapping]]`,
				`message_contains = "location is not supported"`,
				`error_type = "location_not_supported"`,
			}, "\n"),
		),
	})

	cases := []struct {
		name           string
		status         int
		body           string
		wantErrorType  providers.ErrorType
		wantCategory   protocol.ErrorCategory
		wantCode       string
		wantUpType     string
		wantMessage    string
		wantBodySubstr string
	}{
		{
			name:           "http_status rule hit",
			status:         http.StatusUnauthorized,
			body:           `{"error":{"message":"bad key","type":"auth_error","code":"upstream_401"}}`,
			wantErrorType:  providers.ErrorInvalidAPIKey,
			wantCategory:   protocol.ErrorCategoryAuthentication,
			wantCode:       "upstream_401",
			wantUpType:     "auth_error",
			wantMessage:    "bad key",
			wantBodySubstr: "upstream_401",
		},
		{
			name:           "code rule hit overrides default category mapping",
			status:         http.StatusTooManyRequests,
			body:           `{"error":{"message":"slow down","type":"rate_limit_error","code":"rate_limit_exceeded"}}`,
			wantErrorType:  providers.ErrorProviderBiz,
			wantCategory:   protocol.ErrorCategoryRateLimit,
			wantCode:       "rate_limit_exceeded",
			wantUpType:     "rate_limit_error",
			wantMessage:    "slow down",
			wantBodySubstr: "rate_limit_error",
		},
		{
			name:           "message_contains rule hit",
			status:         http.StatusBadRequest,
			body:           `{"error":{"message":"Location is not supported in your region","type":"invalid_request_error"}}`,
			wantErrorType:  providers.ErrorLocationNotSupported,
			wantCategory:   protocol.ErrorCategoryInvalidRequest,
			wantUpType:     "invalid_request_error",
			wantMessage:    "Location is not supported in your region",
			wantBodySubstr: "Location is not supported",
		},
		{
			name:           "no rule match falls back to rate limit category",
			status:         http.StatusTooManyRequests,
			body:           `{"error":{"message":"slow down","type":"rate_limit_error","code":"something_else"}}`,
			wantErrorType:  providers.ErrorRateLimitExceeded,
			wantCategory:   protocol.ErrorCategoryRateLimit,
			wantCode:       "something_else",
			wantUpType:     "rate_limit_error",
			wantMessage:    "slow down",
			wantBodySubstr: "something_else",
		},
		{
			name:           "no rule match falls back to server category",
			status:         http.StatusServiceUnavailable,
			body:           `{"error":{"message":"upstream overloaded","type":"server_error","code":"weird"}}`,
			wantErrorType:  providers.ErrorProviderBiz,
			wantCategory:   protocol.ErrorCategoryServer,
			wantCode:       "weird",
			wantUpType:     "server_error",
			wantMessage:    "upstream overloaded",
			wantBodySubstr: "server_error",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, httpCalls := countingHTTPClient(func(*http.Request) (*http.Response, error) {
				return memoryResponse(tc.status, "application/json", tc.body), nil
			})
			usage := &recordingUsageRecorder{}
			invoker, err := app.New(app.Options{
				Registry:      registry,
				HTTPClient:    client,
				SSRFClient:    allowLoopbackSSRF(t),
				UsageRecorder: usage,
				Logger:        discardLogger(),
			})
			if err != nil {
				t.Fatalf("new invoker: %v", err)
			}

			input := app.InvokeInput{
				Provider:    "mapped",
				Model:       "m",
				Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9/v1"},
				Request: protocol.Request{
					Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				},
			}
			err = invoker.Invoke(context.Background(), input, collectTo(nil))
			typed := requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)
			if typed.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", typed.StatusCode, tc.status)
			}
			if typed.ErrorType != tc.wantErrorType {
				t.Fatalf("error type = %q, want %q", typed.ErrorType, tc.wantErrorType)
			}
			if typed.Category != tc.wantCategory {
				t.Fatalf("category = %q, want %q", typed.Category, tc.wantCategory)
			}
			if tc.wantCode != "" && typed.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", typed.Code, tc.wantCode)
			}
			if typed.UpstreamType != tc.wantUpType {
				t.Fatalf("upstream type = %q, want %q", typed.UpstreamType, tc.wantUpType)
			}
			if typed.Message != tc.wantMessage {
				t.Fatalf("message = %q, want %q", typed.Message, tc.wantMessage)
			}
			if !strings.Contains(string(typed.Body), tc.wantBodySubstr) {
				t.Fatalf("body = %q, want substring %q", typed.Body, tc.wantBodySubstr)
			}
			if httpCalls.Load() != 1 {
				t.Fatalf("HTTP calls = %d, want 1", httpCalls.Load())
			}

			records := waitForRecords(t, invoker, usage)
			if len(records) != 1 {
				t.Fatalf("usage records = %d, want 1", len(records))
			}
			if records[0].Outcome != model.UsageOutcomeError ||
				records[0].ErrorKind != string(app.ErrorKindUpstreamHTTP) ||
				records[0].ErrorType != string(tc.wantErrorType) ||
				records[0].StatusCode != tc.status ||
				records[0].Usage != nil {
				t.Fatalf("usage record = %#v", records[0])
			}
		})
	}
}

func TestInStreamErrorEvent(t *testing.T) {
	t.Run("openai_chat in-stream error", func(t *testing.T) {
		client, httpCalls := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return memoryResponse(http.StatusOK, "text/event-stream", openAIChatErrorStream), nil
		})
		usage := &recordingUsageRecorder{}
		invoker, err := app.New(app.Options{
			Registry:      engineRegistry(t),
			HTTPClient:    client,
			SSRFClient:    allowLoopbackSSRF(t),
			UsageRecorder: usage,
			Logger:        discardLogger(),
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}

		var events []protocol.Event
		input := app.InvokeInput{
			Provider:    "chat",
			Model:       "m-chat",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9/v1"},
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				Stream:   true,
			},
		}
		invokeErr := invoker.Invoke(context.Background(), input, collectTo(&events))
		typed := requireErrorKind(t, invokeErr, app.ErrorKindUpstreamStream)

		if len(events) != 1 {
			t.Fatalf("emitted %d events, want 1: %#v", len(events), events)
		}
		streamErr, ok := events[0].(protocol.Error)
		if !ok {
			t.Fatalf("event 0 = %T, want protocol.Error", events[0])
		}
		if streamErr.Category != protocol.ErrorCategoryRateLimit ||
			streamErr.Code != "rate_limit_exceeded" ||
			streamErr.Type != "rate_limit_error" ||
			streamErr.Message != "Rate limit exceeded" {
			t.Fatalf("stream error event = %#v", streamErr)
		}
		if typed.StatusCode != 0 ||
			typed.Category != protocol.ErrorCategoryRateLimit ||
			typed.Code != "rate_limit_exceeded" ||
			typed.UpstreamType != "rate_limit_error" ||
			typed.ErrorType != providers.ErrorRateLimitExceeded {
			t.Fatalf("typed error = %#v", typed)
		}
		if httpCalls.Load() != 1 {
			t.Fatalf("HTTP calls = %d, want 1", httpCalls.Load())
		}

		records := waitForRecords(t, invoker, usage)
		if len(records) != 1 {
			t.Fatalf("usage records = %d, want 1", len(records))
		}
		if records[0].Outcome != model.UsageOutcomeError ||
			records[0].ErrorKind != string(app.ErrorKindUpstreamStream) ||
			records[0].ErrorType != string(providers.ErrorRateLimitExceeded) ||
			records[0].Usage != nil {
			t.Fatalf("usage record = %#v", records[0])
		}
	})

	t.Run("anthropic in-stream error", func(t *testing.T) {
		const stream = `event: message_start
data: {"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}

event: error
data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"must not be emitted"}}

`
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return memoryResponse(http.StatusOK, "text/event-stream", stream), nil
		})
		usage := &recordingUsageRecorder{}
		invoker, err := app.New(app.Options{
			Registry:      engineRegistry(t),
			HTTPClient:    client,
			SSRFClient:    allowLoopbackSSRF(t),
			UsageRecorder: usage,
			Logger:        discardLogger(),
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}

		var events []protocol.Event
		input := app.InvokeInput{
			Provider:    "claude",
			Model:       "claude-sonnet-4-5",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9/v1"},
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				Stream:   true,
			},
		}
		invokeErr := invoker.Invoke(context.Background(), input, collectTo(&events))
		typed := requireErrorKind(t, invokeErr, app.ErrorKindUpstreamStream)
		if len(events) != 1 {
			t.Fatalf("emitted %d events, want 1: %#v", len(events), events)
		}
		streamErr, ok := events[0].(protocol.Error)
		if !ok || streamErr.Category != protocol.ErrorCategoryServer ||
			streamErr.Type != "overloaded_error" || streamErr.Message != "Overloaded" {
			t.Fatalf("stream error event = %#v", events[0])
		}
		if typed.ErrorType != providers.ErrorProviderBiz {
			t.Fatalf("error type = %q, want %q", typed.ErrorType, providers.ErrorProviderBiz)
		}
		records := waitForRecords(t, invoker, usage)
		if len(records) != 1 || records[0].Outcome != model.UsageOutcomeError {
			t.Fatalf("usage records = %#v", records)
		}
	})
}

func TestResponseBodyAlwaysClosed(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		wantKind app.ErrorKind
	}{
		{
			name:     "success stream",
			status:   http.StatusOK,
			body:     openAIChatSuccessStream,
			wantKind: "",
		},
		{
			name:     "http error",
			status:   http.StatusInternalServerError,
			body:     `{"error":{"message":"boom"}}`,
			wantKind: app.ErrorKindUpstreamHTTP,
		},
		{
			name:     "in-stream error",
			status:   http.StatusOK,
			body:     openAIChatErrorStream,
			wantKind: app.ErrorKindUpstreamStream,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := &closeTrackingBody{reader: strings.NewReader(tc.body)}
			client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
				return newResponseWithBody(tc.status, "text/event-stream", body), nil
			})
			invoker, err := app.New(app.Options{
				Registry:   engineRegistry(t),
				HTTPClient: client,
				SSRFClient: allowLoopbackSSRF(t),
				Logger:     discardLogger(),
			})
			if err != nil {
				t.Fatalf("new invoker: %v", err)
			}
			input := app.InvokeInput{
				Provider:    "chat",
				Model:       "m-chat",
				Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9/v1"},
				Request: protocol.Request{
					Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
					Stream:   true,
				},
			}
			invokeErr := invoker.Invoke(context.Background(), input, collectTo(nil))
			if tc.wantKind == "" {
				if invokeErr != nil {
					t.Fatalf("invoke: %v", invokeErr)
				}
			} else {
				requireErrorKind(t, invokeErr, tc.wantKind)
			}
			if !body.closed.Load() {
				t.Fatal("response body was not closed")
			}
		})
	}
}

type blockingBody struct {
	ctx     context.Context
	started chan struct{}
	once    sync.Once
	closed  atomic.Bool
}

func (b *blockingBody) Read([]byte) (int, error) {
	b.once.Do(func() { close(b.started) })
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (b *blockingBody) Close() error {
	b.closed.Store(true)
	return nil
}

func TestContextCancellationClosesBodyAndRecordsCanceled(t *testing.T) {
	t.Run("pre-canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return nil, context.Canceled
		})
		usage := &recordingUsageRecorder{}
		invoker, err := app.New(app.Options{
			Registry:      engineRegistry(t),
			HTTPClient:    client,
			SSRFClient:    allowLoopbackSSRF(t),
			UsageRecorder: usage,
			Logger:        discardLogger(),
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		input := app.InvokeInput{
			Provider:    "chat",
			Model:       "m-chat",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9/v1"},
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				Stream:   true,
			},
		}
		invokeErr := invoker.Invoke(ctx, input, collectTo(nil))
		typed := requireErrorKind(t, invokeErr, app.ErrorKindCanceled)
		if !errors.Is(invokeErr, context.Canceled) {
			t.Fatalf("error does not wrap context.Canceled: %v (typed %#v)", invokeErr, typed)
		}
		records := waitForRecords(t, invoker, usage)
		if len(records) != 1 {
			t.Fatalf("usage records = %d, want 1", len(records))
		}
		if records[0].Outcome != model.UsageOutcomeCanceled ||
			records[0].ErrorKind != string(app.ErrorKindCanceled) {
			t.Fatalf("usage record = %#v", records[0])
		}
		_, ctxErrs := usage.snapshot()
		if len(ctxErrs) != 1 || ctxErrs[0] != nil {
			t.Fatalf("usage recorder received canceled context: %v", ctxErrs)
		}
	})

	t.Run("canceled mid-stream closes body", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		body := &blockingBody{ctx: ctx, started: make(chan struct{})}
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return newResponseWithBody(http.StatusOK, "text/event-stream", body), nil
		})
		usage := &recordingUsageRecorder{}
		invoker, err := app.New(app.Options{
			Registry:      engineRegistry(t),
			HTTPClient:    client,
			SSRFClient:    allowLoopbackSSRF(t),
			UsageRecorder: usage,
			Logger:        discardLogger(),
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		input := app.InvokeInput{
			Provider:    "chat",
			Model:       "m-chat",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9/v1"},
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				Stream:   true,
			},
		}

		errCh := make(chan error, 1)
		go func() {
			errCh <- invoker.Invoke(ctx, input, collectTo(nil))
		}()

		select {
		case <-body.started:
		case <-time.After(2 * time.Second):
			t.Fatal("stream read did not start")
		}
		cancel()

		var invokeErr error
		select {
		case invokeErr = <-errCh:
		case <-time.After(2 * time.Second):
			t.Fatal("invoke did not return after cancellation")
		}
		requireErrorKind(t, invokeErr, app.ErrorKindCanceled)
		if !errors.Is(invokeErr, context.Canceled) {
			t.Fatalf("error does not wrap context.Canceled: %v", invokeErr)
		}
		if !body.closed.Load() {
			t.Fatal("response body was not closed after cancellation")
		}

		records := waitForRecords(t, invoker, usage)
		if len(records) != 1 {
			t.Fatalf("usage records = %d, want 1", len(records))
		}
		if records[0].Outcome != model.UsageOutcomeCanceled {
			t.Fatalf("usage outcome = %q, want canceled", records[0].Outcome)
		}
		_, ctxErrs := usage.snapshot()
		if len(ctxErrs) != 1 || ctxErrs[0] != nil {
			t.Fatalf("usage recorder received canceled context: %v", ctxErrs)
		}
	})
}

func TestUsageAsyncNonBlockingAndExactlyOnce(t *testing.T) {
	t.Run("success non-blocking and exactly once", func(t *testing.T) {
		release := make(chan struct{})
		started := make(chan struct{})
		usage := &recordingUsageRecorder{delay: release, started: started}

		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return memoryResponse(http.StatusOK, "text/event-stream", openAIChatSuccessStream), nil
		})
		invoker, err := app.New(app.Options{
			Registry:      engineRegistry(t),
			HTTPClient:    client,
			SSRFClient:    allowLoopbackSSRF(t),
			UsageRecorder: usage,
			Logger:        discardLogger(),
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}

		var events []protocol.Event
		input := app.InvokeInput{
			Provider:    "chat",
			Model:       "m-chat",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9/v1"},
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				Stream:   true,
			},
		}
		if err := invoker.Invoke(context.Background(), input, collectTo(&events)); err != nil {
			t.Fatalf("invoke: %v", err)
		}
		if len(events) != 5 {
			t.Fatalf("emitted %d events, want 5", len(events))
		}

		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("usage recorder was not invoked")
		}
		records, _ := usage.snapshot()
		if len(records) != 0 {
			t.Fatalf("recorder completed before release: %#v", records)
		}

		close(release)
		records = waitForRecords(t, invoker, usage)
		if len(records) != 1 {
			t.Fatalf("usage records = %d, want 1", len(records))
		}
		if records[0].Outcome != model.UsageOutcomeSuccess {
			t.Fatalf("outcome = %q, want success", records[0].Outcome)
		}
	})

	t.Run("error exactly once and recorder failure ignored", func(t *testing.T) {
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return memoryResponse(
				http.StatusInternalServerError,
				"application/json",
				`{"error":{"message":"boom","type":"server_error"}}`,
			), nil
		})
		usage := &recordingUsageRecorder{err: errors.New("usage store down")}
		invoker, err := app.New(app.Options{
			Registry:      engineRegistry(t),
			HTTPClient:    client,
			SSRFClient:    allowLoopbackSSRF(t),
			UsageRecorder: usage,
			Logger:        discardLogger(),
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		input := app.InvokeInput{
			Provider:    "chat",
			Model:       "m-chat",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "http://127.0.0.1:9/v1"},
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				Stream:   true,
			},
		}
		invokeErr := invoker.Invoke(context.Background(), input, collectTo(nil))
		typed := requireErrorKind(t, invokeErr, app.ErrorKindUpstreamHTTP)
		if typed.StatusCode != http.StatusInternalServerError ||
			typed.ErrorType != providers.ErrorProviderBiz {
			t.Fatalf("typed error = %#v", typed)
		}
		records := waitForRecords(t, invoker, usage)
		if len(records) != 1 {
			t.Fatalf("usage records = %d, want 1", len(records))
		}
		if records[0].Outcome != model.UsageOutcomeError ||
			records[0].ErrorKind != string(app.ErrorKindUpstreamHTTP) ||
			records[0].ErrorType != string(providers.ErrorProviderBiz) ||
			records[0].StatusCode != http.StatusInternalServerError {
			t.Fatalf("usage record = %#v", records[0])
		}
	})
}

func TestTraceparentInjectionAndSpanAttributes(t *testing.T) {
	var (
		traceparent atomic.Value
		authHeader  atomic.Value
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceparent.Store(r.Header.Get("traceparent"))
		authHeader.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatSuccessStream)
	}))
	t.Cleanup(server.Close)

	exporter, tracer := newSpanRecorder(t)
	invoker, err := app.New(app.Options{
		Registry:   engineRegistry(t),
		Tracer:     tracer,
		HTTPClient: server.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}
	input := app.InvokeInput{
		Provider:    "chat",
		Model:       "m-chat",
		Credentials: model.Credential{APIKey: testAPIKey, BaseURL: server.URL},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}
	if err := invoker.Invoke(context.Background(), input, collectTo(nil)); err != nil {
		t.Fatalf("invoke: %v", err)
	}

	spans := exporter.snapshot()
	if len(spans) != 1 {
		t.Fatalf("exported spans = %d, want 1", len(spans))
	}
	span := spans[0]
	if span.Name() != "model.invoke" {
		t.Fatalf("span name = %q, want model.invoke", span.Name())
	}
	attrs := map[string]string{}
	for _, attr := range span.Attributes() {
		attrs[string(attr.Key)] = attr.Value.AsString()
	}
	if attrs["provider"] != "chat" || attrs["model"] != "m-chat" ||
		attrs["protocol"] != string(providers.ProtocolOpenAIChat) {
		t.Fatalf("span attributes = %#v", attrs)
	}

	tp, _ := traceparent.Load().(string)
	parts := strings.Split(tp, "-")
	if len(parts) != 4 || parts[0] != "00" || len(parts[1]) != 32 || len(parts[2]) != 16 {
		t.Fatalf("traceparent = %q", tp)
	}
	if parts[1] != span.SpanContext().TraceID().String() ||
		parts[2] != span.SpanContext().SpanID().String() {
		t.Fatalf(
			"traceparent ids = %s/%s, span ids = %s/%s",
			parts[1],
			parts[2],
			span.SpanContext().TraceID(),
			span.SpanContext().SpanID(),
		)
	}
	if got, _ := authHeader.Load().(string); got != "Bearer "+testAPIKey {
		t.Fatalf("auth header = %q", got)
	}

	t.Run("error span attributes", func(t *testing.T) {
		errExporter, errTracer := newSpanRecorder(t)
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return memoryResponse(
				http.StatusUnauthorized,
				"application/json",
				`{"error":{"message":"invalid api key","type":"auth_error","code":"invalid_api_key"}}`,
			), nil
		})
		errInvoker, err := app.New(app.Options{
			Registry:   engineRegistry(t),
			Tracer:     errTracer,
			HTTPClient: client,
			SSRFClient: allowLoopbackSSRF(t),
			Logger:     discardLogger(),
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		err = errInvoker.Invoke(context.Background(), input, collectTo(nil))
		requireErrorKind(t, err, app.ErrorKindUpstreamHTTP)

		errSpans := errExporter.snapshot()
		if len(errSpans) != 1 {
			t.Fatalf("exported error spans = %d, want 1", len(errSpans))
		}
		errSpan := errSpans[0]
		if errSpan.Status().Code != codes.Error {
			t.Fatalf("span status = %v, want Error", errSpan.Status().Code)
		}
		errAttrs := map[string]string{}
		for _, attr := range errSpan.Attributes() {
			errAttrs[string(attr.Key)] = fmt.Sprint(attr.Value.AsInterface())
		}
		if errAttrs["error.kind"] != string(app.ErrorKindUpstreamHTTP) ||
			errAttrs["error.type"] != string(providers.ErrorInvalidAPIKey) ||
			errAttrs["http.response.status_code"] != "401" {
			t.Fatalf("error span attributes = %#v", errAttrs)
		}
	})
}

func TestDefaultSSRFBlocksMetadataAndLoopback(t *testing.T) {
	targets := []string{
		"http://169.254.169.254/latest/meta-data",
		"http://127.0.0.1:8080/v1",
		"http://[::1]:8080/v1",
		"http://localhost:8080/v1",
		"http://metadata.google.internal/computeMetadata/v1",
	}
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			client, httpCalls := countingHTTPClient(func(*http.Request) (*http.Response, error) {
				t.Fatal("HTTP request must not be issued for an SSRF-blocked target")
				return nil, errors.New("unexpected")
			})
			usage := &recordingUsageRecorder{}
			spy := &stageSpy{}
			invoker, err := app.New(app.Options{
				Registry:      engineRegistry(t),
				HTTPClient:    client,
				SSRFConfig:    &ssrf.Config{},
				UsageRecorder: usage,
				StageHook:     spy.hook,
				Logger:        discardLogger(),
			})
			if err != nil {
				t.Fatalf("new invoker: %v", err)
			}
			input := app.InvokeInput{
				Provider:    "chat",
				Model:       "m-chat",
				Credentials: model.Credential{APIKey: testAPIKey, BaseURL: target},
				Request: protocol.Request{
					Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
					Stream:   true,
				},
			}
			invokeErr := invoker.Invoke(context.Background(), input, collectTo(nil))
			typed := requireErrorKind(t, invokeErr, app.ErrorKindSSRFBlocked)
			if strings.Contains(typed.Error(), testAPIKey) {
				t.Fatalf("SSRF error leaked API key: %v", typed)
			}
			if !errors.Is(invokeErr, ssrf.ErrBlocked) {
				t.Fatalf("error does not wrap ssrf.ErrBlocked: %v", invokeErr)
			}
			wantStages := []app.Stage{
				app.StageTracing,
				app.StageQuotaCheck,
				app.StageKeyVaultsDecrypt,
				app.StageSSRFGuard,
			}
			if got := spy.list(); !sameStages(got, wantStages) {
				t.Fatalf("stages = %v, want %v", got, wantStages)
			}
			if httpCalls.Load() != 0 {
				t.Fatalf("HTTP calls = %d, want 0", httpCalls.Load())
			}
			assertNoUsageRecords(t, invoker, usage)
		})
	}
}
