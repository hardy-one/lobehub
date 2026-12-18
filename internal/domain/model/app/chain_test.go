package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
	"github.com/hardy-one/lobehub-native/internal/platform/crypto"
	"github.com/hardy-one/lobehub-native/internal/platform/ssrf"
)

func TestChainStageOrder(t *testing.T) {
	var (
		quotaCalls    atomic.Int64
		resolverCalls atomic.Int64
		rateCalls     atomic.Int64
		serverCalls   atomic.Int64
		authHeader    atomic.Value
		requestMethod atomic.Value
	)

	server := newHTTPTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		serverCalls.Add(1)
		authHeader.Store(r.Header.Get("Authorization"))
		requestMethod.Store(r.Method)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, openAIChatSuccessStream)
	})

	spy := &stageSpy{}
	usage := &recordingUsageRecorder{}
	invoker, err := app.New(app.Options{
		Registry:   engineRegistry(t),
		HTTPClient: server.Client(),
		SSRFClient: allowLoopbackSSRF(t),
		Logger:     discardLogger(),
		QuotaChecker: quotaCheckerFunc(func(context.Context, model.QuotaCheckRequest) error {
			quotaCalls.Add(1)
			return nil
		}),
		CredentialResolver: credentialResolverFunc(
			func(context.Context, model.CredentialRequest) (model.Credential, error) {
				resolverCalls.Add(1)
				return model.Credential{
					APIKey:  testAPIKey,
					BaseURL: server.URL,
				}, nil
			},
		),
		RateLimiter: rateLimiterFunc(func(context.Context, model.RateLimitRequest) error {
			rateCalls.Add(1)
			return nil
		}),
		UsageRecorder: usage,
		StageHook:     spy.hook,
	})
	if err != nil {
		t.Fatalf("new invoker: %v", err)
	}

	var events []protocol.Event
	err = invoker.Invoke(context.Background(), app.InvokeInput{
		Provider: "chat",
		Model:    "m-chat",
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}, func(event protocol.Event) error {
		events = append(events, event)
		return nil
	})
	if err != nil {
		t.Fatalf("invoke: %v", err)
	}

	wantStages := []app.Stage{
		app.StageTracing,
		app.StageQuotaCheck,
		app.StageKeyVaultsDecrypt,
		app.StageSSRFGuard,
		app.StageRateLimit,
		app.StageProtocolInvoke,
		app.StageUsageExtract,
	}
	if got := spy.list(); !sameStages(got, wantStages) {
		t.Fatalf("stage order = %v, want %v", got, wantStages)
	}
	if quotaCalls.Load() != 1 || resolverCalls.Load() != 1 || rateCalls.Load() != 1 {
		t.Fatalf(
			"port call counts: quota=%d resolver=%d rate=%d, want 1 each",
			quotaCalls.Load(),
			resolverCalls.Load(),
			rateCalls.Load(),
		)
	}
	if serverCalls.Load() != 1 {
		t.Fatalf("server calls = %d, want 1", serverCalls.Load())
	}
	if got := authHeader.Load(); got != "Bearer "+testAPIKey {
		t.Fatalf("authorization header = %v", got)
	}
	if got := requestMethod.Load(); got != http.MethodPost {
		t.Fatalf("request method = %v, want POST", got)
	}
	if len(events) != 5 {
		t.Fatalf("emitted %d events, want 5: %#v", len(events), events)
	}
	if _, ok := events[0].(protocol.ReasoningDelta); !ok {
		t.Fatalf("event 0 = %T, want ReasoningDelta", events[0])
	}
	if delta, ok := events[1].(protocol.TextDelta); !ok || delta.Text != "Hel" {
		t.Fatalf("event 1 = %#v, want TextDelta(Hel)", events[1])
	}

	records := waitForRecords(t, invoker, usage)
	if len(records) != 1 {
		t.Fatalf("usage records = %d, want 1", len(records))
	}
	record := records[0]
	if record.Provider != "chat" || record.Model != "m-chat" ||
		record.Protocol != string(providers.ProtocolOpenAIChat) {
		t.Fatalf("usage identity = %#v", record)
	}
	if record.Outcome != model.UsageOutcomeSuccess {
		t.Fatalf("usage outcome = %q, want success", record.Outcome)
	}
	if record.Usage == nil {
		t.Fatal("usage tokens were not captured")
	}
	if record.Usage.PromptTokens != 12 || record.Usage.CompletionTokens != 8 ||
		record.Usage.TotalTokens != 20 || record.Usage.CachedTokens != 4 ||
		record.Usage.ReasoningTokens != 2 {
		t.Fatalf("usage = %#v", record.Usage)
	}
	if record.ErrorKind != "" || record.ErrorType != "" || record.StatusCode != 0 {
		t.Fatalf("unexpected error fields on success record: %#v", record)
	}
	_, ctxErrs := usage.snapshot()
	if len(ctxErrs) != 1 || ctxErrs[0] != nil {
		t.Fatalf("usage recorder context errors = %v, want nil", ctxErrs)
	}
}

func TestChainShortCircuits(t *testing.T) {
	t.Run("quota rejection", func(t *testing.T) {
		var quotaCalls, resolverCalls, rateCalls atomic.Int64
		client, httpCalls := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			t.Fatal("HTTP request must not be issued after quota rejection")
			return nil, errors.New("unexpected")
		})
		usage := &recordingUsageRecorder{}
		spy := &stageSpy{}
		invoker, err := app.New(app.Options{
			Registry:   engineRegistry(t),
			HTTPClient: client,
			SSRFClient: allowLoopbackSSRF(t),
			Logger:     discardLogger(),
			QuotaChecker: quotaCheckerFunc(func(context.Context, model.QuotaCheckRequest) error {
				quotaCalls.Add(1)
				return errors.New("quota exhausted")
			}),
			CredentialResolver: credentialResolverFunc(
				func(context.Context, model.CredentialRequest) (model.Credential, error) {
					resolverCalls.Add(1)
					return model.Credential{APIKey: testAPIKey}, nil
				},
			),
			RateLimiter: rateLimiterFunc(func(context.Context, model.RateLimitRequest) error {
				rateCalls.Add(1)
				return nil
			}),
			UsageRecorder: usage,
			StageHook:     spy.hook,
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		err = invoker.Invoke(context.Background(), basicChatInput("chat"), collectTo(nil))
		typed := requireErrorKind(t, err, app.ErrorKindQuotaExceeded)
		if typed.Provider != "chat" || typed.Model != "m-chat" {
			t.Fatalf("error identity = %#v", typed)
		}
		wantStages := []app.Stage{app.StageTracing, app.StageQuotaCheck}
		if got := spy.list(); !sameStages(got, wantStages) {
			t.Fatalf("stages = %v, want %v", got, wantStages)
		}
		if quotaCalls.Load() != 1 || resolverCalls.Load() != 0 || rateCalls.Load() != 0 {
			t.Fatalf(
				"call counts: quota=%d resolver=%d rate=%d",
				quotaCalls.Load(),
				resolverCalls.Load(),
				rateCalls.Load(),
			)
		}
		if httpCalls.Load() != 0 {
			t.Fatalf("HTTP calls = %d, want 0", httpCalls.Load())
		}
		assertNoUsageRecords(t, invoker, usage)
	})

	t.Run("credential resolver failure", func(t *testing.T) {
		client, httpCalls := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			t.Fatal("HTTP request must not be issued after credentials failure")
			return nil, errors.New("unexpected")
		})
		usage := &recordingUsageRecorder{}
		spy := &stageSpy{}
		invoker, err := app.New(app.Options{
			Registry:   engineRegistry(t),
			HTTPClient: client,
			SSRFClient: allowLoopbackSSRF(t),
			Logger:     discardLogger(),
			CredentialResolver: credentialResolverFunc(
				func(context.Context, model.CredentialRequest) (model.Credential, error) {
					return model.Credential{}, errors.New("decrypt service unavailable")
				},
			),
			UsageRecorder: usage,
			StageHook:     spy.hook,
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		err = invoker.Invoke(context.Background(), basicChatInput("chat"), collectTo(nil))
		requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)
		wantStages := []app.Stage{
			app.StageTracing,
			app.StageQuotaCheck,
			app.StageKeyVaultsDecrypt,
		}
		if got := spy.list(); !sameStages(got, wantStages) {
			t.Fatalf("stages = %v, want %v", got, wantStages)
		}
		if httpCalls.Load() != 0 {
			t.Fatalf("HTTP calls = %d, want 0", httpCalls.Load())
		}
		assertNoUsageRecords(t, invoker, usage)
	})

	t.Run("missing credentials", func(t *testing.T) {
		client, httpCalls := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			t.Fatal("HTTP request must not be issued without credentials")
			return nil, errors.New("unexpected")
		})
		usage := &recordingUsageRecorder{}
		spy := &stageSpy{}
		invoker, err := app.New(app.Options{
			Registry:      engineRegistry(t),
			HTTPClient:    client,
			SSRFClient:    allowLoopbackSSRF(t),
			Logger:        discardLogger(),
			UsageRecorder: usage,
			StageHook:     spy.hook,
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		input := app.InvokeInput{
			Provider: "chat",
			Model:    "m-chat",
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
				Stream:   true,
			},
		}
		err = invoker.Invoke(context.Background(), input, collectTo(nil))
		requireErrorKind(t, err, app.ErrorKindCredentialsMissing)
		wantStages := []app.Stage{
			app.StageTracing,
			app.StageQuotaCheck,
			app.StageKeyVaultsDecrypt,
		}
		if got := spy.list(); !sameStages(got, wantStages) {
			t.Fatalf("stages = %v, want %v", got, wantStages)
		}
		if httpCalls.Load() != 0 {
			t.Fatalf("HTTP calls = %d, want 0", httpCalls.Load())
		}
		assertNoUsageRecords(t, invoker, usage)
	})

	t.Run("SSRF rejection", func(t *testing.T) {
		var rateCalls atomic.Int64
		client, httpCalls := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			t.Fatal("HTTP request must not be issued when SSRF blocks the target")
			return nil, errors.New("unexpected")
		})
		usage := &recordingUsageRecorder{}
		spy := &stageSpy{}
		invoker, err := app.New(app.Options{
			Registry:   engineRegistry(t),
			HTTPClient: client,
			SSRFConfig: &ssrf.Config{},
			Logger:     discardLogger(),
			RateLimiter: rateLimiterFunc(func(context.Context, model.RateLimitRequest) error {
				rateCalls.Add(1)
				return nil
			}),
			UsageRecorder: usage,
			StageHook:     spy.hook,
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		input := basicChatInput("chat")
		input.Credentials.BaseURL = "http://169.254.169.254/latest/meta-data"
		err = invoker.Invoke(context.Background(), input, collectTo(nil))
		requireErrorKind(t, err, app.ErrorKindSSRFBlocked)
		if !errors.Is(err, ssrf.ErrBlocked) {
			t.Fatalf("error does not wrap ssrf.ErrBlocked: %v", err)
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
		if rateCalls.Load() != 0 {
			t.Fatalf("rate limiter calls = %d, want 0", rateCalls.Load())
		}
		if httpCalls.Load() != 0 {
			t.Fatalf("HTTP calls = %d, want 0", httpCalls.Load())
		}
		assertNoUsageRecords(t, invoker, usage)
	})

	t.Run("rate limit rejection", func(t *testing.T) {
		client, httpCalls := countingHTTPClient(func(*http.Request) (*http.Response, error) {
			t.Fatal("HTTP request must not be issued after rate limit rejection")
			return nil, errors.New("unexpected")
		})
		usage := &recordingUsageRecorder{}
		spy := &stageSpy{}
		invoker, err := app.New(app.Options{
			Registry:   engineRegistry(t),
			HTTPClient: client,
			SSRFClient: allowLoopbackSSRF(t),
			Logger:     discardLogger(),
			RateLimiter: rateLimiterFunc(func(context.Context, model.RateLimitRequest) error {
				return errors.New("rate limit exceeded")
			}),
			UsageRecorder: usage,
			StageHook:     spy.hook,
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		input := basicChatInput("chat")
		input.Credentials.BaseURL = "http://127.0.0.1:9/v1"
		err = invoker.Invoke(context.Background(), input, collectTo(nil))
		requireErrorKind(t, err, app.ErrorKindRateLimited)
		wantStages := []app.Stage{
			app.StageTracing,
			app.StageQuotaCheck,
			app.StageKeyVaultsDecrypt,
			app.StageSSRFGuard,
			app.StageRateLimit,
		}
		if got := spy.list(); !sameStages(got, wantStages) {
			t.Fatalf("stages = %v, want %v", got, wantStages)
		}
		if httpCalls.Load() != 0 {
			t.Fatalf("HTTP calls = %d, want 0", httpCalls.Load())
		}
		assertNoUsageRecords(t, invoker, usage)
	})

	t.Run("missing emit callback", func(t *testing.T) {
		spy := &stageSpy{}
		invoker, err := app.New(app.Options{
			Registry:  engineRegistry(t),
			Logger:    discardLogger(),
			StageHook: spy.hook,
		})
		if err != nil {
			t.Fatalf("new invoker: %v", err)
		}
		err = invoker.Invoke(context.Background(), basicChatInput("chat"), nil)
		requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if len(spy.list()) != 0 {
			t.Fatalf("stages = %v, want none", spy.list())
		}
	})
}

func TestKeyVaultsDecryptDefaultPath(t *testing.T) {
	secretKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	t.Setenv(crypto.EnvKeyVaultsSecret, secretKey)
	t.Setenv(crypto.EnvKeyVaultsFallbackSecret, "")

	gateKeeper, err := crypto.NewKeyVaultsGateKeeperFromEnv()
	if err != nil {
		t.Fatalf("create key vaults gate keeper: %v", err)
	}

	var (
		authHeaders []string
		httpCalls   atomic.Int64
	)
	client, _ := countingHTTPClient(func(req *http.Request) (*http.Response, error) {
		httpCalls.Add(1)
		authHeaders = append(authHeaders, req.Header.Get("Authorization"))
		return memoryResponse(http.StatusOK, "text/event-stream", openAIChatSuccessStream), nil
	})

	vaults := `{"apiKey":"vault-key-123","baseURL":"http://127.0.0.1:9/v1"}`
	blob, err := gateKeeper.Encrypt(vaults)
	if err != nil {
		t.Fatalf("encrypt key vaults: %v", err)
	}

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
		Provider:           "chat",
		Model:              "m-chat",
		EncryptedKeyVaults: &blob,
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}
	if err := invoker.Invoke(context.Background(), input, collectTo(nil)); err != nil {
		t.Fatalf("invoke from key vaults: %v", err)
	}
	if len(authHeaders) != 1 || authHeaders[0] != "Bearer vault-key-123" {
		t.Fatalf("auth headers = %v", authHeaders)
	}

	overrideInput := input
	overrideInput.Credentials = model.Credential{APIKey: "inline-key-456"}
	if err := invoker.Invoke(context.Background(), overrideInput, collectTo(nil)); err != nil {
		t.Fatalf("invoke with inline override: %v", err)
	}
	if len(authHeaders) != 2 || authHeaders[1] != "Bearer inline-key-456" {
		t.Fatalf("auth headers after override = %v", authHeaders)
	}

	badBlob := "two:parts"
	badInput := input
	badInput.EncryptedKeyVaults = &badBlob
	err = invoker.Invoke(context.Background(), badInput, collectTo(nil))
	requireErrorKind(t, err, app.ErrorKindCredentialsInvalid)

	notJSON := "not-json-plaintext"
	notJSONBlob, err := gateKeeper.Encrypt(notJSON)
	if err != nil {
		t.Fatalf("encrypt malformed payload: %v", err)
	}
	malformedInput := input
	malformedInput.EncryptedKeyVaults = &notJSONBlob
	err = invoker.Invoke(context.Background(), malformedInput, collectTo(nil))
	requireErrorKind(t, err, app.ErrorKindCredentialsMissing)

	if httpCalls.Load() != 2 {
		t.Fatalf("HTTP calls = %d, want 2 (only the successful invocations)", httpCalls.Load())
	}
}

func basicChatInput(provider string) app.InvokeInput {
	return app.InvokeInput{
		Provider:    provider,
		Model:       "m-chat",
		Credentials: model.Credential{APIKey: testAPIKey},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}
}

func collectTo(events *[]protocol.Event) protocol.EmitFunc {
	return func(event protocol.Event) error {
		if events != nil {
			*events = append(*events, event)
		}
		return nil
	}
}

func assertNoUsageRecords(
	t *testing.T,
	invoker *app.Invoker,
	recorder *recordingUsageRecorder,
) {
	t.Helper()
	if err := invoker.WaitUsage(context.Background()); err != nil {
		t.Fatalf("wait usage: %v", err)
	}
	records, _ := recorder.snapshot()
	if len(records) != 0 {
		t.Fatalf("usage records = %#v, want none", records)
	}
}

func newHTTPTestServer(
	t *testing.T,
	handler http.HandlerFunc,
) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}
