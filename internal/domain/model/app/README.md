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

## Image generation runtime

`ImageGenerator` implements the OpenAI-compatible image generation path
(Images API `generations`/`edits` and chat-completions image models) on top of
the same provider assembly, credentials, base URL, headers, SSRF guard,
tracing, error mapping, and redaction used by the chat `Invoker`.

```go
generator, err := app.NewImageGenerator(app.ImageOptions{
    Registry:           registry,           // nil loads embedded manifests
    CredentialResolver: credentialResolver, // optional
    SSRFClient:         ssrfClient,         // optional
    Tracer:             tracer,             // optional
    ReferenceLimits:    app.ImageReferenceLimits{}, // optional
})

result, err := generator.CreateImage(ctx, app.CreateImageRequest{
    Provider:    "openai",
    Model:       "gpt-image-1", // or "google/gemini-2.5-flash-image:image"
    Credentials: model.Credential{APIKey: key},
    Params:      app.ImageParams{Prompt: "a cat", Size: stringPtr("1024x1024")},
})
```

`CreateImageRequest` reuses the chat assembly contract: `Provider`, `Model`,
`Credentials`, `EncryptedKeyVaults`, `ExtraHeaders`, `UserID`, `WorkspaceID`,
and `Attempt`. `RequestModel` optionally overrides the upstream model while
`Model` stays the routing model (the `:image` suffix is stripped from the
upstream model). Every failure is a typed `*app.Error`.

### Mode selection and provider support

- **Chat image mode** is selected when `Model` ends with `:image`. The manifest
  must advertise `capabilities.image_output` or `capabilities.image_generation`
  and an OpenAI-compatible protocol. `imageUrl` is rejected ("Chat image models
  take reference images in imageUrls, not imageUrl."); only `imageUrls` is
  accepted. References become data URIs (remote URLs are downloaded through
  the SSRF guard), and the request is `POST /chat/completions` with
  `stream: false`, one `user` message containing a `text` part followed by
  `image_url` parts.
- **Images mode** is selected otherwise. The manifest must advertise
  `capabilities.image_generation`. The protocol must be OpenAI-compatible
  (`openai_chat`/`openai_responses`); `adapter` and other protocols return
  `ErrorKindImageUnsupported`. No reference images -> JSON
  `POST /images/generations`; at least one reference image -> multipart
  `POST /images/edits`.
- Unknown provider -> `ErrorKindUnknownProvider`. Missing provider/model/prompt,
  conflicting references, GIF edit, too many references -> `ErrorKindInvalidInput`.

Provider coverage in the embedded manifests:

- Generic Images + chat path (manifest `image_generation = true`,
  OpenAI-compatible protocol): `aihubmix`, `giteeai`, `lobebase`, `magpie`,
  `openai`, `sensenova`.
- Chat-only image output (`image_output = true`, `image_generation = false`),
  usable only with `:image`: `openrouter`, `zenmux`.
- Dedicated-override gaps (return `ErrorKindImageUnsupported` until their
  provider-specific baseline override is implemented):
  `azure` (`azureOpenai/index.ts createImage`), `bfl`, `comfyui`, `fal`,
  `google`, `hunyuan`, `minimax`, `qwen`, `replicate`, `siliconcloud`,
  `stepfun`, `vertexai`, `volcengine`, `wenxin`, `xai`, `zhipu`.
- Dedicated adapter providers (`protocol = adapter`) are rejected.

### Parameter mapping (Images mode)

Source of truth: `packages/model-runtime/src/core/openaiCompatible/createImage.ts:30-170`
and `imageOutputParams.ts:12-65`.

| `ImageParams` field | Images API field | Notes |
| --- | --- | --- |
| `prompt` | `prompt` | Required; passed through |
| `model` (`RequestModel` or routing `Model`) | `model` | |
| `ImageURL` / `ImageURLs` | `image` | Mutually exclusive; single -> one `image` multipart field, multiple -> repeated `image[]` fields. `imageUrl` alone selects edits; both set is rejected before any I/O |
| `Size` | `size` | `auto` is deleted before sending; deleted for GIF outputs |
| `Width`, `Height`, `AspectRatio`, `Resolution`, `CFG`, `Strength`, `Steps`, `Quality`, `ImageTask`, `LayerCount`, `PromptExtend`, `Watermark`, `ThinkingLevel`, `WebSearch`, `Seed`, `SamplerName`, `Scheduler` | same name | Baseline keeps these camelCase keys |
| `OutputFormat` | `output_format` | Renamed. `gif` rejects edits before fetching references and drops `size`; non-GIF drops `frame_count`/`frame_duration_ms` |
| `FrameCount` | `frame_count` | Renamed; dropped unless `output_format: "gif"` |
| `FrameDurationMs` | `frame_duration_ms` | Renamed; dropped unless `output_format: "gif"` |
| `ResponseFormat` | `response_format` | Extension field; DALL·E models default to `b64_json`, caller value wins |
| `N` | `n` | Extension field |
| `InputFidelity` | `input_fidelity` | Extension field; edits on the `gpt-image-1` family (excluding `mini`) default to `high`, caller value wins |
| `Extra` | keys as given | Raw pass-through; applied after mapped fields |
| `ImageURL` / `ImageURLs` | — | Never sent as camelCase fields |

`cleanObject` semantics are applied last: `nil` and empty-string values are
dropped; non-empty arrays and zero numbers/booleans are kept. Output-format
validation happens before downloading any reference image.

### Response mapping

- **Images mode** (`createImage.ts:118-168`): `data` must be a non-empty array;
  `data[0]` must be non-null with `b64_json` or `url`. `b64_json` becomes
  `data:<mime>;base64,<b64>` with MIME priority
  `response.output_format` -> requested `output_format` -> `image/png`
  (gif/jpeg/png/webp). `url` is passed through. `usage` is normalized with the
  baseline `convertOpenAIImageUsage` semantics: missing
  `input_tokens_details` counts all input as text, output tokens are image
  tokens, and zero/missing `total_tokens` falls back to input + output.
  Extension: `width`/`height` come from the response item, falling back to the
  request `Width`/`Height`; baseline image mode does not return them. `layers`
  is nil in Images mode.
- **Chat mode** (`createImage.ts:193-267`): requires
  `choices[0].message.images[0].image_url.url`; missing message/images/url is
  `ErrorKindImageResponseInvalid`. Extension: all returned images are exposed
  in `layers` (omitted for a single image), chat `usage` is normalized with
  prompt/completion/reasoning/cached/audio semantics, and request
  `Width`/`Height` are echoed when set. Baseline chat mode returns only the
  first image URL and no usage/layers.
- A 2xx response containing an `error` envelope is decoded through the shared
  protocol decoder and mapped as `ErrorKindUpstreamBiz` using manifest
  `error_mapping`. Non-2xx responses stay `ErrorKindUpstreamHTTP`; network
  failures are `ErrorKindUpstreamNetwork`; cancellation/deadline is
  `ErrorKindCanceled` and unwraps `context.Canceled` /
  `context.DeadlineExceeded`. Response bodies are always closed.

### Reference image guardrails

Baseline sources: `utils/referenceImageCache.ts:121-124`
(20 MiB entry / 64 MiB total), 16 input images accepted by the edits endpoint,
and `utils/uriParser.ts:10-33` data-URI parsing.

| Limit | Default | Option |
| --- | --- | --- |
| Max images per request | 16 | `ReferenceLimits.MaxImages` |
| Max bytes per image | 20 MiB | `ReferenceLimits.MaxImageBytes` |
| Max total decoded/downloaded bytes | 64 MiB | `ReferenceLimits.MaxTotalBytes` |
| Remote fetch timeout | 30s | `ReferenceLimits.FetchTimeout` |

Supported sources: `data:<mime>;base64,...` and `http(s)://` URLs. Allowed
image MIME types are `image/png`, `image/jpeg`, `image/webp`, `image/gif`;
magic bytes are sniffed first and the declared Content-Type is the fallback.
Remote references are validated by `platform/ssrf` before connecting and
fetched through the SSRF client with byte caps. Errors distinguish
`ErrorKindImageReferenceBlocked` (SSRF) and `ErrorKindImageReferenceFailed`
(parse, status, size, content type, timeout). Reference URLs are not echoed in
error messages.

### Reuse of Layer 2B assembly

`NewImageGenerator` reuses `providers.Registry`, `app.Assembler`,
`resolveCredentialValues` (extracted from the chat Invoker without behavior
change), `platform/ssrf.Client`, traceparent injection, and the shared error
mapping/redaction helpers. This means model-override base URLs and headers,
auth schemes, KeyVaults decryption, inline credential overlays, SSRF checks on
both the base URL and the request URL, and `model.image.generate` spans with
`provider`, `model`, `protocol` attributes behave consistently. API keys are
redacted from error text, messages, codes, upstream types, bodies, and causes.

### New typed error kinds

| Kind | Meaning |
| --- | --- |
| `image_unsupported` | Missing manifest capability, non-OpenAI protocol, dedicated adapter, or unimplemented provider override |
| `image_reference_blocked` | Reference image URL blocked by SSRF policy before fetch |
| `image_reference_failed` | Reference image parse/download/size/content-type/status failure |
| `image_response_invalid` | 2xx image payload malformed or missing data/image |
| `upstream_biz` | 2xx response carrying a provider business error envelope |

Existing kinds (`unknown_provider`, `invalid_input`, `credentials_missing`,
`credentials_invalid`, `ssrf_blocked`, `upstream_http`, `upstream_network`,
`canceled`) are reused.

### Image baseline references

- Images mode / edits / parameter and response mapping:
  `packages/model-runtime/src/core/openaiCompatible/createImage.ts:30-170`.
- Chat image mode:
  `packages/model-runtime/src/core/openaiCompatible/createImage.ts:173-267`.
- Mode dispatch (`:image`): `createImage.ts:271-286` and
  `core/openaiCompatible/index.ts:442-462`.
- Output params, GIF rules, MIME resolution:
  `packages/model-runtime/src/core/openaiCompatible/imageOutputParams.ts:12-65`.
- Reference conversion: `core/contextBuilders/openai.ts:212-235` and
  `utils/imageToBase64.ts:58-92`; cache budgets
  `utils/referenceImageCache.ts:121-124`; data URI parsing
  `utils/uriParser.ts:10-33`.
- Image usage conversion: `core/usageConverters/openai.ts:211-233`.
- Response/request types: `packages/model-runtime/src/types/image.ts:1-47`;
  parameter schema `packages/model-bank/src/standard-parameters/index.ts:99-135,391-394`.

### Not implemented here

- Provider-specific image overrides (the 16 providers listed above), including
  Azure-specific request semantics, Google/Vertex layers, Qwen/xAI/Zhipu/etc.
- Video, music, TTS, ASR, ComfyUI workflows, and async image jobs.
- Reference image cross-request cache, pricing/cost calculation on usage, and
  generation tracing persistence (other layers own these).

## Speech runtime (TTS + ASR)

`SpeechRuntime` implements the OpenAI-compatible speech paths on top of the
same Layer 2B provider assembly, credentials, base URL priority, auth/extra
headers, SSRF guard, tracing, error mapping, and redaction used by the chat
`Invoker` and `ImageGenerator`:

```go
runtime, err := app.NewSpeechRuntime(app.SpeechOptions{
    Registry:           registry,           // nil loads embedded manifests
    CredentialResolver: credentialResolver, // optional
    SSRFClient:         ssrfClient,         // optional
    Tracer:             tracer,             // optional
    Limits:             app.SpeechLimits{}, // optional guardrails
})

// TTS: POST /audio/speech
tts, err := runtime.TextToSpeech(ctx, app.TextToSpeechPayload{
    Provider:    "openai",
    Model:       "gpt-4o-mini-tts",
    RequestModel: "gpt-4o-mini-tts", // optional upstream model override
    Input:       "hello",
    Voice:       "alloy",
    Params:      &app.TTSParams{Format: stringPtr("mp3"), Instructions: stringPtr("warm")},
    TokenBilled: boolPtr(true), // pricing hint -> stream_format=sse
    Credentials: model.Credential{APIKey: key},
})

// ASR: multipart POST /audio/transcriptions
asr, err := runtime.Transcribe(ctx, app.ASRPayload{
    Provider:    "openai",
    Model:       "whisper-1",
    File:        audioBytes,          // or FileURL: data:... / http(s)://...
    FileName:    "speech.mp3",
    Language:    "en",
    ResponseFormat: "verbose_json",
    Credentials: model.Credential{APIKey: key},
})
```

Every failure is a typed `*app.Error`. `TextToSpeechResponse` carries `Audio`
bytes, the effective `Format` (requested `params.format` or `mp3`), the
resolved `MIME` type, `Streamed`, and normalized `Usage`. `ASRResponse` carries
`Text` plus additive `Task`, `Language`, `Duration`, `Segments`, and `Usage`.

### TTS request mapping (`/audio/speech`)

Baseline source: `packages/model-runtime/src/core/openaiCompatible/textToSpeech.ts`
and `packages/model-runtime/src/types/tts.ts`.

| Payload field | Request JSON field | Notes |
| --- | --- | --- |
| `Input` | `input` | Required; empty input is rejected (`invalid_input`, additive guard) |
| `RequestModel` or `Model` | `model` | `RequestModel` is the mapped upstream model when set |
| `Params.Format` or default `mp3` | `response_format` | `DefaultTTSAudioFormat = mp3` |
| `Voice` | `voice` | Omitted for Fish Audio routes when empty, `"default"`, or `voiceIsDefault` |
| `Params.Speed` or legacy `Speed` | `speed` | `Params.Speed` wins via `ResolveTextToSpeechParams`; top-level `Speed` is the deprecated fallback |
| `Params.Instructions` | `instructions` | Included only when non-empty |
| `TokenBilled = true` | `stream_format: "sse"` | Mirrors `isTokenBilledTextToSpeech(pricing)`; token-billed models need `speech.audio.done` usage |
| `Params.Emotion`/`Pitch`/`Volume` | — | Not sent on `/audio/speech`; they are only validated by the Fish gateway schema |

Provider assembly reuses `Assembler.Resolve`/`Resolution.Build`: manifest and
model-override base URLs, model-override extra headers, auth schemes, extra
caller headers, KeyVaults decryption, traceparent injection, and the
`model.speech.text_to_speech` span (`provider`, `model`, `protocol`).

### TTS parameters, defaults and validation

- `ResolveTextToSpeechParams(payload)` merges the deprecated top-level `speed`
  into `params.speed` (`params.speed` wins) and does not inject the default
  format.
- Default format is `mp3`. Known formats are `mp3`, `opus`, `aac`, `flac`,
  `wav`, `pcm`; the response `Format` is the effective requested format (the
  baseline behavior), while `MIME` comes from the upstream `Content-Type`
  (`audio/x-wav -> audio/wav`, `audio/mp3 -> audio/mpeg`, charset stripped) with
  the format's canonical MIME as fallback.
- **Fish Audio gateway routes** are recognized when the provider is
  `fishaudio` or any model ID matches `fish-audio/<catalog>` (catalog IDs
  `s1`, `s2-pro`, `s2.1-pro`, `s2.1-pro-free`, `drama-3`, case-insensitive).
  A bare Fish-like ID on another provider is not treated as Fish.
  - Input cap: `FishAudioMaxInputCharacters = 4096` code points (Unicode code
    points, so CJK/emoji count as one); checked before any HTTP request.
  - Schema validation mirrors `validateTTSParams` for the Fish cards: directed
    models (`s2-pro`, `s2.1-pro`, `s2.1-pro-free`, `drama-3`) allow
    `instructions` up to 200 UTF-16 code units; `s1` rejects `instructions`;
    `format` accepts only `mp3, opus, wav, pcm`; `speed` must be `0.5..2`;
    `sampleRate` must be in `8000, 16000, 24000, 32000, 44100, 48000` and is
    always additionally rejected on the OpenAI-compatible gateway path
    ("is not supported through an OpenAI-compatible gateway; omit it");
    `emotion`, `pitch`, `volume` are unsupported. Errors are typed
    `invalid_input` with `ErrorType = provider_biz_error` and the baseline
    `Fish Audio <id>: params.<key> <reason>` message.
  - Billing: UTF-8 bytes of the Fish billed text (`[instructions] input` when
    `instructions` is non-empty), reported as `inputCharacters`.
- **MiniMax speech models** (`speech-*` or `minimax/speech-*`, matched on the
  routing or request model) bill a Han character as 2 and every other
  character as 1 (`CountMiniMaxTTSCharacters`). MiniMax provider-specific
  endpoint/schema validation belongs to the unimplemented override.
- Non-Fish/non-MiniMax models report code points (`CountTTSCharacters`).
- `validateTTSParams` model-card validation is only applied to Fish gateway
  routes in the baseline common path; OpenAI/MiniMax card validation belongs to
  their provider overrides and is not applied here. Boundaries are covered by
  tests (`s1` instructions, 200/201 instruction length, 0.4/0.5/2/2.5 speed,
  format enum, sampleRate gateway refusal, 4096/4097 characters).

### TTS response and SSE event contract

- **Binary response**: body is returned as `Audio`. Empty body is
  `speech_response_invalid`. MIME is resolved from `Content-Type`, falling
  back to the effective format's MIME.
- **SSE response** (`Content-Type` contains `text/event-stream`, requested or
  not):
  - Reads the body through a bounded reader (`Streamed = true`), tolerating
    arbitrary network chunking (tests split the stream at 1–7 bytes).
  - Lines starting with `data:` are parsed; empty data, `[DONE]`, non-data
    lines, and malformed JSON lines are ignored.
  - `speech.audio.delta` base64 chunks are decoded and concatenated in order.
    Malformed base64 is `speech_response_invalid`.
  - `speech.audio.done` marks completion and converts `usage`
    (`input_tokens`, `output_tokens`, optional `total_tokens` falling back to
    their sum) into `inputTextTokens`, `outputAudioTokens`,
    `totalInputTokens`, `totalOutputTokens`, `totalTokens`.
  - `type: "error"` or an `error` field maps through the manifest error mapping
    as `upstream_stream` (`stream_chunk_error` by default); messages/bodies are
    redacted. A `done` event is checked before `error`, matching the baseline.
  - Missing audio -> "Speech stream ended without audio"; missing done ->
    "Speech stream ended before speech.audio.done" (both
    `speech_response_invalid`).
- **Usage**: always reports `inputCharacters`; provider token usage is merged
  without dropping fields. When `TokenBilled` is true the MiniMax/Fish
  character override is skipped (baseline behavior), and a binary fallback
  (gateway ignoring `stream_format`) yields only `inputCharacters`. Pricing and
  `Cost` computation are not implemented in this layer (the `Cost` field is
  reserved), matching the image runtime gap.

### ASR request mapping (`/audio/transcriptions`)

Baseline source: `packages/model-runtime/src/core/openaiCompatible/index.ts:582-625`
(`transcribe`), `packages/model-runtime/src/types/asr.ts`, and
`usageConverters/openai.ts:236-278`.

- **Audio sources**: `File` bytes, a `data:<mime>;base64,...` `FileURL`, or an
  `http(s)://` `FileURL` fetched through `platform/ssrf` via the shared
  `fetchProtectedResource` helper (the same helper now backs image reference
  fetching). Exactly one source is required.
- **Audio guardrails**: per-input byte cap (default 25 MiB), response body cap
  (default 64 MiB), remote fetch timeout (default 30 s). SSRF-blocked audio
  returns `audio_reference_blocked`; parse/download/size/content-type/status/
  timeout failures return `audio_reference_failed`; both avoid echoing the URL.
- **MIME/type**: magic bytes are sniffed first (WAV, FLAC, Ogg, MP4/M4A, WebM,
  MP3, ADTS AAC), then a declared `ContentType`, then the filename extension
  (`.mp3`, `.wav`, `.flac`, `.ogg/.opus/.oga`, `.m4a/.mp4`, `.webm`, `.aac`,
  `.pcm/.l16`); an explicit unsupported `ContentType` is rejected rather than
  masked by the extension.
- **Multipart form**: `model` (`RequestModel` or `Model`), optional `language`,
  `prompt`, `response_format` (`json`, `srt`, `text`, `verbose_json`, `vtt`;
  omitted when empty), and `temperature` (validated `0..1`), plus the `file`
  part with the resolved filename (`FileName` -> URL basename -> `"audio"`) and
  content type.
- **Response**: JSON/verbose JSON returns `Text`, and additively `Task`,
  `Language`, `Duration`, `Segments`; plain `text`/`srt`/`vtt` bodies return as
  `Text`; a JSON string is accepted as `Text`; an explicit empty `text` is
  valid. Empty bodies, malformed JSON, or missing `text` are
  `speech_response_invalid`; a 2xx `error` envelope is `upstream_biz` mapped
  through the manifest.
- **Usage**: `convertOpenAITranscriptionUsage` mirrors the baseline: requires
  numeric `input_tokens`; `input_token_details.text_tokens` defaults to 0;
  `audio_tokens` defaults to `max(0, input_tokens - text_tokens)` (so unsplit
  gateway input bills as audio); missing `output_tokens` defaults to 0;
  `total_tokens` falls back to input + output; duration usage
  (`{type: "duration", seconds}`) yields no usage.
- **Errors**: capability/non-OpenAI/adapter/override gaps are
  `speech_unsupported`; empty input, source conflicts, invalid
  `responseFormat`/temperature are `invalid_input`; transport/cancel/upstream
  errors reuse `upstream_network`, `canceled`, and `upstream_http`/`upstream_biz`
  with the `model.speech.transcribe` span.

### Provider coverage and override gaps

- Generic TTS path: providers whose manifest has `capabilities.tts = true`
  and an OpenAI-family protocol, excluding the dedicated overrides below.
  Embedded manifest coverage: `openai`.
- Dedicated TTS override gaps (return `speech_unsupported` until implemented):
  `doubaospeech` (`createSpeech.ts`), `elevenlabs` (`createSpeech.ts`),
  `fishaudio` (`createSpeech.ts`), `google` (`createSpeech.ts`, Gemini native
  speech), `minimax` (`createSpeech.ts`, `t2a_v2`), `xiaomimimo`
  (`createSpeech.ts`, chat completions audio).
  Gateway Fish Audio/MiniMax *models* routed through generic providers still
  follow the common-path validation/billing rules above.
- Generic ASR path: providers with `capabilities.stt = true` and an
  OpenAI-family protocol, excluding dedicated overrides. Embedded manifest
  coverage: `openai`.
- Dedicated ASR override gaps: `google` (`providers/google/transcribe.ts`),
  `xiaomimimo` (`providers/xiaomimimo/createTranscription.ts`), and `azure`
  (`providers/azureOpenai/index.ts` deployment transcription client with
  `/deployments/{model}/audio/transcriptions` + `api-version`; listed because
  it is not the generic upload path).
- Dedicated adapter providers (`protocol = adapter`) are rejected with
  `speech_unsupported`.

### Speech limits and typed error kinds

| Limit | Default | Option |
| --- | --- | --- |
| TTS/ASR response body | 64 MiB | `Limits.MaxResponseBytes` |
| ASR audio input | 25 MiB | `Limits.MaxAudioBytes` |
| Remote ASR audio fetch timeout | 30 s | `Limits.FetchTimeout` |

New kinds: `speech_unsupported`, `speech_response_invalid`,
`audio_reference_blocked`, `audio_reference_failed`. Existing kinds
(`invalid_input`, `unknown_provider`, `credentials_missing`,
`credentials_invalid`, `ssrf_blocked`, `upstream_http`, `upstream_stream`,
`upstream_biz`, `upstream_network`, `canceled`) are reused. API keys are
redacted from error messages, bodies, stream error events, and causes.

### Speech baseline references

- TTS common path and SSE parsing:
  `packages/model-runtime/src/core/openaiCompatible/textToSpeech.ts:18-128`.
- TTS types and `resolveTextToSpeechParams`:
  `packages/model-runtime/src/types/tts.ts:9-57`.
- ASR common path: `packages/model-runtime/src/core/openaiCompatible/index.ts:582-625`;
  types `packages/model-runtime/src/types/asr.ts:4-53`.
- TTS usage / character-byte rules:
  `packages/model-runtime/src/core/usageConverters/tts.ts:14-157`.
- ASR usage conversion: `packages/model-runtime/src/core/usageConverters/openai.ts:236-278`.
- TTS formats/MIME, schemas and Fish constants:
  `packages/model-bank/src/standard-parameters/tts.ts:7-159` and
  `packages/model-bank/src/const/ttsParameters.ts:33-46,154-174,413-445`.
- Fish Audio card schemas: `packages/model-bank/src/aiModels/fishaudio.ts:29-97`.
- Override providers: `packages/model-runtime/src/providers/{doubaospeech,elevenlabs,fishaudio,google,minimax,xiaomimimo}/createSpeech.ts`,
  `providers/google/transcribe.ts`, `providers/xiaomimimo/createTranscription.ts`,
  `providers/azureOpenai/index.ts:263-340`.

### Not implemented in the speech runtime

- The six dedicated speech overrides above (and Azure deployment
  transcription), provider-specific request shapes/error codes, and
  model-ID mapping aliases beyond `RequestModel`.
- Pricing lookup and cost calculation (`Cost` stays unset), async generation
  jobs, DB persistence, API endpoints, and Video/Music/ComfyUI modalities.
- OpenAI/MiniMax model-card parameter validation (only the Fish gateway path
  runs `validateTTSParams` in the baseline common path).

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
- OpenAI-compatible image generation runtime (`ImageGenerator`): Images API
  generations/edits, chat-completions `:image` mode, reference image data
  URI/SSRF-protected URL conversion, usage normalization, and typed errors.
- OpenAI-compatible speech runtime (`SpeechRuntime`): TTS `/audio/speech`
  binary + SSE (`speech.audio.delta`/`speech.audio.done`/`[DONE]`/error),
  Fish Audio gateway validation and usage, MiniMax character billing, and ASR
  multipart `/audio/transcriptions` with data-URI/SSRF-protected audio sources,
  response formats, and usage conversion.

Gaps intentionally left for later layers:

- SigV4 signing, Google Vertex ADC, GitHub token exchange, and OAuth token
  refresh.
- Dedicated adapter providers (`adapter` protocol) such as generation, speech,
  image/video, and Copilot.
- Quota, rate-limit, credential store, and usage persistence implementations
  (only the ports exist here).
- Non-streaming response decoding and multimodal/embedding/video surfaces;
  the normalized streaming chat request, the OpenAI-compatible image runtime,
  and the OpenAI-compatible speech runtime are modeled.
- Provider-specific payload rewrites, model-ID mapping, retries/failover,
  pricing/cost calculation, prompt cache controls, and dynamic model catalogs.
- Provider-specific reasoning/tool quirks beyond what the protocol adapters
  already encode.
