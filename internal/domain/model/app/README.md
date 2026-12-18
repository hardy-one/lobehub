# Model Runtime (`internal/domain/model/app`)

This package assembles a declarative provider manifest from
`internal/domain/model/providers` into one of the six protocol engines and runs
one invocation through the fixed middleware chain:

```text
Tracing -> QuotaCheck -> KeyVaultsDecrypt -> SSRFGuard -> RateLimit ->
ProtocolInvoke -> UsageExtract & AsyncRecord
```

It implements no quota, rate-limit, credential, or usage persistence. Those
are ports in `internal/domain/model/ports.go`; other bounded contexts implement
them and import only the top-level `model` package.

## Entry point

```go
invoker, err := app.New(app.Options{
    Registry:           registry,           // nil loads embedded manifests
    QuotaChecker:       quotaChecker,       // model.QuotaChecker
    CredentialResolver: credentialResolver, // model.CredentialResolver
    RateLimiter:        rateLimiter,        // model.RateLimiter
    UsageRecorder:      usageRecorder,      // model.UsageRecorder
    Tracer:             tracer,             // injectable trace.Tracer
    HTTPClient:         httpClient,         // test/custom transport
    SSRFClient:         ssrfClient,         // injectable platform/ssrf client
    Logger:             logger,
    StageHook:          func(stage app.Stage) {},
})

err = invoker.Invoke(ctx, app.InvokeInput{
    Provider:    "openai",
    Model:       "gpt-4.1-mini",
    Credentials: model.Credential{APIKey: key},
    Request: protocol.Request{
        Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
        Stream:   true,
    },
}, emit)
invoker.Wait() // optional: wait for async usage records
```

`Invoker.Invoke` emits normalized `protocol.Event` values in stream order. It
returns a typed `*app.Error` for every runtime failure; a non-nil error
returned by the caller's `emit` callback is returned unchanged.

`Assembler.Resolve` and `Resolution.Build` are exported separately so callers
can inspect the resolved protocol, manifest, base URL, and adapter without
running middleware. `Assembly` is secret-bearing and must not be logged.

## RouterRuntime

The Layer 2B chat router lives in
`internal/domain/model/app/router` and reuses this package's assembly and
middleware chain unchanged. It adds routing selection, same-option retry,
cross-channel fallback, streaming fallback boundaries, and attempt/usage
attribution. See `router/README.md` for the full contract.

Two additive, backwards-compatible fields connect the layers:

- `InvokeInput.Attempt *model.UsageAttempt` is optional. When set, it is copied
  into the invocation span (`route.*` attributes) and into
  `UsageRecord.Attempt`.
- `model.UsageRecord.Attempt *model.UsageAttempt` attributes an asynchronous
  usage record to the routed attempt that produced it; it is nil for direct
  `Invoker` callers.

## Provider -> protocol assembly

Inputs: provider ID, model ID, optional explicit protocol, optional API mode,
inline credential overrides, optional encrypted keyVaults blob, extra headers,
and a normalized `protocol.Request`.

1. The provider manifest is looked up in `providers.Registry`. Unknown IDs
   return `ErrorKindUnknownProvider`.
2. A manifest whose primary `protocol` is `adapter` is rejected with
   `ErrorKindUnsupportedProtocol`; the runtime never maps an adapter provider
   to a generic engine.
3. Protocol selection precedence:
   1. `InvokeInput.Protocol` (explicit engine),
   2. `model_overrides[model].api_mode` (`chat_completions` -> `openai_chat`,
      `responses` -> `openai_responses`),
   3. `InvokeInput.APIMode` (same mapping),
   4. manifest `protocol`.

   The selected engine must be the manifest's primary protocol or appear in
   `supported_protocols`. Invalid values, `adapter`, and protocols not listed
   for the provider return `ErrorKindUnsupportedProtocol`.
4. Auth schemes `bearer`, `header`, and `none` are implemented.
   `aws_sigv4`, `google_vertex`, and `github_token` return
   `ErrorKindUnsupportedCredentials`; they are never downgraded to `none`.
5. `protocol.ClientConfig` is built and passed to the matching adapter
   constructor (`openaichat.New`, `openairesponses.New`, `anthropic.New`,
   `gemini.New`, `bedrock.New`, `ollama.New`). No protocol logic is duplicated
   here.

### Base URL priority

Highest priority first:

1. `model_overrides[model].base_url`
2. user/credential base URL (`InvokeInput.Credentials.BaseURL` or the resolved
   keyVaults `baseURL`/`endpoint`)
3. `protocol_base_urls[selected_protocol]`
4. manifest `default_base_url`, when the selected protocol is the primary
   protocol or belongs to the OpenAI chat/responses family
5. the selected protocol engine's `DefaultBaseURL`

This matches the baseline: a model-specific URL override is applied inside
`handlePayload` and re-points the client (`spark/index.ts:36-37`,
`openaiCompatible/index.ts:304-346`), while a user/channel base URL wins over
the provider factory default (`openaiCompatible/index.ts:144,161`;
`anthropicCompatible/index.ts:376-378,387,413`). The provider manifest
documentation states that secondary protocols use their own protocol engine's
base URL unless `protocol_base_urls` overrides it, which is steps 3 and 5.

### Auth scheme mapping

| Manifest `auth_scheme` | Mapping |
| --- | --- |
| `bearer` | Primary/OpenAI-family request: `Authorization: Bearer <key>` on `ClientConfig.Headers`. Secondary cross-family engine: `ClientConfig.APIKey` lets the engine apply its native header. |
| `header` | `<auth_header>: <auth_prefix><key>` on `ClientConfig.Headers`; the prefix is optional. |
| `none` | No credentials required or sent; a supplied key is ignored. |
| `aws_sigv4`, `google_vertex`, `github_token` | Typed `ErrorKindUnsupportedCredentials`; no request is sent. |

Passing explicit headers instead of `ClientConfig.APIKey` for primary auth
keeps provider-specific header names (`api-key` for Azure AI, `x-api-key` for
Anthropic, `x-goog-api-key` for Google) independent of what each protocol
adapter does natively.

### Header priority

Lower precedence to higher precedence:

1. protocol adapter defaults (`Content-Type`, `Accept`, Anthropic version, ...)
2. manifest `extra_headers`
3. `model_overrides[model].extra_headers`
4. resolved auth header
5. `InvokeInput.ExtraHeaders` (caller request overrides)

Header names and values from the caller are validated; CR/LF or invalid token
characters return `ErrorKindInvalidInput`.

### Model overrides

Exact-model keys only (no globs):

- `base_url`: highest-priority base URL.
- `api_mode`: selects `openai_chat`/`openai_responses` (see precedence above).
- `stream`: when non-nil, forces `protocol.Request.Stream` to the configured
  value.
- `drop_params`: clears matching fields from the normalized request:
  `max_tokens`/`max_completion_tokens`/`max_output_tokens` -> `MaxTokens`,
  `temperature` -> `Temperature`, `tools` -> `Tools`, `stream` -> `Stream=false`.
  Parameters absent from the normalized request (for example
  `frequency_penalty`) are already pruned and are a no-op.
- `extra_headers`: static per-model headers.

## Middleware chain contract

The chain is composed by wrapping handlers in this exact order. `StageHook`
observes each stage as it is entered, which lets tests assert order and
short-circuiting.

| Stage | Behavior |
| --- | --- |
| `Tracing` | Starts a span named `model.invoke` with attributes `provider`, `model`, and (after resolution) `protocol`. Records a sanitized error and `ErrorKind`/`ErrorType`/HTTP status on failure. Injects `traceparent` into the outbound request during ProtocolInvoke using `platform/telemetry.InjectTraceparent` with a TraceContext fallback. |
| `QuotaCheck` | Calls `model.QuotaChecker.Check`. A rejection returns `ErrorKindQuotaExceeded` and no later stage runs. A nil checker is a pass-through. |
| `KeyVaultsDecrypt` | Resolves `model.Credential`: injected `CredentialResolver` first, otherwise `platform/crypto.GetUserKeyVaults` on `InvokeInput.EncryptedKeyVaults`, then overlays inline `InvokeInput.Credentials` field by field. Decryption/resolver failures return `ErrorKindCredentialsInvalid`; a missing key for `bearer`/`header` returns `ErrorKindCredentialsMissing`. Builds the final `Assembly` (credentials, base URL, adapter, request). |
| `SSRFGuard` | Validates the resolved base URL with `platform/ssrf` before RateLimit/Invoke, and re-validates the built request URL before sending. Rejections return `ErrorKindSSRFBlocked` and no HTTP request is made. By default requests are sent through the `ssrf.Client`; an injected `HTTPClient` still passes through the same validation. |
| `RateLimit` | Calls `model.RateLimiter.Allow`. A rejection returns `ErrorKindRateLimited` and no HTTP request is made. A nil limiter is a pass-through. |
| `ProtocolInvoke` | Builds the request with the adapter's `BuildRequest`, injects `traceparent`, validates/sends it, closes the response body unconditionally, and decodes 2xx streams with `DecodeResponse`. Non-2xx responses go through `protocol.DecodeHTTPError` and then manifest `error_mapping`. In-stream `protocol.Error` events are emitted (redacted) and also returned as a typed error. Context cancellation aborts the request and returns `ErrorKindCanceled`. |
| `UsageExtract & AsyncRecord` | Captures the last `protocol.Usage` event seen (if any), then dispatches `UsageRecorder.Record` asynchronously exactly once for a reached ProtocolInvoke stage, whether the invocation succeeded, failed, or was canceled. |

Short-circuit summary:

- Quota rejection: no KeyVaults, SSRF, RateLimit, Invoke, or Usage stage; no
  lookup and no HTTP request.
- KeyVaults failure: no SSRF, RateLimit, Invoke, or Usage stage; no HTTP.
- SSRF rejection: no RateLimit, Invoke, or Usage stage; no HTTP.
- RateLimit rejection: no Invoke or Usage stage; no HTTP.

### Error mapping

For a non-2xx HTTP response or in-stream error, the runtime preserves both
layers of information on `*app.Error`:

- raw protocol layer: `StatusCode`, `Category`, `Code`, `UpstreamType`,
  `RequestID`, `Message`, `Body`
- manifest normalized layer: `ErrorType`

Manifest `error_mapping` rules are evaluated in order. Every selector set on a
rule must match: `http_status` equals the status, `code` equals the upstream
`code` (falling back to upstream `type` when `code` is empty), and
`message_contains` is a case-insensitive substring. If no rule matches, a
default mapping is derived from the protocol category (for example
authentication -> `invalid_api_key`, rate limit -> `rate_limit_exceeded`,
context length -> `context_window_exceeded`, stream -> `stream_chunk_error`,
otherwise `provider_biz_error`).

### Usage recording

- `UsageRecord` carries provider, model, protocol, captured token usage (or
  nil when none arrived), outcome (`success`, `error`, `canceled`), error kind,
  normalized error type, HTTP status, and duration.
- Recording is dispatched in a goroutine after the ProtocolInvoke stage ends;
  it never blocks event emission or the return value.
- The recorder receives `context.WithoutCancel(ctx)` with
  `Options.UsageRecordTimeout` (default 10s), so an invocation cancellation
  still records its canceled outcome.
- Recorder errors and panics are logged in redacted form and do not affect the
  invocation result.
- `Invoker.Wait()` / `Invoker.WaitUsage(ctx)` wait for all in-flight records,
  giving tests a deterministic completion barrier.

## Ports (top-level `internal/domain/model/ports.go`)

| Port | Method | Used by |
| --- | --- | --- |
| `QuotaChecker` | `Check(ctx, QuotaCheckRequest) error` | `QuotaCheck` |
| `CredentialResolver` | `Resolve(ctx, CredentialRequest) (Credential, error)` | `KeyVaultsDecrypt` |
| `RateLimiter` | `Allow(ctx, RateLimitRequest) error` | `RateLimit` |
| `UsageRecorder` | `Record(ctx, UsageRecord) error` | `UsageExtract & AsyncRecord` |

Cross-domain access rule: other bounded contexts import only
`github.com/hardy-one/lobehub-native/internal/domain/model` and these port
types. They must not import `model/app`, `model/api`, or `model/store`.
`model/core` remains I/O-free; this package lives in `model/app` and assembles
platform I/O.

## Typed errors

| Kind | Meaning |
| --- | --- |
| `invalid_input` | Missing provider/model/emit, bad API mode, invalid header/base URL, adapter request construction failure |
| `unknown_provider` | Provider ID absent from the registry |
| `unsupported_protocol` | Invalid engine, `adapter` manifest, or protocol outside `protocol`/`supported_protocols` |
| `unsupported_credentials` | `aws_sigv4`, `google_vertex`, `github_token` (not implemented) |
| `quota_exceeded` | `QuotaChecker` rejection |
| `credentials_missing` | No API key for `bearer`/`header` auth |
| `credentials_invalid` | Resolver error or keyVaults decryption error |
| `ssrf_blocked` | SSRF policy validation rejection; `errors.Is(err, ssrf.ErrBlocked)` works |
| `rate_limited` | `RateLimiter` rejection |
| `upstream_http` | Non-2xx provider response with status and normalized error type |
| `upstream_stream` | In-stream provider error or stream decode failure |
| `upstream_network` | Transport error before a response |
| `canceled` | Context cancellation or deadline; `errors.Is(err, context.Canceled)` works |

## Security

- API keys are only placed in the configured auth header or the engine's
  native auth field; they are never span attributes or log fields.
- Error messages, raw upstream bodies, in-stream error events, span error
  records/status descriptions, and usage-recorder failure logs are redacted
  with every known API key before being surfaced.
- `traceparent` is injected from the active span for every outbound request.
- Default SSRF configuration rejects loopback, private, link-local, and cloud
  metadata destinations (for example `127.0.0.1` and `169.254.169.254`) before
  any connection attempt.

## Baseline references (`5270b46b30a`)

Used to determine mapping and ordering:

- Provider factory default and user base URL priority:
  `packages/model-runtime/src/core/openaiCompatible/index.ts:101,144,146,161`
  and `packages/model-runtime/src/core/anthropicCompatible/index.ts:345,376-378,387,413`.
- Per-model base URL override: `packages/model-runtime/src/providers/spark/index.ts:8,36-37`
  and client re-pointing `packages/model-runtime/src/core/openaiCompatible/index.ts:304-346`.
- Responses/chat API mode precedence: `packages/model-runtime/src/core/openaiCompatible/apiMode.ts:43,51-86`
  and `packages/model-runtime/src/core/openaiCompatible/index.ts:363,385,409-426`.
- Stream default handling: `packages/model-runtime/src/core/openaiCompatible/index.ts:407-413`.
- Default/extra header merge and provider headers:
  `packages/model-runtime/src/core/openaiCompatible/index.ts:83-93,152`,
  `packages/model-runtime/src/core/anthropicCompatible/index.ts:158-167`,
  `packages/model-runtime/src/providers/openai/index.ts:36`.
- KeyVaults decryption and payload mapping:
  `apps/server/src/modules/ModelRuntime/index.ts:105-214,585-646`.
- Traceparent header injection:
  `src/libs/observability/traceparent.ts:60-73,79-92`.
- Async post-response tracing via `after(...)`:
  `apps/server/src/services/llmGenerationTracing/hook.ts:122` and hook wiring
  at `apps/server/src/modules/ModelRuntime/index.ts:653,886`.
- Usage callback forwarding:
  `packages/model-runtime/src/core/ModelRuntime.ts:557,671,714,758,843`,
  with server-side recording entry at
  `apps/server/src/services/agentQuota/index.ts:355` and callback plumbing at
  `apps/server/src/services/aiGeneration/index.ts:60,117`.

## Implemented and gaps

Implemented:

- Six protocol engines assembled from manifests with protocol/API-mode
  resolution, override application, base URL/header/auth mapping, and
  adapter-only rejection.
- Fixed middleware chain with injectable ports, SSRF guard, tracing,
  typed errors, error-mapping normalization, stream cancellation, body close,
  and async usage recording with a wait barrier.

Gaps intentionally left for later layers:

- SigV4 signing, Google Vertex ADC, GitHub token exchange, and OAuth token
  refresh.
- Dedicated adapter providers (`adapter` protocol) such as generation, speech,
  image/video, and Copilot.
- Quota, rate-limit, credential store, and usage persistence implementations
  (only the ports exist here).
- Non-streaming response decoding and multimodal/embedding/image/video/TTS/ASR
  request surfaces; only the normalized streaming chat request is modeled.
- Provider-specific payload rewrites, model-ID mapping, retries/failover,
  pricing/cost calculation, prompt cache controls, and dynamic model catalogs.
- Provider-specific reasoning/tool quirks beyond what the protocol adapters
  already encode.
