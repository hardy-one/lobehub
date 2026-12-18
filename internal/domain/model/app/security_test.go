package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

func TestSecretsNeverLeakInErrorsSpansLogsAndEvents(t *testing.T) {
	t.Run("HTTP error echoes key", func(t *testing.T) {
		body := fmt.Sprintf(
			`{"error":{"message":"invalid key %s","type":"auth_%s","code":"code_%s"}}`,
			testAPIKey,
			testAPIKey,
			testAPIKey,
		)
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return memoryResponse(http.StatusUnauthorized, "application/json", body), nil
		})

		logBuf := &bytes.Buffer{}
		logger := slog.New(slog.NewJSONHandler(logBuf, nil))
		exporter, tracer := newSpanRecorder(t)
		usage := &recordingUsageRecorder{err: fmt.Errorf("ledger unavailable for %s", testAPIKey)}

		invoker, err := app.New(app.Options{
			Registry:      engineRegistry(t),
			Tracer:        tracer,
			HTTPClient:    client,
			SSRFClient:    allowLoopbackSSRF(t),
			UsageRecorder: usage,
			Logger:        logger,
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

		assertNoSecret(t, "error text", typed.Error())
		assertNoSecret(t, "error message", typed.Message)
		assertNoSecret(t, "error code", typed.Code)
		assertNoSecret(t, "upstream type", typed.UpstreamType)
		assertNoSecret(t, "response body", string(typed.Body))

		if len(exporter.snapshot()) != 1 {
			t.Fatalf("exported spans = %d, want 1", len(exporter.snapshot()))
		}
		assertSpanHasNoSecret(t, exporter.snapshot()[0])

		if err := invoker.WaitUsage(context.Background()); err != nil {
			t.Fatalf("wait usage: %v", err)
		}
		if !strings.Contains(logBuf.String(), "usage recorder failed") {
			t.Fatalf("expected redacted usage failure log, got %q", logBuf.String())
		}
		assertNoSecret(t, "log output", logBuf.String())
	})

	t.Run("in-stream error echoes key", func(t *testing.T) {
		stream := fmt.Sprintf(
			"data: {\"id\":\"c1\",\"choices\":[],\"error\":{\"message\":\"echo %s\",\"type\":\"type_%s\",\"code\":\"code_%s\"}}\n\n",
			testAPIKey,
			testAPIKey,
			testAPIKey,
		)
		var gotAuth string
		client, _ := countingHTTPClient(func(req *http.Request) (*http.Response, error) {
			gotAuth = req.Header.Get("Authorization")
			return memoryResponse(http.StatusOK, "text/event-stream", stream), nil
		})
		logBuf := &bytes.Buffer{}
		logger := slog.New(slog.NewJSONHandler(logBuf, nil))
		exporter, tracer := newSpanRecorder(t)

		invoker, err := app.New(app.Options{
			Registry:   engineRegistry(t),
			Tracer:     tracer,
			HTTPClient: client,
			SSRFClient: allowLoopbackSSRF(t),
			Logger:     logger,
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
		var events []protocol.Event
		invokeErr := invoker.Invoke(context.Background(), input, collectTo(&events))
		typed := requireErrorKind(t, invokeErr, app.ErrorKindUpstreamStream)

		if gotAuth != "Bearer "+testAPIKey {
			t.Fatalf("auth header was not sent correctly: %q", gotAuth)
		}
		if len(events) != 1 {
			t.Fatalf("events = %d, want 1", len(events))
		}
		streamErr, ok := events[0].(protocol.Error)
		if !ok {
			t.Fatalf("event = %T, want protocol.Error", events[0])
		}
		assertNoSecret(t, "emitted event", streamErr.Error())
		assertNoSecret(t, "emitted event message", streamErr.Message)
		assertNoSecret(t, "emitted event code", streamErr.Code)
		assertNoSecret(t, "emitted event type", streamErr.Type)
		assertNoSecret(t, "typed error", typed.Error())
		assertNoSecret(t, "typed error message", typed.Message)
		assertNoSecret(t, "typed error code", typed.Code)
		assertNoSecret(t, "typed error upstream type", typed.UpstreamType)

		spans := exporter.snapshot()
		if len(spans) != 1 {
			t.Fatalf("exported spans = %d, want 1", len(spans))
		}
		assertSpanHasNoSecret(t, spans[0])
		assertNoSecret(t, "log output", logBuf.String())
	})

	t.Run("port errors echo key", func(t *testing.T) {
		cases := []struct {
			name string
			opts func(*app.Options)
			kind app.ErrorKind
		}{
			{
				name: "quota",
				opts: func(options *app.Options) {
					options.QuotaChecker = quotaCheckerFunc(func(
						context.Context,
						model.QuotaCheckRequest,
					) error {
						return fmt.Errorf("quota rejected key %s", testAPIKey)
					})
				},
				kind: app.ErrorKindQuotaExceeded,
			},
			{
				name: "rate limit",
				opts: func(options *app.Options) {
					options.RateLimiter = rateLimiterFunc(func(
						context.Context,
						model.RateLimitRequest,
					) error {
						return fmt.Errorf("rate limited key %s", testAPIKey)
					})
				},
				kind: app.ErrorKindRateLimited,
			},
			{
				name: "credential resolver",
				opts: func(options *app.Options) {
					options.CredentialResolver = credentialResolverFunc(func(
						context.Context,
						model.CredentialRequest,
					) (model.Credential, error) {
						return model.Credential{}, fmt.Errorf("vault failed for %s", testAPIKey)
					})
				},
				kind: app.ErrorKindCredentialsInvalid,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				options := app.Options{
					Registry: engineRegistry(t),
					HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
						return nil, errors.New("unexpected HTTP")
					})},
					SSRFClient: allowLoopbackSSRF(t),
					Logger:     discardLogger(),
				}
				tc.opts(&options)
				invoker, err := app.New(options)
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
				typed := requireErrorKind(t, invokeErr, tc.kind)
				assertNoSecret(t, "error text", typed.Error())
				assertNoSecret(t, "error message", typed.Message)
				if typed.Err != nil {
					assertNoSecret(t, "unwrapped cause", typed.Err.Error())
				}
			})
		}
	})

	t.Run("successful span does not contain key", func(t *testing.T) {
		client, _ := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			return memoryResponse(http.StatusOK, "text/event-stream", openAIChatSuccessStream), nil
		})
		exporter, tracer := newSpanRecorder(t)
		invoker, err := app.New(app.Options{
			Registry:   engineRegistry(t),
			Tracer:     tracer,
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
		if err := invoker.Invoke(context.Background(), input, collectTo(nil)); err != nil {
			t.Fatalf("invoke: %v", err)
		}
		spans := exporter.snapshot()
		if len(spans) != 1 {
			t.Fatalf("exported spans = %d, want 1", len(spans))
		}
		assertSpanHasNoSecret(t, spans[0])
	})
}

func assertNoSecret(t *testing.T, label, text string) {
	t.Helper()
	if strings.Contains(text, testAPIKey) {
		t.Fatalf("%s leaked the API key: %q", label, text)
	}
}

func assertSpanHasNoSecret(t *testing.T, span sdktrace.ReadOnlySpan) {
	t.Helper()
	assertNoSecret(t, "span name", span.Name())
	assertNoSecret(t, "span status", span.Status().Description)
	for _, attr := range span.Attributes() {
		assertNoSecret(t, "span attribute "+string(attr.Key), fmt.Sprint(attr.Value.AsInterface()))
	}
	for _, event := range span.Events() {
		assertNoSecret(t, "span event name", event.Name)
		for _, attr := range event.Attributes {
			assertNoSecret(t, "span event attribute "+string(attr.Key), fmt.Sprint(attr.Value.AsInterface()))
		}
	}
}
