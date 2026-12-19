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

4. Auth schemes `bearer`, `header`, `none`, `aws_sigv4`, `google_vertex`, and
   `github_token` are implemented. Unknown schemes still return
   `ErrorKindUnsupportedCredentials`; no scheme is ever downgraded to `none`.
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

| Manifest `auth_scheme` | Mapping                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ---------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `bearer`               | Primary/OpenAI-family request: `Authorization: Bearer <key>` on `ClientConfig.Headers`. Secondary cross-family engine: `ClientConfig.APIKey` lets the engine apply its native header.                                                                                                                                                                                                                                                                                                                      |
| `header`               | `<auth_header>: <auth_prefix><key>` on `ClientConfig.Headers`; the prefix is optional.                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `none`                 | No credentials required or sent; a supplied key is ignored.                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `aws_sigv4`            | Bedrock API key (`Credential.APIKey`) uses `Authorization: Bearer <key>`. Otherwise AWS SigV4 signs the final request after the adapter encodes the body, using `host`, `Content-Length`, `x-amz-date`, payload SHA-256, optional `x-amz-security-token`, region (default `us-east-1`), and service `bedrock`. The default endpoint is regional: `https://bedrock-runtime.{region}.amazonaws.com`.                                                                                                         |
| `google_vertex`        | User `Credential.APIKey` must be service-account JSON (RS256 JWT-bearer exchange); `Credential.AccessToken` bypasses exchange. Server ADC supports `service_account`, `authorized_user`, and `external_account` file/URL sources plus optional service-account impersonation. Tokens are cached and refreshed five minutes early. Project/region derive the Vertex host and `v1beta1/projects/{project}/locations/{location}/publishers/google` path; the final header is `Authorization: Bearer <token>`. |
| `github_token`         | A cached `BearerToken` with more than five minutes remaining is reused. Otherwise `OAuthAccessToken` (preferred) or `APIKey` is exchanged with `GET {GitHubTokenURL}` using `Authorization: Token <key>`, `Accept: application/json`, and `User-Agent: lobehub/2.3.9`. The returned token is cached until `expires_at` (five-minute eager refresh) and sent as `Authorization: Bearer <copilot token>`. 401/403 map to `invalid_github_copilot_token`/`permission_denied`.                                 |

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

### Provider authentication (`app/auth`)

`internal/domain/model/app/auth` owns the credential parsing, signing/token
exchange, and shared token cache used by `Resolution.Build`. `Build` performs
no network I/O; dynamic signing and token exchange run inside the wrapped
protocol adapter after the adapter encodes the request body. Caller
`ExtraHeaders` are re-applied after authentication so their documented highest
priority is preserved.

Injection points:

- `app.Options.Auth` / `app.Assembler.Auth` accepts an `auth.Manager` shared by
  all invocations. When nil, `app.New` builds one from `Options.HTTPClient` (or
  the SSRF-safe client), `Options.Now`, and `SSRFClient.ValidateURL`.
- `auth.Options` accepts `HTTPClient`, `ValidateURL`, `Now`, `VertexTokenURL`,
  `GitHubTokenURL`, `VertexADCJSON`/`VertexADCFile`, and
  `VertexProject`/`VertexLocation`. Token endpoints and clocks are therefore
  fakeable without external network access.
- `RouterRuntime.Options.Auth` forwards the same manager when its default
  invoker is constructed.

Baseline references:

- Bedrock credentials/API-key precedence:
  `packages/model-runtime/src/providers/bedrock/index.ts:96-143`.
- Vertex service-account validation, project/location derivation, region
  safety, and ADC loading:
  `apps/server/src/modules/ModelRuntime/index.ts:434-498`,
  `packages/model-runtime/src/providers/vertexai/index.ts:19-50`, and
  `google-auth-library` credential clients.
- GitHub Copilot token exchange/cache and 401/403 semantics:
  `packages/model-runtime/src/providers/githubCopilot/index.ts:32-128,159-176`.

Remaining unsupported behavior in this layer:

- Vertex GCE metadata-server and gcloud well-known-file discovery,
  `external_account_authorized_user`, and external-account
  executable/certificate/AWS subject-token sources are rejected; the supported
  ADC sources are service\_account, authorized\_user, and external\_account with
  file/URL subject tokens.
- Vertex chat still rejects a plain `Credential.APIKey` with
  `invalid_vertex_credentials`, matching the baseline user-credential path.
  The image override keeps its existing express API-key mode separately.
- The embedded `githubcopilot` manifest remains `protocol = "adapter"` and is
  still rejected by the generic chat resolver until a dedicated Copilot
  adapter implements its model-specific protocol selection, tool limits, and
  retry/quota behavior. The `github_token` scheme itself is implemented and
  verified through protocol-engine manifests.
- OAuth access-token refresh for providers outside Copilot and Vertex remains
  owned by later provider-specific work.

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

| Stage                        | Behavior                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| ---------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Tracing`                    | Starts a span named `model.invoke` with attributes `provider`, `model`, and (after resolution) `protocol`. Records a sanitized error and `ErrorKind`/`ErrorType`/HTTP status on failure. Injects `traceparent` into the outbound request during ProtocolInvoke using `platform/telemetry.InjectTraceparent` with a TraceContext fallback.                                                                                                                  |
| `QuotaCheck`                 | Calls `model.QuotaChecker.Check`. A rejection returns `ErrorKindQuotaExceeded` and no later stage runs. A nil checker is a pass-through.                                                                                                                                                                                                                                                                                                                   |
| `KeyVaultsDecrypt`           | Resolves `model.Credential`: injected `CredentialResolver` first, otherwise `platform/crypto.GetUserKeyVaults` on `InvokeInput.EncryptedKeyVaults`, then overlays inline `InvokeInput.Credentials` field by field. Decryption/resolver failures return `ErrorKindCredentialsInvalid`; a missing key for `bearer`/`header` returns `ErrorKindCredentialsMissing`. Builds the final `Assembly` (credentials, base URL, adapter, request).                    |
| `SSRFGuard`                  | Validates the resolved base URL with `platform/ssrf` before RateLimit/Invoke, and re-validates the built request URL before sending. Rejections return `ErrorKindSSRFBlocked` and no HTTP request is made. By default requests are sent through the `ssrf.Client`; an injected `HTTPClient` still passes through the same validation.                                                                                                                      |
| `RateLimit`                  | Calls `model.RateLimiter.Allow`. A rejection returns `ErrorKindRateLimited` and no HTTP request is made. A nil limiter is a pass-through.                                                                                                                                                                                                                                                                                                                  |
| `ProtocolInvoke`             | Builds the request with the adapter's `BuildRequest`, injects `traceparent`, validates/sends it, closes the response body unconditionally, and decodes 2xx streams with `DecodeResponse`. Non-2xx responses go through `protocol.DecodeHTTPError` and then manifest `error_mapping`. In-stream `protocol.Error` events are emitted (redacted) and also returned as a typed error. Context cancellation aborts the request and returns `ErrorKindCanceled`. |
| `UsageExtract & AsyncRecord` | Captures the last `protocol.Usage` event seen (if any), then dispatches `UsageRecorder.Record` asynchronously exactly once for a reached ProtocolInvoke stage, whether the invocation succeeded, failed, or was canceled.                                                                                                                                                                                                                                  |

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

| Port                 | Method                                                | Used by                      |
| -------------------- | ----------------------------------------------------- | ---------------------------- |
| `QuotaChecker`       | `Check(ctx, QuotaCheckRequest) error`                 | `QuotaCheck`                 |
| `CredentialResolver` | `Resolve(ctx, CredentialRequest) (Credential, error)` | `KeyVaultsDecrypt`           |
| `RateLimiter`        | `Allow(ctx, RateLimitRequest) error`                  | `RateLimit`                  |
| `UsageRecorder`      | `Record(ctx, UsageRecord) error`                      | `UsageExtract & AsyncRecord` |

`model.Credential` adds zero-value-compatible fields for provider-specific
auth: `AccessKeyID`, `SecretAccessKey`, `SessionToken` (Bedrock SigV4),
`OAuthAccessToken`, `BearerToken`, and `BearerTokenExpiresAt` (GitHub
Copilot). `resolveCredentialValues` maps the matching keyVaults keys
(`accessKeyId`, `secretAccessKey`, `sessionToken`, `oauthAccessToken`,
`bearerToken`, and millisecond `bearerTokenExpiresAt`) and applies inline
overrides field by field.

Cross-domain access rule: other bounded contexts import only
`github.com/hardy-one/lobehub-native/internal/domain/model` and these port
types. They must not import `model/app`, `model/api`, or `model/store`.
`model/core` remains I/O-free; this package lives in `model/app` and assembles
platform I/O.

## Typed errors

| Kind                      | Meaning                                                                                                                          |
| ------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `invalid_input`           | Missing provider/model/emit, bad API mode, invalid header/base URL, adapter request construction failure                         |
| `unknown_provider`        | Provider ID absent from the registry                                                                                             |
| `unsupported_protocol`    | Invalid engine, `adapter` manifest, or protocol outside `protocol`/`supported_protocols`                                         |
| `unsupported_credentials` | Unknown auth scheme                                                                                                              |
| `quota_exceeded`          | `QuotaChecker` rejection                                                                                                         |
| `credentials_missing`     | Missing API key for `bearer`/`header`, AWS key pair for SigV4, Vertex service-account/ADC/token credentials, or GitHub OAuth/PAT |
| `credentials_invalid`     | Resolver/decryption failure, malformed scheme credentials, or token-exchange failure; normalized `ErrorType` is preserved        |
| `ssrf_blocked`            | SSRF policy validation rejection; `errors.Is(err, ssrf.ErrBlocked)` works                                                        |
| `rate_limited`            | `RateLimiter` rejection                                                                                                          |
| `upstream_http`           | Non-2xx provider response with status and normalized error type                                                                  |
| `upstream_stream`         | In-stream provider error or stream decode failure                                                                                |
| `upstream_network`        | Transport error before a response                                                                                                |
| `canceled`                | Context cancellation or deadline; `errors.Is(err, context.Canceled)` works                                                       |
| `music_unsupported`       | Provider/path not served by the fal music runtime                                                                                |
| `music_response_invalid`  | 2xx music response malformed/incomplete (bad JSON, missing request id, oversized body)                                           |

## Security

- API keys are only placed in the configured auth header or the engine's
  native auth field; they are never span attributes or log fields.
- AWS secret/session keys, Google service-account/ADC material and exchanged
  tokens, and GitHub OAuth/cached/Copilot tokens are treated as secrets.
  Error messages, raw upstream bodies, in-stream error events, span
  error records/status descriptions, and usage-recorder failure logs are
  redacted with every known credential and outgoing auth-header token before
  being surfaced.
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
    FalQueueBaseURL:    "",                 // optional fal queue override
    FalModelsAPIURL:    "",                 // optional fal catalog override
    VertexTokenURL:     "",                 // optional Vertex OAuth token URL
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

Dispatch order in `ImageGenerator.CreateImage`:

1. Resolve the manifest and run the **dedicated provider override** for the
   fifteen providers that ship an independent baseline `createImage.ts` or
   inline `createImage` implementation (`azure`, `bfl`, `fal`, `google`,
   `hunyuan`, `minimax`, `qwen`, `replicate`, `siliconcloud`, `stepfun`,
   `vertexai`, `volcengine`, `wenxin`, `xai`, `zhipu`), plus `comfyui`
   (`image_override_comfyui.go`), whose baseline `createImage` forwards to the
   ComfyUI workflow service. Overrides reuse credentials, base URL priority,
   headers, SSRF validation, tracing, and redaction through the shared helpers
   (or the ComfyUI-specific adapter documented below).
2. Generic OpenAI-compatible providers continue through the original path:
   - **Chat image mode** is selected when `Model` ends with `:image`. The
     manifest must advertise `capabilities.image_output` or
     `capabilities.image_generation` and an OpenAI-compatible protocol.
     `imageUrl` is rejected ("Chat image models take reference images in
     imageUrls, not imageUrl."); only `imageUrls` is accepted. References
     become data URIs (remote URLs are downloaded through the SSRF guard), and
     the request is `POST /chat/completions` with `stream: false`, one `user`
     message containing a `text` part followed by `image_url` parts.
   - **Images mode** is selected otherwise. The manifest must advertise
     `capabilities.image_generation`. The protocol must be OpenAI-compatible
     (`openai_chat`/`openai_responses`); `adapter` and other protocols return
     `ErrorKindImageUnsupported`. No reference images -> JSON
     `POST /images/generations`; at least one reference image -> multipart
     `POST /images/edits`.
3. Unknown provider -> `ErrorKindUnknownProvider`. Missing provider/model/prompt,
   conflicting references, GIF edit, too many references -> `ErrorKindInvalidInput`.

Provider coverage in the embedded manifests:

- Dedicated provider overrides (implemented in `image_override_*.go`):
  `azure`, `bfl`, `fal`, `google`, `hunyuan`, `minimax`, `qwen`, `replicate`,
  `siliconcloud`, `stepfun`, `vertexai`, `volcengine`, `wenxin`, `xai`,
  `zhipu`.
- Generic Images + chat path (manifest `image_generation = true`,
  OpenAI-compatible protocol): `aihubmix`, `giteeai`, `lobebase`, `magpie`,
  `openai`, `sensenova`.
- Chat-only image output (`image_output = true`, `image_generation = false`),
  usable only with `:image`: `openrouter`, `zenmux`.
- Dedicated ComfyUI workflow adapter: `comfyui` (`protocol = adapter`,
  `auth_scheme = none`; ComfyUI keyVaults supply baseURL and auth).
- Dedicated adapter providers (`protocol = adapter`) without an override are
  rejected.

### Dedicated provider override mapping

All overrides are offline-testable HTTP paths using the shared assembly
contract (`Provider`, `Model`, `RequestModel`, `Credentials`,
`EncryptedKeyVaults`, `ExtraHeaders`, `UserID`, `WorkspaceID`, `Attempt`).
`ImageOptions.ModelIDMapping` mirrors the baseline channel `modelIdMapping`
option; `RequestModel` wins over mapping for the upstream model. Extra headers
are applied last and validated before any request.

| Provider       | Request path / transport                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Special semantics                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | Baseline                                                                                                                                                                                                                                                                                                                                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `azure`        | Base URL normalized to `{origin}/openai/v1` (existing path replaced when any segment is `openai`); generation `POST /images/generations` JSON, edit `POST /images/edits` multipart; Bearer auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | `modelIdMapping` applied; body spread from params with `n:1` default, `imageUrl`/single `imageUrls` (truthy) converted to one `image` file or multiple `image[]` files through SSRF-safe reference resolution, `size:"auto"` removed, `applyImageOutputParams` GIF rules (`gif` edits rejected, non-GIF drops frame fields, GIF drops `size`), edit `input_fidelity:"high"` for \`^gpt-image-1(?:$                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | \[-.])`(including dated snapshots and mini; caller`InputFidelity`wins); JSON generation strips`image`; response `data\[0].b64\_json`-> data URI MIME from response/requested`output\_format`-> PNG, or`data\[0].url`; no usage/width/height returned; non-2xx mapped through the shared OpenAI protocol error decoder; malformed/empty data -> `image\_response\_invalid\`                                 | `providers/azureOpenai/index.ts:303-445`; `core/openaiCompatible/imageOutputParams.ts:12-65`; `core/contextBuilders/openai.ts:212-235` |
| `bfl`          | `POST {base}/v1/flux-dev` / `flux-pro` / `flux-pro-1.1` / `flux-pro-1.1-ultra` / `flux-kontext-pro` / `flux-kontext-max`; `GET polling_url`; `x-key` auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | `aspectRatio`->`aspect_ratio`, `cfg`->`guidance`; defaults `output_format=png`, `safety_tolerance=6`, `raw=true` for ultra; `imageUrl`->`image_prompt` raw base64, up to 4 `imageUrls`->`input_image(_2..4)` via SSRF-safe fetch; async poll `Ready`/`Error`/`Content Moderated`/`Request Moderated`/`Task not found`; unsupported model -> `model_not_found`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | `providers/bfl/createImage.ts:16-272`; `providers/bfl/types.ts:96-103`                                                                                                                                                                                                                                                                                                                                     |
| `fal`          | Queue flow matching `fal.subscribe`: submit `POST {queue}/{endpoint}`, poll `GET {queue}/{appId}/requests/{id}/status?logs=0` until `COMPLETED`, then result `GET {queue}/{appId}/requests/{id}`; default queue `https://queue.fal.run`, `Key` auth; `appId` is the first two endpoint segments (`workflows`/`comfy` namespaces keep their prefix)                                                                                                                                                                                                                                                                                                                                                                                                                 | Endpoint resolution: bare/legacy ids get `fal-ai/`; `seedream`, `hunyuan-image`, `qwen-image-3` one-card families append `/edit` or `/text-to-image` from `imageUrls` presence; `nano-banana` appends `/edit` with refs; `image_url`, `image_urls`, `num_inference_steps`, `guidance_scale`, `image_size`, `aspect_ratio` renames; defaults `enable_safety_checker=false`, `num_images=1`, `acceleration=high` for `fal-ai/flux/krea`; `1K`/`2K` resolution tiers on `alibaba/qwen-image-3/` convert ratio+resolution into a 16px-aligned `image_size` (16px multiples, 2048 max side); `width`+`height` become `{width,height}` `image_size` and remove width/height (baseline's `size` conflict check is unreachable after the `size`->`image_size` rename, so width/height win); built-in model-bank endpoints skip catalog lookup, other endpoints fetch `GET https://api.fal.ai/v1/models?endpoint_id=...&expand=openapi-3.0` (1h cache) and apply `CoerceFalInput` (drop undeclared fields, number->string enum coercion), falling back to uncoerced input on catalog failure; response `images[0] ?? image` (`url`, optional `width`/`height`); 401 -> `invalid_api_key`, 422 `content_policy_violation` -> `provider_biz_error` with the clean content-policy message, other failures -> `provider_biz_error` | `providers/fal/index.ts:45-105,186-275`; `providers/fal/endpoint.ts:1-63`; `providers/fal/schema.ts:91-114,356-381`; `providers/fal/catalog.ts:197-229`; `@fal-ai/client` queue submit/status/result                                                                                                                                                                                                       |
| `google`       | Routing model ends `:image`: `POST {base}/v1beta/models/{model}:generateContent`; otherwise Imagen `POST {base}/v1beta/models/{model}:predict`; `x-goog-api-key`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Chat path sends the image-generation/layer contract prompts, `systemInstruction`, `responseModalities:["TEXT","IMAGE"]`, `imageConfig` (`aspectRatio` unless `auto`, `imageSize`), `thinkingConfig` (ignored for Gemini 3 Pro image), inline reference parts (max 10), layer decomposition (`imageTask=layers`, `<layer_count>`, non-thought parts -> `layers`), thought-image fallback, Google usage normalization, content-policy/text-only/no-image classification (`provider_content_policy_violation`, `provider_no_image_generated`, `reasonCode`, `providerReason`); Imagen path sends `instances[0].prompt` + `parameters.sampleCount=1/aspectRatio` and reads `predictions[0].bytesBase64Encoded` (also accepts `generatedImages` fallback) -> `data:image/png;base64,...`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | `providers/google/createImage.ts:30-515`; `providers/google/index.ts:392-404`                                                                                                                                                                                                                                                                                                                              |
| `hunyuan`      | Lite (`hy-image-lite` in model): `POST {base}/api/image/lite`; otherwise `POST {base}/api/image/submit` then poll `POST {base}/api/image/query` with `{model,id}`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Default base `https://tokenhub.tencentmaas.com/v1`; resolution `width:height` -> `size` with `x`->`:` -> `1024:1024`; `images` from `imageUrls` or `[imageUrl]`; `promptExtend`->`revise` (1/0), `watermark`->`logo_add` (1), `seed`; lite adds `rsp_img_type=url` and returns directly; async query status `completed`/`failed`/missing status handling                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | `providers/hunyuan/createImage.ts:36-278`                                                                                                                                                                                                                                                                                                                                                                  |
| `minimax`      | `POST {base}/image_generation`; Bearer auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Body `aspect_ratio` (when set), `model` (mapped), `n:1`, `prompt`, `aigc_watermark` default false, `prompt_optimizer` default false, optional `seed` (0 kept), `subject_reference` from `imageUrls`; response checks `base_resp.status_code` and `data.image_urls[0]`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | `providers/minimax/createImage.ts:10-116`                                                                                                                                                                                                                                                                                                                                                                  |
| `qwen`         | Base strips `/compatible-mode/v1` (default `https://dashscope.aliyuncs.com`); legacy \`POST /api/v1/services/aigc/{text2image                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | image2image}/image-synthesis`; default async `POST /api/v1/services/aigc/image-generation/generation`; sync-only `POST /api/v1/services/aigc/multimodal-generation/generation`; poll `GET /api/v1/tasks/{id}\`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Async routes send `X-DashScope-Async: enable`; model regex tables select legacy/async/sync and image-required models; parameters `n:1`, `seed`, `size` (`w*h`, default `1024*1024`), `aspect_ratio`, `resolution`, `prompt_extend`, `watermark`; legacy image2image requires image; sync multimodal content order (`image` prepended to `text`); task polling retries consecutive query errors (default 3) | `providers/qwen/createImage.ts:11-444`                                                                                                 |
| `replicate`    | Default base `https://api.replicate.com/v1` (custom `Credentials.BaseURL` used verbatim); unversioned model `POST /models/{owner}/{name}/predictions`, `owner/name:version` `POST /predictions` with `version`; Bearer auth, `User-Agent: lobehub/2.3.9`, `Prefer: wait`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Explicit input mapping: `prompt` omitted for models containing `redux`; `imageUrl` maps to `redux_image` (redux), `control_image` (canny/depth), `image` (fill/generic); private/loopback `.local` or unparseable `imageUrl` is fetched through the protected SSRF fetcher (100 MiB cap), uploaded as multipart `POST /files` (`content` bytes + `metadata` `{}`), 4xx aborts, other upload failures fall back to `data:application/octet-stream;base64,...`, public/data URLs pass through; `width`+`height` kept except Flux converts to `aspect_ratio` (`1:1`/`16:9`/`9:16` from dimensions) and drops dimensions unless the model contains `fill`; `cfg`->`guidance_scale`; `steps`->`num_inference_steps` except canny/depth/fill use `steps`; `seed`; `imageUrls`/`Extra` ignored; no baseline `modelIdMapping` (only Go `RequestModel` override); response status `starting` polls `GET /predictions/{id}` at 500ms until terminal, `failed` -> `Prediction failed: ...`, output array/string extraction with baseline messages (`Replicate returned empty array`, `Unexpected output format...`, `Expected URL string...`), request width/height echoed; message-based manifest error mapping (`authentication`/`API token` -> `invalid_api_key`, `not found` -> `model_not_found`)                           | `providers/replicate/index.ts:92-324,379-420`; `node_modules/replicate/lib/{predictions,util,response}.js`                                                                                                                                                                                                                                                                                                 |
| `siliconcloud` | `POST {base}/images/generations`; Bearer auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | Maps `negativePrompt`->`negative_prompt`, `size`->`image_size`, `n`->`batch_size`, `steps`->`num_inference_steps`, `cfg`->`guidance_scale` for `kolors` models else `cfg`; `imageUrl`/`imageUrls` converted to data URIs (`image`, plus `image2`/`image3` for `Qwen/Qwen-Image-Edit-2509`); response `images[0].url`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | `providers/siliconcloud/createImage.ts:13-139`                                                                                                                                                                                                                                                                                                                                                             |
| `stepfun`      | `POST {base}/images/generations`, `/images/edits`, or `/images/image2image`; Bearer auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Body `model`, `n:1`, `prompt`, `response_format:url`, optional `cfg_scale`/`seed`/`size`/`steps`; `step-image-edit-2` adds `text_mode:true`; `imageUrl` selects edits (or `image2image` for `step-1x-medium` with `source_url` + `source_weight:0.5`); response `data[0].url`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | `providers/stepfun/createImage.ts:22-105`                                                                                                                                                                                                                                                                                                                                                                  |
| `vertexai`     | Vertex AI `v1beta1` base derived from project/location (`https://aiplatform.googleapis.com` for `global` or express API-key mode, `https://{location}-aiplatform.googleapis.com`, `https://aiplatform.{us,eu}.rep.googleapis.com`), custom `Credentials.BaseURL` overrides host/path prefix; routing model ends `:image`: `POST {base}/v1beta1/projects/{project}/locations/{location}/publishers/google/models/{model}:generateContent` (express: `.../v1beta1/publishers/google/models/{model}:generateContent`), otherwise Imagen `...:predict`; service-account JSON -> RS256 JWT exchange at `https://oauth2.googleapis.com/token` (Bearer token, cached; inline `Credentials.AccessToken` bypasses exchange), plain API key -> `x-goog-api-key` express mode | Mirrors `LobeVertexAI.initFromVertexAI` + `google/createImage.ts`: service-account JSON requires `type=service_account`, `client_email`, `private_key`, `project_id`; project from `Credential.Project`/keyVaults `project` else `project_id`; location from `Credential.Region`/keyVaults `region` else `global` validated `[a-z0-9-]+`; invalid credentials -> `invalid_vertex_credentials`; shares Google chat prompt/contract, `systemInstruction`, `responseModalities`, `imageConfig` (`aspectRatio` unless `auto`, `imageSize`), `thinkingConfig` (ignored for Gemini 3 Pro image), inline references (max 10), layer decomposition, thought-draft skip/fallback, Google usage normalization and content-policy/no-image classification; layer decomposition on Vertex additionally sends `generationConfig.imageConfig.imageOutputOptions.mimeType=image/png` (Google omits it); Imagen sends `instances[0].prompt` + `parameters.sampleCount=1/aspectRatio` and reads `predictions`/`generatedImages` bytes -> PNG data URI                                                                                                                                                                                                                                                                                  | `providers/vertexai/index.ts:19-50`; `providers/google/createImage.ts:30-515`; `providers/google/index.ts:392-404`; `apps/server/src/modules/ModelRuntime/index.ts:440-498`                                                                                                                                                                                                                                |
| `volcengine`   | `POST {base}/images/generations`; Bearer auth + `User-Agent: lobehub/2.3.9`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | `cfg`->`guidance_scale`, `imageUrl`/`imageUrls`->`image`; `size` strips width/height, width+height -> `WxH`; `watermark` default false; `webSearch`->`tools:[{type:web_search}]`; `promptExtend` (not `off`)->`optimize_prompt_options.mode`; response `data[0]`: `b64_json` (`image/jpeg`) preferred over `url`, `size` `WxH` extracted to width/height                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | `providers/volcengine/createImage.ts:15-145`                                                                                                                                                                                                                                                                                                                                                               |
| `wenxin`       | `POST {base}/musesteamer/images/generations`, `/ernie-image/images/generations`, or `/images/edits` / `/images/generations`; Bearer auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Route selection by model prefix and image presence; body `model`, `prompt` (empty allowed), optional `image` (`imageUrls` or `imageUrl`), `seed`, `size` (`widthxheight` over `size`), `steps`, `feature:"variation"` for `ernie-irag-edit`, `prompt_extend`, `watermark`; response `data[0].url`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | `providers/wenxin/createImage.ts:24-118`                                                                                                                                                                                                                                                                                                                                                                   |
| `xai`          | `POST {base}/images/generations` or `/images/edits`; Bearer auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Generation sends `aspect_ratio` (including `auto`), `resolution`, `quality`; edit sends `image:{type:image_url,url}` (or `images` array) and omits `aspect_ratio`; response `data[0].url`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | `providers/xai/createImage.ts:64-158`                                                                                                                                                                                                                                                                                                                                                                      |
| `zhipu`        | `cogview*` sync `POST {base}/images/generations`; otherwise async `POST {base}/async/images/generations` then `GET {base}/async-result/{id}`; Bearer auth                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | `modelIdMapping` applied to body model; `resolution`->`quality`; `size` or `widthxheight`; `watermark_enabled` default false; poll `task_status` `SUCCESS`/`FAIL` and `image_result[0].url`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | `providers/zhipu/createImage.ts:100-166`                                                                                                                                                                                                                                                                                                                                                                   |

Shared override helpers live in `image_override_common.go`:
`setupImageOverride` / `setupImageOverrideWithDefaults` (credential resolution,
base URL priority, provider fallback base URL after credential resolution for
fal/Vertex AI, header merge, SSRF check), `executeImageOverrideRequest`
(final-URL SSRF validation, cancellation/network mapping),
`readImageOverrideResponse` (response body cap `ImageOptions.MaxResponseBytes`,
default 64 MiB), `newImageOverrideError`
(status/code/type/request-id/body/redaction), `imageParamsRawMap`, and the
reference conversion helpers (`imageReferenceRawBase64`,
`imageReferenceDataURI`, `imageReferenceInlineData`) that reuse
`resolveReferenceImage` / `fetchProtectedResource`. Async polling is shared by
`image_override_poll.go` (`ImagePollingOptions`: default 500ms initial, 5s max,
1.5x backoff, 3 consecutive failures; Hunyuan overrides 5 failures/60 retries,
Zhipu uses constant backoff). Provider-specific extension options:
`ImageOptions.FalQueueBaseURL` / `FalModelsAPIURL` / `LoadFalInputSchema`
(fal queue/catalog/schema overrides; schema cache 1h per generator) and
`ImageOptions.VertexTokenURL` (Vertex OAuth token endpoint override; token
cache per generator). Vertex AI also uses `model.Credential.Project` and
`model.Credential.Region` (populated from KeyVaults `project`/`region`).

### ComfyUI adapter (LOBE-674)

`comfyui` is dispatched by `dispatchImageOverride` before the adapter/protocol
gate, so it no longer returns `ErrorKindImageUnsupported`; there are no
remaining image override gaps. The adapter constructs per request (no shared
mutable state, concurrency-safe): `comfyui.NewClient` →
`NewModelResolverService` → `NewWorkflowBuilderService` → `NewImageService`
and calls `ImageService.CreateImage` directly instead of the baseline internal
`/webapi/create-image/comfyui` hop. This trades a per-request
`GET /system_stats` and `/object_info` fetch for the 5-minute connection cache
and 60-second resolver cache living inside the request; a config-keyed bounded
client cache could recover that cost later.

**Credential resolution.** `model.Credential` gains additive
`AuthType`/`Username`/`Password`/`CustomHeaders` fields and
`resolveCredentialValues` reads `authType`, `username`,
`password`, and `customHeaders` from decrypted keyVaults; inline
`Credentials` override vaults field-by-field (non-empty string / non-empty
map). Base URL priority is: manifest model override → keyVaults/inline
`BaseURL` → `COMFYUI_DEFAULT_URL` → manifest `default_base_url`
(`http://localhost:8188`) → `ComfyUIDefaults.BaseURL`. Existing
chat/image/speech/video/music credential semantics are unchanged.

| Auth type                | Required fields           | Headers                                      |
| ------------------------ | ------------------------- | -------------------------------------------- |
| `none` (default/unknown) | —                         | none                                         |
| `basic`                  | `username`, `password`    | `Authorization: Basic base64(user:password)` |
| `bearer`                 | `apiKey`                  | `Authorization: Bearer <apiKey>`             |
| `custom`                 | non-empty `customHeaders` | each custom header                           |

`ComfyUIAuthHeaders` exposes the same `getAuthHeaders()` resolution without
network I/O for callers downloading a returned `/view` URL. Custom headers are
validated (header-name token, no CR/LF/NUL) and bounded (64 headers, 16 KiB
total). `ExtraHeaders` (validated like other overrides) and `traceparent` are
applied after auth headers on `/system_stats`, `/prompt`, `/history`, `/view`,
and uploads, but never on user-supplied reference-image downloads (no ComfyUI
credentials leave to the reference host).

**Parameter mapping** (`ImageParams` → `comfyui.WorkflowBuildParams`):
`Prompt`, `NegativePrompt` (accepted; baseline SD builders ignore it),
`Width`/`Height`, `Steps`, `CFG`, `Seed`, `Strength`, `ImageURL`/`ImageURLs`
(first effective reference is fetched, resized, uploaded, and replaces the
ComfyUI filename), `SamplerName`, `Scheduler`, `AspectRatio` (accepted;
baseline builders do not inject it), and B-only `cfgScale`/`denoise`/
`inputImage` via `Params.Extra`. `Model` is passed directly as
`CreateImagePayload.Model` (B strips one `comfyui/` prefix);
`RequestModel`/`ModelIDMapping` are not applied (the baseline ComfyUI runtime
has no model mapping). Unmapped image fields (`Size`, `Quality`,
`OutputFormat`, `N`, `ResponseFormat`, `InputFidelity`, …) are ignored like the
baseline builders. The reference guardrails reuse `ReferenceLimits.MaxImageBytes`
(20 MiB default) and `MaxResponseBytes` (64 MiB default) for output/response
caps; cancellation and deadlines propagate through the B transport and poll
loop.

**Response mapping.** `comfyui.CreateImageResponse` → `ImageURL` (B's
`{baseURL}/view?...` path; if a response ever carries `ImageData` without a URL
it becomes a size-checked `data:<mime>;base64,...`), `Width`/`Height` (decoded
output dimensions), `ModelUsage`/`Layers` (nil/empty for ComfyUI; converted
when present). B's `PromptID`/`Usage` are internal because the baseline
`CreateImageResponse` has no such fields.

**Error mapping** (`comfyui.RuntimeError` → `*app.Error`):

| ComfyUI RuntimeErrorType                                                              | `ErrorKind`               | `ErrorType`                         |
| ------------------------------------------------------------------------------------- | ------------------------- | ----------------------------------- |
| `InvalidProviderAPIKey` (with status)                                                 | `upstream_http`           | `invalid_api_key`                   |
| `PermissionDenied` (with status)                                                      | `upstream_http`           | `permission_denied`                 |
| `ModelNotFound`, `ComfyUIModelError`                                                  | `upstream_biz`            | `model_not_found`                   |
| `InvalidComfyUIArgs`                                                                  | `invalid_input`           | `provider_biz_error`                |
| `ProviderContentPolicyViolation`                                                      | `upstream_biz`            | `provider_content_policy_violation` |
| `ComfyUIServiceUnavailable` (network)                                                 | `upstream_network`        | `provider_network_error`            |
| `ComfyUIServiceUnavailable` (HTTP ≥500)                                               | `upstream_http`           | `provider_biz_error`                |
| `ComfyUIWorkflowError`/`ComfyUIUploadFailed`/`ComfyUIBizError` (HTTP)                 | `upstream_http`           | `provider_biz_error`                |
| `EMPTY_RESULT`/`IMAGE_TOO_LARGE`/`RESPONSE_TOO_LARGE`/output-image `INVALID_RESPONSE` | `image_response_invalid`  | `provider_biz_error`                |
| other `ComfyUIBizError`/workflow/upload errors                                        | `upstream_biz`            | `provider_biz_error`                |
| direct reference URL blocked                                                          | `image_reference_blocked` | `provider_biz_error`                |
| base URL/redirect SSRF block                                                          | `ssrf_blocked`            | `provider_biz_error`                |
| reference fetch/decode failure                                                        | `image_reference_failed`  | `provider_biz_error`                |
| `context.Canceled`/`DeadlineExceeded`                                                 | `canceled`                | —                                   |

`StatusCode`, `Code` (body `code`), `Message` (ComfyUI message), `UpstreamType`
(body `error.type`), `ProviderReason` (exact `ComfyUI…` type), and
`ReasonCode` (B internal reason such as `EMPTY_RESULT`/`MODEL_NOT_FOUND`) are
preserved and redacted. Cancellation/deadline wins first and unwraps
`context.Canceled`/`context.DeadlineExceeded`; SSRF/reference classification
runs before B error types. Per baseline, any non-2xx `/system_stats`
connection failure maps to `InvalidProviderAPIKey` even for 403/500 (the
connection service emits `CONNECTION_FAILED`); response-body status mapping
applies on `/prompt`, `/history`, and `/view` (`403 → permission_denied`,
`5xx → ComfyUIServiceUnavailable`). A `ComfyUIBizError` without an HTTP status
or matching reason is `upstream_biz`. Secrets (API key, password, custom
header values, Basic/Bearer header) and the base/reference URL/host are added
to redaction lists so errors, causes, and `model.image.generate` span
error/status attributes do not leak them. `BaseURL`/reference URLs are
SSRF-validated before the client is created; B re-validates every request and
redirect hop, and reference downloads never forward credentials or extra
headers. Span attributes add `protocol=adapter` and `comfyui.auth_type`;
`traceparent` is propagated on all requests.

Baseline references:
`packages/model-runtime/src/providers/comfyui/index.ts:15-67,71-145`
(baseURL/getAuthHeaders/createImage), `utils/comfyuiErrorParser.ts:1-292`,
`apps/server/src/routers/lambda/comfyui.ts:29-66`,
`apps/server/src/services/comfyui/core/imageService.ts:42-160`,
`packages/types/src/user/settings/keyVaults.ts:52-59`,
`core/comfyUIAuthService.ts:27-145`, `core/comfyUIClientService.ts:98-199`.

Known differences / not done: no `/webapi/create-image/comfyui` HTTP/Connect
route, no `cmd/lobe-core` assembly, no UI/DB/billing/async task integration
(later tasks); B uses HTTP polling rather than WebSocket previews; local
reference/output handling uses Go's PNG/JPEG/GIF codecs rather than `sharp`.
`apps/server` connection errors deliberately keep the baseline
`InvalidProviderAPIKey` classification for non-2xx `/system_stats`.

### Parameter mapping (Images mode)

Source of truth: `packages/model-runtime/src/core/openaiCompatible/createImage.ts:30-170`
and `imageOutputParams.ts:12-65`.

| `ImageParams` field                                                                                                                                                                                             | Images API field    | Notes                                                                                                                                                                 |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `prompt`                                                                                                                                                                                                        | `prompt`            | Required; passed through                                                                                                                                              |
| `model` (`RequestModel` or routing `Model`)                                                                                                                                                                     | `model`             |                                                                                                                                                                       |
| `ImageURL` / `ImageURLs`                                                                                                                                                                                        | `image`             | Mutually exclusive; single -> one `image` multipart field, multiple -> repeated `image[]` fields. `imageUrl` alone selects edits; both set is rejected before any I/O |
| `Size`                                                                                                                                                                                                          | `size`              | `auto` is deleted before sending; deleted for GIF outputs                                                                                                             |
| `Width`, `Height`, `AspectRatio`, `Resolution`, `CFG`, `Strength`, `Steps`, `Quality`, `ImageTask`, `LayerCount`, `PromptExtend`, `Watermark`, `ThinkingLevel`, `WebSearch`, `Seed`, `SamplerName`, `Scheduler` | same name           | Baseline keeps these camelCase keys                                                                                                                                   |
| `OutputFormat`                                                                                                                                                                                                  | `output_format`     | Renamed. `gif` rejects edits before fetching references and drops `size`; non-GIF drops `frame_count`/`frame_duration_ms`                                             |
| `FrameCount`                                                                                                                                                                                                    | `frame_count`       | Renamed; dropped unless `output_format: "gif"`                                                                                                                        |
| `FrameDurationMs`                                                                                                                                                                                               | `frame_duration_ms` | Renamed; dropped unless `output_format: "gif"`                                                                                                                        |
| `ResponseFormat`                                                                                                                                                                                                | `response_format`   | Extension field; DALL·E models default to `b64_json`, caller value wins                                                                                               |
| `N`                                                                                                                                                                                                             | `n`                 | Extension field                                                                                                                                                       |
| `InputFidelity`                                                                                                                                                                                                 | `input_fidelity`    | Extension field; edits on the `gpt-image-1` family (excluding `mini`) default to `high`, caller value wins                                                            |
| `Extra`                                                                                                                                                                                                         | keys as given       | Raw pass-through; applied after mapped fields                                                                                                                         |
| `ImageURL` / `ImageURLs`                                                                                                                                                                                        | —                   | Never sent as camelCase fields                                                                                                                                        |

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

| Limit                              | Default | Option                          |
| ---------------------------------- | ------- | ------------------------------- |
| Max images per request             | 16      | `ReferenceLimits.MaxImages`     |
| Max bytes per image                | 20 MiB  | `ReferenceLimits.MaxImageBytes` |
| Max total decoded/downloaded bytes | 64 MiB  | `ReferenceLimits.MaxTotalBytes` |
| Remote fetch timeout               | 30s     | `ReferenceLimits.FetchTimeout`  |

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
Provider overrides additionally use `ImageOptions.ModelIDMapping` (azure,
minimax, zhipu, google, fal, vertexai), `ImageOptions.MaxResponseBytes`
(default 64 MiB), and `ImageOptions.Polling` (async task polling defaults:
500ms initial, 5s max, 1.5x backoff, 3 consecutive failures). Replicate has
no baseline model mapping; its `RequestModel` still overrides the upstream
model.

### New typed error kinds

| Kind                      | Meaning                                                                                                 |
| ------------------------- | ------------------------------------------------------------------------------------------------------- |
| `image_unsupported`       | Missing manifest capability, non-OpenAI protocol, dedicated adapter, or unimplemented provider override |
| `image_reference_blocked` | Reference image URL blocked by SSRF policy before fetch                                                 |
| `image_reference_failed`  | Reference image parse/download/size/content-type/status failure                                         |
| `image_response_invalid`  | 2xx image payload malformed or missing data/image                                                       |
| `upstream_biz`            | 2xx response carrying a provider business error envelope                                                |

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
- Azure override: `packages/model-runtime/src/providers/azureOpenai/index.ts:24-47,303-445`;
  `core/openaiCompatible/imageOutputParams.ts:12-65`;
  `core/contextBuilders/openai.ts:212-235`; `utils/sanitizeError.ts:1-56`.
- fal override: `packages/model-runtime/src/providers/fal/index.ts:47-105,186-275`;
  `providers/fal/endpoint.ts:1-63`; `providers/fal/schema.ts:91-114,356-381`;
  `providers/fal/catalog.ts:197-229`; `@fal-ai/client` `client.subscribe`
  (`queue.submit` + polling status + `queue.result`).
- Replicate override: `packages/model-runtime/src/providers/replicate/index.ts:92-324,379-420`;
  `packages/model-runtime/node_modules/replicate/index.js:145-280,395-447`;
  `node_modules/replicate/lib/{predictions,util,response,identifier}.js`.
- Vertex AI override:
  `packages/model-runtime/src/providers/vertexai/index.ts:19-50`;
  `providers/google/createImage.ts:277-295,395-421,454-515`;
  `apps/server/src/modules/ModelRuntime/index.ts:440-498`.

### Not implemented here / known deviations

- ComfyUI is implemented by `image_override_comfyui.go` (see the ComfyUI
  adapter section): the former gap is gone, the image runtime talks to the B
  service layer directly, and the baseline `/webapi/create-image/comfyui`
  route, `cmd/lobe-core` wiring, UI/DB/billing, and WebSocket preview remain
  out of scope for this layer. Dedicated adapter providers without an
  override still return `ErrorKindImageUnsupported`.
- The dedicated image override still supports only service-account JSON with
  RS256 JWT exchange (or explicit `Credentials.AccessToken`) and plain API-key
  express mode. It does not use the chat `app/auth` ADC loader, server
  environment fallbacks (`VERTEXAI_PROJECT`, `VERTEXAI_LOCATION`), or ambient
  metadata; invalid service-account/external-account JSON maps to
  `invalid_vertex_credentials`.
- fal `width`/`height` + `size` conflict: baseline maps `size` to
  `image_size` before checking `userInput.size`, so the conflict branch is
  dead and width/height overwrite the size. Go matches the effective baseline
  behavior. fal polling uses the shared `ImageOptions.Polling` backoff instead
  of the SDK's jittered 250ms/1.05x/10s loop; schema cache is per generator
  rather than process-global; built-in endpoint set is frozen from the
  baseline `model-bank/fal` cards.
- Azure reference conversion uses the shared image reference guardrails
  (16-image count cap, 20 MiB/image, 64 MiB total) in addition to the
  baseline SSRF-safe fetch; Azure error status/code classification uses the
  shared protocol decoder (`404 DeploymentNotFound` follows the shared
  protocol classification). Azure does not attach a separate `deployId` field
  (code is preserved).
- Replicate local file uploads attempt `POST /files` and fall back to a data
  URI only for non-4xx failures, matching the SDK's `default` encoding
  strategy; public and data-URI references are forwarded directly; no
  Replicate webhook or model catalog listing is implemented here. Replicate
  error mapping is message-based per its manifest (no HTTP-status shortcuts).
- Pricing/cost calculation on Google/Vertex/ComfyUI image usage (`cost` is
  left unset) and background async image job polling beyond the provider
  overrides above.
- Video, music, TTS, and ASR (covered by their own runtime sections).
- Reference image cross-request cache and generation tracing persistence
  (other layers own these).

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

| Payload field                     | Request JSON field     | Notes                                                                                             |
| --------------------------------- | ---------------------- | ------------------------------------------------------------------------------------------------- |
| `Input`                           | `input`                | Required; empty input is rejected (`invalid_input`, additive guard)                               |
| `RequestModel` or `Model`         | `model`                | `RequestModel` is the mapped upstream model when set                                              |
| `Params.Format` or default `mp3`  | `response_format`      | `DefaultTTSAudioFormat = mp3`                                                                     |
| `Voice`                           | `voice`                | Omitted for Fish Audio routes when empty, `"default"`, or `voiceIsDefault`                        |
| `Params.Speed` or legacy `Speed`  | `speed`                | `Params.Speed` wins via `ResolveTextToSpeechParams`; top-level `Speed` is the deprecated fallback |
| `Params.Instructions`             | `instructions`         | Included only when non-empty                                                                      |
| `TokenBilled = true`              | `stream_format: "sse"` | Mirrors `isTokenBilledTextToSpeech(pricing)`; token-billed models need `speech.audio.done` usage  |
| `Params.Emotion`/`Pitch`/`Volume` | —                      | Not sent on `/audio/speech`; they are only validated by the Fish gateway schema                   |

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

### Provider coverage and override dispatch

- Generic TTS path: providers whose manifest has `capabilities.tts = true` and
  an OpenAI-family protocol, excluding the dedicated overrides below. Embedded
  manifest coverage: `openai` (and any custom OpenAI-compatible provider).
- Generic ASR path: providers with `capabilities.stt = true` and an
  OpenAI-family protocol, excluding dedicated overrides. Embedded manifest
  coverage: `openai`.
- Six dedicated TTS overrides and three dedicated ASR overrides are dispatched
  in `speech_override_dispatch.go` after provider/model lookup and the
  manifest capability check, but before the generic adapter/protocol gate:
  `doubaospeech`, `elevenlabs`, `fishaudio`, `google`, `minimax`, `xiaomimimo`
  for TTS; `google`, `xiaomimimo`, `azure` for ASR. Non-override adapter and
  non-OpenAI manifests still return `speech_unsupported`.
- ASR common input validation (`responseFormat`, `temperature`, one audio
  source) runs before dispatch. Every override resolves audio through the
  shared `resolveASRAudio` helper (file bytes, data URI, or SSRF-protected
  HTTP fetch).
- Azure TTS: the baseline `LobeAzureOpenAI` (`providers/azureOpenai/index.ts:242`)
  inherits the generic OpenAI-compatible `textToSpeech` method
  (`core/openaiCompatible/index.ts:565-568`); there is no dedicated Azure TTS
  override. However the frozen `azure` manifest advertises
  `capabilities.tts = false` (`internal/domain/model/providers/azure.toml:25`)
  and Azure's deployment surface has no text-to-speech models. The Go runtime
  therefore keeps returning `speech_unsupported` (`does not support
text-to-speech`) for Azure TTS; only Azure transcription is a dedicated
  override (`providers/azureOpenai/index.ts:263-301`).
- Gateway Fish Audio/MiniMax _models_ routed through generic providers still
  follow the common-path validation/billing rules above.

### Dedicated speech override matrix

| Provider / modality | Endpoint and auth                                                                                                                                                                                        | Special semantics                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Baseline source                                                                                    |
| ------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| `doubaospeech` TTS  | `POST {base}/api/v3/tts/unidirectional`; `X-Api-Key`, or legacy `X-Api-App-Id` + `X-Api-Access-Key`; `X-Api-Resource-Id`, `X-Api-Request-Id` (UUID), `X-Control-Require-Usage-Tokens-Return: text_words` | Base URL strips trailing `/api/v3`; default model/voice substitution (`zh_female_vv_uranus_bigtts`), `seed-tts-2.0` card validation, 4096-codepoint cap, opus forced to 48 kHz `ogg_opus`, `speech_rate`/`loudness_rate`/`post_process.pitch` mapping, `S_*` voice clones use `seed-icl-*`; V3 newline/back-to-back JSON frames, base64 audio chunks, done frame `20000000`, `usage.text_words` or local character fallback; frame error classification (`rate_limit`, quota, permission, invalid key) with actionable hints                                                                                | `providers/doubaospeech/createSpeech.ts:85-197,206-374,377-507`                                    |
| `elevenlabs` TTS    | `POST {base}/v1/text-to-speech/{voice}?output_format=...`; `xi-api-key`                                                                                                                                  | Base URL strips `/v1`; voice path segment percent-encoded; `output_format` map (mp3/opus/pcm/wav defaults and sample-rate variants), `voice_settings.speed` only when set; 4096-codepoint cap; service-filled default voice replaced with `CwhRBWXzGAHq8TQ4Fs17`; default voice fallback looks up account voices via `GET /v2/voices?voice_type=personal&page_size=2` then `category=premade&page_size=2`, caches per host+key (SHA-256 key) for 1 h (500 entries), drops stale/unavailable entries; paid-voice/quota classification and hints; error `detail` string/array/object mapping; character usage | `providers/elevenlabs/createSpeech.ts:91-176,215-317,351-389,399-536`                              |
| `fishaudio` TTS     | `POST {base}/v1/tts`; `Authorization: Bearer`; `model` header always sent                                                                                                                                | Base URL strips `/v1`; model allow-list (`s1`, `s2-pro`, `s2.1-pro`, `s2.1-pro-free`, `drama-3`), per-card param validation, 4096-codepoint cap, 32-hex voice id validation/default omission, per-format sample rates, directed instructions `[sanitized] ` (brackets flattened, 200 UTF-16 unit cap, rejected on S1), UTF-8 byte usage; raw audio response with JSON-200/empty guards and voice-rejected hints                                                                                                                                                                                             | `providers/fishaudio/createSpeech.ts:101-202,243-379`                                              |
| `google` TTS        | `POST {base}/v1beta/models/{model}:generateContent`; `x-goog-api-key`                                                                                                                                    | Gemini native speech (`responseModalities: ["AUDIO"]`, `speechConfig.prebuiltVoiceConfig.voiceName`); `params.instructions` -> `speechMetadata.style` on current models or `"<style>: <text>"` prompt prefix on Gemini 2.5/3.1 TTS; formats mp3/wav/pcm only; decodes `audio/L16` / WAV PCM parts, checks encoding consistency, wraps WAV or encodes MP3 at 40 kbps; prompt/candidate token usage with AUDIO modality detail                                                                                                                                                                                | `providers/google/createSpeech.ts:40-203,218-313,328-385`; `providers/google/speechAudio.ts:9-221` |
| `minimax` TTS       | `POST {base}/t2a_v2`; `Authorization: Bearer`                                                                                                                                                            | Base URL rewrites `/anthropic[/v1/messages]` to `/v1`; `t2a_v2` body with `audio_setting` (`channel:1`, format, optional sample rate), `voice_setting` (voice\_id, speed/vol/pitch/emotion when set), `output_format:"hex"`, `stream:false`; hex audio decode; HTTP status map and `base_resp.status_code` map (1002/1004/1008/1045/2045/2049/2053/2056/2062/2067); `extra_info.usage_characters` or Han=2 character counting                                                                                                                                                                               | `providers/minimax/createSpeech.ts:26-169,177-304`; `providers/minimax/index.ts` speech router     |
| `xiaomimimo` TTS    | `POST {base}/chat/completions`; `Authorization: Bearer`                                                                                                                                                  | Chat-completions audio shape (`audio:{format:"wav",voice}`, assistant text, optional user style message); voice design requires `instructions` and omits voice, voice clone requires audio data URL with 10 MiB base64 cap, preset models default `mimo_default`; returns base64 WAV, no usage                                                                                                                                                                                                                                                                                                              | `providers/xiaomimimo/createSpeech.ts:17-150`; `providers/xiaomimimo/audioLimits.ts:1-24`          |
| `google` ASR        | `POST {base}/v1beta/models/{model}:generateContent`; `x-goog-api-key`                                                                                                                                    | Native multimodal transcription: inline base64 audio up to 14 MiB, otherwise Files API resumable upload (`POST /upload/v1beta/files`, binary `POST <x-goog-upload-url>`, poll `GET /v1beta/files/{id}` every 1 s up to 60 s); default transcription prompt plus language hint; reads text parts or `audioTranscription` parts; Google usage normalization                                                                                                                                                                                                                                                   | `providers/google/transcribe.ts:1-137`; `providers/google/index.ts` transcribe                     |
| `xiaomimimo` ASR    | `POST {base}/chat/completions`; `Authorization: Bearer`                                                                                                                                                  | `messages[0].content[0]` = `{type:"input_audio", input_audio:{data:"data:<mime>;base64,..."}}`; wav/mp3 (incl. `audio/mp3`, `audio/wave`, `audio/x-wav`) only, 10 MiB base64 input cap; language pinned only for `zh`/`en`, otherwise `auto`; reads string or multipart transcript, empty transcript error; no usage                                                                                                                                                                                                                                                                                        | `providers/xiaomimimo/createTranscription.ts:11-123`                                               |
| `azure` ASR         | `POST {base}/openai/deployments/{model}/audio/transcriptions?api-version=2025-03-01-preview`; `api-key` header                                                                                           | Base normalized to `.../openai/v1`, transcription base strips trailing `/v1`; deployment path uses mapped `RequestModel`; generic multipart body/file/language/prompt/response\_format/temperature and response parsing/usage; upstream error keeps `code` (e.g. `DeploymentNotFound`) and redacts secrets                                                                                                                                                                                                                                                                                                  | `providers/azureOpenai/index.ts:87-109,263-340`                                                    |

### Speech override shared helpers

- `setupSpeechOverride` reuses the Layer 2B credential resolver / KeyVaults
  decryption (including additive `Credential.AccessToken`/`Credential.AppID`
  and keyVaults fields `accessToken`/`appId` for Doubao legacy console
  credentials), manifest/model base URL priority, manifest/model extra
  headers, validated caller headers, base URL validation, and the initial
  SSRF check. It bypasses only the OpenAI-family protocol/adapter gate for the
  nine dedicated providers; the shared `Assembler` is still used by all other
  providers.
- `speechOverrideConfig.requestHeaders` applies manifest/model headers, then
  provider auth headers, then caller `ExtraHeaders`.
- `executeSpeechMethod` + `readSpeechAttempt` validate every outbound URL with
  `platform/ssrf`, send via the injected HTTP client or SSRF client, map
  cancellation (`context.Canceled`/`DeadlineExceeded`), network errors, and
  SSRF blocks, and enforce `Limits.MaxResponseBytes`. `executeGoogleGenerateContent`
  and `executeXiaomiMiMoChat` build on the same helpers.
- `resolveASRAudio` (shared with the generic path) handles file bytes, data
  URIs, SSRF-protected remote audio fetch, MIME sniffing, and input byte
  guardrails.
- `newSpeechOverrideError` / `mapOverrideHTTPError` / `decodeSpeechHTTPError`
  build typed `*Error` values with redacted messages/bodies/causes, preserving
  provider error codes, status, request id, and normalized `ErrorType`.
- Google audio helpers (`google_audio.go`) decode L16/WAV PCM and encode
  WAV/MP3; Google MP3 output uses a small cgo `dlopen` binding to the system
  `libmp3lame.so.0` (40 kbps, matching the baseline's 40 kbps LAME encoder).

### Override streaming behavior

All nine dedicated overrides mirror baseline non-streaming request shapes: the
providers return one binary/JSON/multipart body (Doubao's V3 endpoint returns a
multi-frame chunked body read in full; MiniMax and Xiaomi MiMo explicitly send
`stream: false`; ElevenLabs/Fish/Google return the audio/transcript in one
response). The generic OpenAI-compatible `/audio/speech` path keeps its
binary-vs-SSE (`speech.audio.delta` / `speech.audio.done`) coverage, including
SSE parsing under arbitrary network chunking, in the existing speech tests.

### Speech limits and typed error kinds

| Limit                          | Default | Option                    |
| ------------------------------ | ------- | ------------------------- |
| TTS/ASR response body          | 64 MiB  | `Limits.MaxResponseBytes` |
| ASR audio input                | 25 MiB  | `Limits.MaxAudioBytes`    |
| Remote ASR audio fetch timeout | 30 s    | `Limits.FetchTimeout`     |

Provider-specific input caps: Doubao/ElevenLabs 4096 input code points; Fish
Audio 4096 code points and 200 UTF-16 instruction units; MiniMax speech
formats exclude `aac`; Xiaomi MiMo voice-clone sample and ASR input are capped
at 10 MiB base64; Google ASR uses inline audio up to 14 MiB, otherwise the
Files API with a 60 s processing timeout and 1 s polling interval.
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

- Pricing lookup and cost calculation (`Cost` stays unset) for all speech
  overrides; usage reports provider-reported or locally counted characters/bytes
  and normalized token counts.
- Webhook delivery, async speech jobs, speech service/API endpoints
  (ConnectRPC/HTTP), DB persistence, and Video/Music/ComfyUI modalities.
- Model-ID mapping aliases beyond the caller-supplied `RequestModel` overrides
  (Go does not load the JS `modelIdMapping` tables).
- ElevenLabs account-voice fallback cache is per process (matching the
  baseline's in-memory map), not shared across replicas.
- Azure transcription error payload fields `deployId`/`endpoint` are not
  separate `Error` fields; the deployment code is preserved in `Error.Code`
  and the endpoint is omitted from the message to avoid leaking base URLs.
- Google TTS MP3 encoding requires a cgo build with `libmp3lame.so.0`
  available at runtime (loaded via `dlopen`); non-cgo or missing-library builds
  return a typed `speech_response_invalid` error for MP3 while WAV/PCM still
  work.
- `validateTTSParams` model-card validation is applied to the dedicated
  Doubao/Fish overrides and the generic Fish gateway route; OpenAI/MiniMax
  card validation beyond the accepted format/range mapping is not applied.

## Music generation runtime (fal)

`MusicRuntime` implements the fal `createMusic` queue path on top of the same
Layer 2B manifest, credential resolution/decryption, redaction, and
`platform/ssrf` guard used by the image and speech runtimes. `Model` is the fal
endpoint id (for example `fal-ai/ace-step-1.5` or `minimax/music-3`).

```go
runtime, err := app.NewMusicRuntime(app.MusicOptions{
    Registry:           registry,       // nil loads embedded manifests (fal)
    CredentialResolver: credentialResolver, // optional
    SSRFClient:         ssrfClient,     // optional; default builds from env
    QueueBaseURL:       app.FalQueueBaseURL, // override for tests/gateways
    ModelsAPIURL:       app.FalModelsAPIURL, // schema catalog for generic endpoints
    Limits:             app.MusicLimits{},   // optional guardrails
})

// submit (pending)
result, err := runtime.CreateMusic(ctx, app.CreateMusicRequest{
    Provider:    "fal", // optional; defaults to "fal"
    Model:       "fal-ai/ace-step-1.5",
    Params:      app.MusicGenerationParams{Prompt: "pop", Style: "city pop"},
    Credentials: model.Credential{APIKey: key},
    Options:     app.CreateMusicOptions{WaitForCompletion: false},
})

// single status query / polling alias
status, err := runtime.QueryMusicStatus(ctx, app.QueryMusicStatusRequest{
    InferenceID: result.InferenceID,
    Credentials: model.Credential{APIKey: key},
})
status, err = runtime.PollMusicStatus(ctx, result.InferenceID, app.PollMusicStatusOptions{
    Credentials: model.Credential{APIKey: key},
})

// wait for completion (also used by CreateMusic with WaitForCompletion=true)
tracks, err := app.WaitForMusicCompletion(ctx,
    func(pollCtx context.Context) (*app.PollMusicStatusResult, error) {
        return runtime.QueryMusicStatus(pollCtx, app.QueryMusicStatusRequest{
            InferenceID: result.InferenceID,
            Credentials: model.Credential{APIKey: key},
        })
    },
    app.MusicPollingOptions{MaxAttempts: 120, PollInterval: 5 * time.Second, Timeout: 10 * time.Minute},
)

// credentials probe (POST-free platform check)
err = runtime.CheckCredentials(ctx, app.CheckCredentialsRequest{
    Credentials: model.Credential{APIKey: key},
})
```

Exported types/functions:

- `MusicGenerationParams` (all baseline fields: `Bitrate`, `Duration`,
  `Format`, `Instrumental`, `Lyrics`, `LyricsOptimizer`, `NegativeStyle`,
  `OutputFormat`, `Prompt`, `ReferenceAudioBase64`, `ReferenceAudioURL`,
  `SampleRate`, `Stream`, `Style`, `Title`, `VocalGender`, `Watermark`; JSON
  decoding ignores unknown fields), `MusicTrack`, `CreateMusicRequest`,
  `CreateMusicOptions` (embeds `MusicPollingOptions`), `CreateMusicResult`,
  `MusicPollingRoute`, `MusicTaskStatus`, `PollMusicStatusResult`,
  `QueryMusicStatusRequest`, `PollMusicStatusOptions`, `MusicLimits`,
  `MusicOptions`, `FalJSONSchema`, `FalInputSchemaLoader`,
  `CheckCredentialsRequest`.
- `MusicRuntime.CreateMusic`, `QueryMusicStatus`, `PollMusicStatus`,
  `CheckCredentials`.
- `WaitForMusicCompletion`, `BuildFalMusicInput`, `IsBuiltinFalMusicModel`,
  `CoerceFalInput`, `ExtractFalInputSchema`, `ParseFalMusicOutput`,
  `GetFalMusicErrorMessage`, `ToFalMusicErrorType`, `ToFalMusicInferenceID`,
  `ParseFalMusicInferenceID`, `ToFalAppID`.
- Constants: `FalQueueBaseURL`, `FalModelsAPIURL`,
  `AceStepInstrumentalLyrics`, `DefaultMusicPollInterval` (5s),
  `DefaultMusicPollTimeout` (10m), `DefaultMusicPollMaxAttempts` (120),
  `DefaultMusicResponseBytes` (64 MiB), `DefaultMusicSchemaBytes` (8 MiB),
  `DefaultMusicRequestTimeout` (30s), `ErrorTypeContentModeration`
  (`content_moderation`), `ErrorTypeProviderServiceUnavailable`
  (`provider_service_unavailable`).

### fal input mapping

Baseline: `packages/model-runtime/src/providers/fal/createMusic.ts:26-159`.

| Endpoint                     | Mapping                                                                                                                                                                                                                                                                                                          |
| ---------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `fal-ai/ace-step-1.5`        | `prompt = join(prompt, style)`, `lyrics = instrumental ? "[Instrumental]" : (lyrics \|\| "")`, `num_outputs = 1`; `duration` when non-zero                                                                                                                                                                       |
| `fal-ai/minimax-music`       | `prompt = hasText(lyrics) ? lyrics : (prompt \|\| "")`; `reference_audio_url` when non-empty                                                                                                                                                                                                                     |
| `fal-ai/minimax-music/v2.6`  | `prompt = join(prompt, style)`; `instrumental -> is_instrumental=true`, else non-empty `lyrics -> lyrics`, else `lyrics_optimizer=true`; `lyricsOptimizer && !instrumental -> lyrics_optimizer=true`; `audio_setting` built from `format`, `sample_rate` (`SampleRate`), `bitrate` (`Bitrate`) only when present |
| `minimax/music-3`            | `lyrics = lyrics \|\| ""`, `prompt = join(prompt, style)`; `duration` when non-zero                                                                                                                                                                                                                              |
| any other endpoint (generic) | `prompt = join(prompt, style)`; `lyrics` when non-empty text and not instrumental; `instrumental=true` when instrumental; `duration` when non-zero; `reference_audio_url` when non-empty                                                                                                                         |

`join` trims to test emptiness, then keeps original text and joins with `, `.
Fields not shown (`negativeStyle`, `outputFormat`, `referenceAudioBase64`,
`stream`, `title`, `vocalGender`, `watermark`, etc.) are not sent by the fal
baseline. For generic endpoints, when a schema is available (injected
`LoadInputSchema` or the fal catalog API `GET /v1/models?endpoint_id=...&expand=openapi-3.0`,
cached 1h), `CoerceFalInput` drops fields the schema does not define and fits
numbers to string enums (`8 -> "8s"`) or string types; schema lookup failures
fall back to the uncoerced input.

### Submit, status and state machine

- Submit: `POST <QueueBaseURL>/<endpoint>` with
  `Authorization: Key <apiKey>` (from the fal manifest header auth),
  `Content-Type: application/json`, JSON body, and traceparent injection.
  Baseline does **not** send `fal_webhook` and ignores
  `CreateMusicOptions.CallbackURL` / `Metadata`; `CallbackURL` is accepted only
  for type parity. Response `request_id` becomes
  `<endpoint>/requests/<request_id>` (`CreateMusicResult.InferenceID`). A
  pending result echoes `CreateMusicRequest.Route` when supplied; the router
  attaches route/channel metadata in the baseline.
- Status: parse the inference id on the last `/requests/`; status and result
  URLs use `<owner>/<app>` only, where `appId = first two endpoint segments`:
  `GET <base>/<appId>/requests/<id>/status`, then on `COMPLETED`
  `GET <base>/<appId>/requests/<id>`. Inference ids with invalid segments,
  `..`, queries, fragments, or schemes are rejected before any I/O.
- State machine:
  - status != `COMPLETED` -> `{status:"pending"}` (one request only);
  - `COMPLETED` + 2xx result -> `parseFalMusicOutput`:
    `audios[].audio` (if non-empty) else `audio`; each file with a non-empty
    URL becomes a `MusicTrack` with `AudioURL`, `ContentType` only when
    `audio/*`, and `Duration` when positive. Empty tracks ->
    `{status:"failed", error:"fal returned no audio", errorType:provider_biz_error}`;
  - `COMPLETED` + non-2xx result -> `{status:"failed", error, errorType, StatusCode}`
    using `GetFalMusicErrorMessage` (fallback `status.error` or
    `"fal music task failed with HTTP <status>"`);
  - status 401 or 403 mapped to `invalid_api_key`/`insufficient_quota` ->
    failed result (polling cannot recover); other non-2xx status failures throw
    typed `upstream_http` so callers retry;
  - malformed/empty status or result JSON, missing submit `request_id`, and
    oversized bodies -> `music_response_invalid` (missing request id also sets
    `provider_biz_error`).

### Error mapping

Baseline: `getFalMusicErrorMessage` / `toFalMusicErrorType`
(`createMusic.ts:161-226`).

| Upstream                                               | Normalized `ErrorType`         |
| ------------------------------------------------------ | ------------------------------ |
| 401                                                    | `invalid_api_key`              |
| 403 balance/locked/payment message or empty message    | `insufficient_quota`           |
| 403 other                                              | `permission_denied`            |
| 404                                                    | `model_not_found`              |
| 429                                                    | `rate_limit_exceeded`          |
| 422 with `detail[].type == "content_policy_violation"` | `content_moderation`           |
| 5xx                                                    | `provider_service_unavailable` |
| other                                                  | `provider_biz_error`           |

Error body message precedence: non-empty bare string, `detail` string,
`detail[].msg` joined with `; `, `error` string, fallback. `GetFalMusicErrorMessage`
returns an empty `detail` string as-is, matching the baseline.

Typed error kinds: `invalid_input` (bad model/provider input, malformed
inference id, invalid header), `unknown_provider`, `credentials_missing`,
`credentials_invalid`, `music_unsupported`, `ssrf_blocked` (also
`errors.Is(err, ssrf.ErrBlocked)`), `upstream_http` (status/type/body),
`upstream_biz` (failed poll result without HTTP status), `upstream_network`
(transport failure or poll timeout, `provider_network_error`),
`music_response_invalid`, `canceled` (context cancel/timeout, preserves
`context.Canceled`/`context.DeadlineExceeded`). API keys, queue/catalog base
URLs, and bodies are redacted; network errors never include the request URL.

### Polling helper

Defaults mirror `packages/model-runtime/src/utils/musicPolling.ts:10-12`:
`DefaultMusicPollInterval = 5s`, `DefaultMusicPollTimeout = 10m`,
`DefaultMusicPollMaxAttempts = 120`.

`WaitForMusicCompletion(ctx, poll, options)` bounds each `poll` call with the
remaining timeout, stops on `maxAttempts` or when the next interval would pass
the deadline, sleeps with cancellation, and maps:

- success -> tracks;
- failed result -> typed `*app.Error` with `Provider`, `Model`, `TaskID`,
  `ErrorType`, `Message`; kind `upstream_http` when the result carried an HTTP
  status, otherwise `upstream_biz`;
- poll error -> propagated as-is (typed runtime errors stay typed);
- outer context cancel -> `canceled` preserving the context error;
- budget exhaustion -> `upstream_network` with
  `ErrorType=provider_network_error` and message
  `Music generation did not finish within <timeoutMs>ms / <maxAttempts> polls`.

### Security and guardrails

- Every fal request (submit, status, result, catalog, credentials check) goes
  through `platform/ssrf.Client.ValidateURL` and `ssrf.Client.Do` (or an
  injected client after validation), with the same blocked-destination policy
  as the shared protected reference fetch (`protected_fetch.go`). No
  `http.DefaultClient`.
- Response bodies are capped (`MusicLimits.MaxResponseBytes`, catalog
  `MaxSchemaBytes`), each request has a bounded timeout
  (`MusicLimits.RequestTimeout`, default 30s) nested in the caller context,
  and every response body is closed on all paths.
- Status/result URLs are built only from the configured queue base plus
  validated `<owner>/<app>` and request-id path segments, preventing URL
  authority/path traversal injection from inference ids.
- `CreateMusicOptions.CallbackURL` is not forwarded to the provider (baseline
  fal does not send `fal_webhook`); webhook receiver endpoints are not part of
  this runtime.

### Music baseline references

- Input builders, error parsing, output parsing, inference ids:
  `packages/model-runtime/src/providers/fal/createMusic.ts:1-294`.
- fal queue id / status path helpers:
  `packages/model-runtime/src/providers/fal/createVideo.ts:43-63`.
- Schema coercion and OpenAPI extraction:
  `packages/model-runtime/src/providers/fal/schema.ts:6-19,91-114,356-380`.
- Catalog schema fetch/cache:
  `packages/model-runtime/src/providers/fal/catalog.ts:13,193-225`.
- Types and options: `packages/model-runtime/src/types/music.ts:1-123`.
- Polling defaults and loop: `packages/model-runtime/src/utils/musicPolling.ts:1-83`.
- Error payload helper: `packages/model-runtime/src/utils/createError.ts:1-17`.
- Baseline tests: `packages/model-runtime/src/providers/fal/createMusic.test.ts:1-360`.
- Router route/channel attachment:
  `packages/model-runtime/src/core/RouterRuntime/createRuntime.ts:522-644`.

### Not implemented in the music runtime

- Music providers/routes other than fal (fal is the only embedded manifest
  with `music_generation = true`), and model-ID mapping aliases beyond passing
  the endpoint through.
- A music RouterRuntime (channel selection, fallback, route pinning, attempt
  attribution) and automatic route attachment on pending results; the provider
  runtime only echoes `CreateMusicRequest.Route`.
- Music generation service/job orchestration, DB persistence, generation
  topics, async task APIs, API/proto endpoints, and webhook receiver/worker
  endpoints.
- Provider-side audio assembly/download (fal returns URLs; `Audio` inline
  bytes remain part of `MusicTrack` for other providers), usage/pricing/cost
  computation, and streaming music generation.

## Video runtime (`/videos`)

`VideoRuntime` implements the OpenAI-compatible video generation common path:

- `CreateVideo`: `POST /videos` task creation, returning `inferenceId` plus
  optional `videoUrl` and `completionMode`.
- `QueryVideoStatus`: one `GET /videos/{inferenceId}` request returning the
  parsed upstream status payload.
- `PollVideoStatus`: one status query normalized to
  `pending` / `success` / `failed`; it never starts a background polling loop
  or retry cycle.
- Provider override dispatch for `fal`, `google`, `hunyuan`, `minimax`,
  `qwen`, `siliconcloud`, `volcengine`, `wenxin`, `xai`, and `zhipu`
  (`video_override_<provider>.go`). The common OpenAI-compatible path still
  serves `openai` and `magpie`.
- `Capabilities(model)` (common-path default), `CapabilitiesFor(provider, model)`
  (provider-aware), and `ResolveVideoCompletionMode`.

```go
runtime, err := app.NewVideoRuntime(app.VideoOptions{
    Registry:           registry,           // nil loads embedded manifests
    CredentialResolver: credentialResolver, // optional
    ModelIDMapping: map[string]string{
        "logical-video": "upstream-video",
    },
    SSRFClient: ssrfClient,
    Limits:     app.VideoLimits{}, // optional response-body guardrail
})

created, err := runtime.CreateVideo(ctx, app.CreateVideoRequest{
    Provider: "openai",
    Model:    "logical-video",
    Params: app.RuntimeVideoGenParams{
        Prompt:   "A sunset over the ocean",
        Duration: float64Ptr(10),
        Size:     stringPtr("1280x720"),
    },
    Credentials: model.Credential{APIKey: key},
})

status, err := runtime.QueryVideoStatus(ctx, app.QueryVideoStatusRequest{
    Provider:    "openai",
    Model:       "logical-video", // optional for assembly
    InferenceID: created.InferenceID,
    Credentials: model.Credential{APIKey: key},
})

polled, err := runtime.PollVideoStatus(ctx, app.PollVideoStatusRequest{
    Provider:    "openai",
    Model:       "logical-video",
    InferenceID: created.InferenceID,
    Credentials: model.Credential{APIKey: key},
})
```

Every runtime failure is a typed `*app.Error`. The chat, image, speech, and
video surfaces share the same provider registry, model overrides, credential
resolution, SSRF policy, tracing, redaction, and upstream error mapping.

### Model ID mapping

`VideoOptions.ModelIDMapping` and `ResolveMappedModelID` mirror the baseline
`resolveMappedModelId` helper (`packages/model-runtime/src/utils/modelIdMapping.ts:5-6`):
an exact mapping entry wins, otherwise the logical model is unchanged.

- Provider assembly resolves the manifest, model override, base URL, and
  headers from the logical `Model`.
- The JSON request body's `model` field is the mapped upstream model ID.
- `Capabilities(model)` follows the baseline hook contract by applying the
  mapping before consulting the capability table, although the common path
  currently returns polling for every model.
- `QueryVideoStatus` and `PollVideoStatus` do not need a model in the request;
  when one is supplied it selects model-level base URL and header overrides.

### Create request mapping (`POST /videos`)

Baseline source: `packages/model-runtime/src/core/openaiCompatible/createVideo.ts:126-192`.

| Go input                                                                                                                                                 | Upstream JSON / behavior | Notes                                                                                                                                                                                          |
| -------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Model` via `ModelIDMapping`                                                                                                                             | `model`                  | Exact mapped model or the logical ID                                                                                                                                                           |
| `Params.Prompt`                                                                                                                                          | `prompt`                 | Required; blank prompts return `invalid_input` (additive guard)                                                                                                                                |
| `Params.Duration`                                                                                                                                        | `seconds`                | String (`strconv.FormatFloat`), including explicit zero -> `"0"`; omitted when nil                                                                                                             |
| `Params.Size`                                                                                                                                            | `size`                   | Omitted when nil or `""`; non-empty values are sent unchanged                                                                                                                                  |
| `Params.ImageURL`                                                                                                                                        | `input_reference`        | Present when non-empty. Provider `openai` sends `{"image_url": "<url>"}`; every other provider sends the bare string, matching the baseline `options.provider === ModelProvider.OpenAI` branch |
| `CallbackURL`                                                                                                                                            | —                        | The baseline common path does not send `callbackUrl` and the Go runtime does not either; it is used only for completion-mode resolution                                                        |
| `PreviousInteractionID`                                                                                                                                  | —                        | Accepted for payload parity, never sent by the common path                                                                                                                                     |
| `Params.ImageURLs`, `EndImageURL`, `AspectRatio`, `Resolution`, `CameraFixed`, `GenerateAudio`, `PromptExtend`, `Watermark`, `WebSearch`, `Seed`, `Task` | —                        | Carried in `RuntimeVideoGenParams` for type parity, but ignored because the frozen common path destructures only `prompt`, `imageUrl`, `size`, and `duration`                                  |
| `Extra` / unknown parameters                                                                                                                             | —                        | The baseline does not pass unknown parameters through; no pass-through map is added                                                                                                            |

Provider assembly supplies the base URL, auth header, manifest `extra_headers`,
model-override `extra_headers`, caller `ExtraHeaders`, and `traceparent`.
Caller headers win in the shared header priority order.

### Create response and error mapping

Baseline source: `createVideo.ts:164-192`.

- A 2xx response must be a JSON object whose `id` is a non-empty string; it
  becomes `CreateVideoResponse.InferenceID`.
- Missing/empty/wrong-type `id`, an empty body, or malformed JSON returns
  `video_response_invalid` rather than a panic or bare error.
- `VideoURL` is an optional additive extraction from `url`, `video_url`, or
  `videoUrl`; the baseline common path normally returns no URL until polling.
- `CreateVideoResponse.CompletionMode` is resolved before submission. The
  common path declares only `polling`, so a webhook preference falls back to
  polling and `callbackUrl` is not written to the body.
- Non-2xx responses return `upstream_http` with HTTP status, protocol
  category, code, upstream type, request ID, sanitized body/message, and
  manifest `error_mapping` normalization.
- Transport failures return `upstream_network`; context cancellation/deadline
  returns `canceled` and unwraps `context.Canceled` /
  `context.DeadlineExceeded`.

### Status query response mapping

Baseline source: `queryOpenAICompatibleVideoStatus`
(`createVideo.ts:41-66`) and `OpenAIVideoStatusResponse`
(`createVideo.ts:14-35`).

`QueryVideoStatus` sends `GET <baseURL>/videos/<escaped inferenceId>` with the
assembled auth/extra headers and JSON content type. `VideoStatusResponse`
preserves the baseline fields:

`id`, `object`, `model`, `status`, `progress`, `created`, `created_at`,
`completed_at`, `expires_at`, `duration`, `seconds`, `size`, `prompt`, `width`,
`height`, `url`, and `error{message,code}`. `Raw` preserves the complete
upstream JSON for provider-specific fields.

- A 2xx payload must be a JSON object with a non-empty string `status`; a
  missing, empty, or wrong-type status and malformed JSON return
  `video_response_invalid`.
- Optional scalar metadata with unexpected types is ignored rather than
  rejecting the whole payload.
- `video_url` / `videoUrl` are accepted as additive aliases for `url`.
- Non-2xx status queries use the same `upstream_http` mapping and redaction as
  create.
- `PollVideoStatus` performs exactly one query. No sleep, retry, or background
  loop is started.

### Poll state machine

Baseline source: `pollOpenAICompatibleVideoStatus`
(`createVideo.ts:72-108`). The baseline maps `completed` to success, `failed`
to failure, and every other status to pending.

| Upstream `status`                                                                                                                     | `PollVideoStatusResult.Status` | Result fields                                    |
| ------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------ | ------------------------------------------------ |
| `queued`, `in_progress`, `processing`, `pending`, `running`, `submitted`, `starting`, `waiting`, or any other non-empty unknown value | `pending`                      | `Status` only                                    |
| `completed`, `succeeded`, `success`, `done` (case-insensitive)                                                                        | `success`                      | `VideoURL`, download `Headers`, optional `Usage` |
| `failed`, `failure`, `error`, `cancelled`, `canceled`, `expired` (case-insensitive)                                                   | `failed`                       | `Error` message and additive `ErrorCode`         |

On success:

- `VideoURL` is the upstream `url` (or additive `video_url`/`videoUrl`). When
  absent it is the baseline content endpoint
  `<baseURL>/videos/<escaped inferenceId>/content`.
- `Headers` carries the assembled auth header for authenticated download:
  `Authorization: Bearer ...` for bearer providers, or the manifest
  `auth_header` value for header-auth providers.
- `Usage` is `nil` when the status payload has no usage, making "no usage"
  distinguishable from an explicit zero-valued usage.

On failure:

- `Error` is the upstream `error.message`, or `"Video generation failed"` when
  the message is missing (matching the baseline).
- `ErrorCode` is an additive preservation of upstream `error.code`; the
  TypeScript union only exposes `error.message`. Both fields are redacted
  against known API keys.

### Usage mapping

`VideoGenerationUsage` mirrors
`packages/model-runtime/src/types/video.ts:50-59`:

| Field              | Meaning                                                         |
| ------------------ | --------------------------------------------------------------- |
| `CompletionTokens` | Output/completion token count                                   |
| `TotalTokens`      | Total token count, derived from input + completion when omitted |
| `ModelUsage`       | Optional per-modality breakdown (`ModelUsage`)                  |

The status parser accepts camelCase (`completionTokens`, `totalTokens`,
`modelUsage`) and snake\_case (`completion_tokens`, `total_tokens`,
`model_usage`) aliases, plus OpenAI Responses-style `input_tokens`,
`output_tokens`, `input_tokens_details`, and `output_tokens_details`.
`ModelUsage` maps the existing modality fields and adds
`InputVideoTokens` / `OutputVideoTokens`. A missing `usage`, `usage: null`, or
empty `usage: {}` leaves `Usage` nil; malformed usage returns
`video_response_invalid`.

The frozen generic `createVideo.ts` poll helper does not populate usage in its
success result; `VideoGenerationUsage` exists for provider overrides (for
example Google Omni at `packages/model-runtime/src/providers/google/createVideo.ts:128-152`).
The Go common path adds optional status-payload usage mapping so the common
OpenAI-compatible shape can carry it when a gateway reports it without
changing the baseline fields.

### Completion mode and capabilities

- `VideoGenerationCapabilities.CompletionModes` mirrors
  `VideoGenerationCapabilities` (`types/video.ts:46-48`).
- `Capabilities(model)` keeps the provider-less common-path default
  `["polling"]`, matching `core/openaiCompatible/index.ts:129-135`.
- `CapabilitiesFor(provider, model)` applies the provider hook with
  `ModelIDMapping` applied first:

| Provider / model                           | Completion modes     | Baseline                                         |
| ------------------------------------------ | -------------------- | ------------------------------------------------ |
| `google` + `gemini-omni-1.1-flash`         | `polling`, `webhook` | `providers/google/index.ts:421-430`              |
| `google` + any other model                 | `polling`            | `providers/google/index.ts:428-430`              |
| `volcengine` + any model                   | `webhook`            | `providers/volcengine/index.ts:137`              |
| `fal` and the remaining override providers | `polling`            | `providers/fal/index.ts:158-160`; common default |
| common OpenAI-compatible providers         | `polling`            | `core/openaiCompatible/index.ts:129-135`         |

- `ResolveVideoCompletionMode` mirrors
  `utils/videoCompletionMode.ts:23-42`: deployment preference is best-effort,
  webhook mode requires a callback URL, and the runtime falls back to its
  supported mode.
- Callback transmission follows `prepareVideoPayload`
  (`utils/videoCompletionMode.ts:44-52`): `CreateVideo` strips `CallbackURL`
  unless the resolved completion mode is `webhook`. Google Omni writes it to
  `webhook_config.uris`; Volcengine writes it to `callback_url`; every other
  override sends no callback field.
- Webhook reception/parsing, background polling loops, and async task
  persistence remain out of scope.

### Provider override dispatch

`CreateVideo`, `QueryVideoStatus`, and `PollVideoStatus` dispatch on the
manifest provider ID:

- Override providers (`fal`, `google`, `hunyuan`, `minimax`, `qwen`,
  `siliconcloud`, `volcengine`, `wenxin`, `xai`, `zhipu`) are checked against
  `capabilities.video_generation` and then routed to their dedicated
  implementation. They bypass the OpenAI-family protocol check because `fal`
  is an `adapter` manifest and `google` uses the `gemini` protocol.
- Every other provider keeps the existing checks: `protocol = adapter`,
  non-OpenAI-family protocols, and missing `video_generation` return
  `video_unsupported`. Unknown providers return `unknown_provider`.
- Overrides reuse `resolveCredentialValues`, manifest/model/caller header
  assembly, `resolveBaseURL`, `platform/ssrf.Client`, traceparent injection,
  bounded responses, `mapProviderUpstreamError`, and `recordSpanError`.
- `QueryVideoStatus`/`PollVideoStatus` for `volcengine` return
  `video_unsupported` before any credential/base-URL work because the
  baseline has no polling hook for it (webhook only).
- `ModelIDMapping` is applied only where the baseline applies it: `fal`,
  `google`, `minimax` (request model/H3 detection), and `zhipu`. The other
  providers send the routing model unchanged.
- Reference URLs (`imageUrl`, `imageUrls`, `endImageUrl`) are validated
  through the SSRF guard before any provider call. Google additionally
  downloads reference images through the protected bounded fetcher.
- Provider failures use the shared typed errors: non-2xx → `upstream_http`
  (with manifest error mapping), 2xx business-error envelopes →
  `upstream_biz`, malformed 2xx payloads → `video_response_invalid`,
  SSRF → `ssrf_blocked`, cancellation/deadline → `canceled`.
- The provider catalog is the native manifest source of truth
  (`internal/domain/model/providers/types.go:147-166`); all provider names
  above are also present in the embedded provider files.

### Provider override mapping

| Provider / model                                                                                 | Create request                                                                          | Status query / poll                                                                                   | Special semantics                                                                                                                                                                                                                                           | Baseline                                                                                               |
| ------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `fal` task-routed: `bytedance/seedance-2.5`, `minimax/h3-max`                                    | `POST <queue>/<model>/<task>` (`text-to-video`, `image-to-video`, `reference-to-video`) | `GET <queue>/<appId>/requests/<id>/status?logs=0`; on `COMPLETED` `GET <queue>/<appId>/requests/<id>` | Seedance string duration + `generate_audio`; H3 `enable_safety_checker=false`, `prompt_expansion_mode`, `reference_image_urls`; frames fold into the reference pool; inference id `<appId>/requests/<id>`                                                   | `providers/fal/createVideo.ts:25-202`, `providers/fal/index.ts:158-180`                                |
| `fal` generic endpoint                                                                           | `POST <queue>/<endpoint>`                                                               | Same queue status/result paths                                                                        | `buildGenericFalVideoInput` + `CoerceFalInput` using the fal catalog schema (silently falls back when unavailable)                                                                                                                                          | `providers/fal/createVideo.ts:117-150`                                                                 |
| `google` `gemini-omni-1.1-flash`                                                                 | `POST <base>/v1beta/interactions`                                                       | `GET <base>/v1beta/interactions/<escaped id>`; may then `GET <base>/v1beta/files/<id>`                | Inferred task (`text_to_video`, `image_to_video`, `reference_to_video`, frame interpolation, `edit` continuation); data-URI/HTTP image conversion; `webhook_config.uris`; inline data URI or Gemini file download; usage conversion with modality breakdown | `providers/google/createVideo.ts:53-152,154-223,304-373`, `providers/google/index.ts:405-430`          |
| `google` other models                                                                            | `POST <base>/v1beta/models/<model>:predictLongRunning`                                  | `GET <base>/v1beta/<operation name>`                                                                  | `instances[0]` prompt/image/lastFrame/referenceImages; `parameters`; raw MLDev `generateVideoResponse.generatedSamples` and camelCase `generatedVideos`; RAI reasons; `x-goog-api-key` download header                                                      | `providers/google/createVideo.ts:225-302,375-468`, `providers/google/index.ts:483-489`                 |
| `hunyuan`                                                                                        | `POST <base>/api/video/submit`                                                          | `POST <base>/api/video/query`                                                                         | Body `image.url`, `resolution`, `logo_add`; inference id `model::taskId`; query sends `{model,id}`                                                                                                                                                          | `providers/hunyuan/createVideo.ts:44-200`, `providers/hunyuan/index.ts:63-67`                          |
| `minimax` legacy                                                                                 | `POST <base>/video_generation`                                                          | `GET <base>/query/video_generation?task_id=...`; on `Success` `GET <base>/files/retrieve?file_id=...` | `aigc_watermark`, `prompt_optimizer`, `first_frame_image`, `last_frame_image`, `S2V-01` subject reference; file download URL retrieval                                                                                                                      | `providers/minimax/createVideo.ts:86-157,163-223,225-352`                                              |
| `minimax` `MiniMax-H3`                                                                           | `POST <derived v2 base>/video_generation`                                               | `GET <derived v2 base>/query/video_generation/<escaped taskId>`                                       | `<v1>` → `<v2>` rewrite; content array, reference/first/last frame roles, `adaptive` ratio, 9-reference cap; inference id `MiniMax-H3::taskId`                                                                                                              | `providers/minimax/createVideo.ts:77-84,109-128,163-190,225-324`, `providers/minimax/index.ts:404-415` |
| `qwen` (`vidu/`, `kling/`, `pixverse/`, `wan2.7`, `happyhorse`, reference/keyframe/i2v patterns) | `POST <dashscope>/api/v1/services/aigc/<video-generation\|image2video>/video-synthesis` | `GET <dashscope>/api/v1/tasks/<taskId>`                                                               | `/compatible-mode/v1` suffix removal; model-pattern task selection and validation; media role mapping; size `x`→`*`; Kling resolution→`mode`; `X-DashScope-Async: enable`                                                                                   | `providers/qwen/createVideo.ts:29-38,43-110,112-366,368-414`, `providers/qwen/index.ts:148-154`        |
| `siliconcloud`                                                                                   | `POST <base>/video/submit`                                                              | `POST <base>/video/status` (`{requestId}`)                                                            | `image_size`, `seed`, `image`; `results.videos[0].url`; `reason`/`error.message`                                                                                                                                                                            | `providers/siliconcloud/createVideo.ts:30-93,95-152`, `providers/siliconcloud/index.ts:133-139`        |
| `volcengine`                                                                                     | `POST <base>/contents/generations/tasks`                                                | Not supported (`video_unsupported`; webhook only)                                                     | Content array first/last/reference roles; `ratio`, `duration`, `generate_audio`, `seed`, `resolution`, `camera_fixed`, `tools[web_search]`, `callback_url`; webhook-only capability requires a callback URL                                                 | `providers/volcengine/video/createVideo.ts:12-99`, `providers/volcengine/index.ts:102-107,137`         |
| `wenxin`                                                                                         | `POST <base>/video/generations`                                                         | `GET <base>/video/generations?task_id=...`                                                            | `/v2` suffix removal; content array; `aspect_ratio`, `duration`, `generate_audio`, `prompt_extend`, `watermark`; `content.video_url`                                                                                                                        | `providers/wenxin/createVideo.ts:27-87,89-163`, `providers/wenxin/index.ts:40-46`                      |
| `xai`                                                                                            | `POST <base>/videos/generations`                                                        | `GET <base>/videos/<requestId>`                                                                       | `image.url`, `aspect_ratio`, `duration`, `resolution`, `size`; `video.url` on `done`                                                                                                                                                                        | `providers/xai/createVideo.ts:25-84,86-156`, `providers/xai/index.ts:140-146`                          |
| `zhipu`                                                                                          | `POST <base>/videos/generations`                                                        | `GET <base>/async-result/<inferenceId>`                                                               | `image_url` array (first frame, references, last frame); `with_audio`, `size`, `quality`, `watermark_enabled`; `video_result[0].url`                                                                                                                        | `providers/zhipu/createVideo.ts:31-87,89-173`, `providers/zhipu/index.ts:210-216`                      |

Providers without `capabilities.video_generation` return `video_unsupported`
(including `vertexai`, which does not advertise video in the frozen baseline).

### Reuse of Layer 2B assembly and security

`NewVideoRuntime` reuses `providers.Registry`, `app.Assembler`,
`resolveCredentialValues`, `Resolution.Build`, `platform/ssrf.Client`,
traceparent injection, `mapProviderUpstreamError`, and `recordSpanError`. The
common path uses `Assembler.Resolve` + `Resolution.Build`; provider overrides
use `prepareVideoOverrideCall`, which applies the same base-URL priority,
manifest/model/caller header order, auth schemes, KeyVaults decryption, and
SSRF checks without requiring an OpenAI-family protocol engine. Therefore:

- model-override base URLs and headers, manifest headers, caller headers,
  auth schemes (`bearer`, `header`, `none`), KeyVaults decryption, and inline
  credential overlays use the same priority and validation as chat/image/speech;
- `model.video.create`, `model.video.query`, and `model.video.poll` spans
  carry `provider`, `model`, `protocol`, and optional route-attempt attributes;
- every outbound video call validates both the resolved base URL and the full
  request URL with `platform/ssrf` and sends through `ssrf.Client.Do` (or an
  injected test/custom `HTTPClient` after the same validation). There is no
  direct `http.DefaultClient`, `http.Get`, or `http.Post` call;
- for the common path, `Params.ImageURL` with an `http` or `https` scheme is
  validated through the SSRF client before it is forwarded. For overrides,
  every non-empty `imageUrl`, `imageUrls`, and `endImageUrl` entry is validated;
  Google also downloads reference images through `fetchProtectedResource`
  (20 MiB/image, 64 MiB total, 30s default timeout). Data URIs pass through
  unchanged. This is an additive Go guard because most baseline providers
  forward reference strings without fetching them;
- upstream response bodies are read through a bounded reader (default 64 MiB),
  closed unconditionally for success and error paths, and canceled requests
  propagate context cancellation/deadline errors;
- API keys are redacted from error messages, codes, upstream types, request
  IDs, response bodies, and status failure messages; errors do not echo
  internal target URLs.
- `VideoOptions.FalQueueBaseURL` / `FalModelsAPIURL` / `LoadFalInputSchema`
  override the fal queue, catalog, and schema loader (defaults
  `https://queue.fal.run` and `https://api.fal.ai/v1/models`, catalog cached
  for one hour); `VideoOptions.ReferenceLimits` overrides the Google reference
  download guardrails.

### Video limits and typed errors

| Limit                           | Default                           | Option                                     |
| ------------------------------- | --------------------------------- | ------------------------------------------ |
| Create/status response body     | 64 MiB                            | `Limits.MaxResponseBytes`                  |
| Google reference image download | 20 MiB/image, 64 MiB/request, 30s | `ReferenceLimits` (`ImageReferenceLimits`) |
| fal catalog schema fetch        | 64 MiB response cap, 1h cache     | `FalModelsAPIURL`, `LoadFalInputSchema`    |

New kinds:

| Kind                     | Meaning                                                                                                                                                    |
| ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `video_unsupported`      | Missing capability, non-OpenAI protocol, adapter-only common provider, or status query/poll on a webhook-only override (`volcengine`)                      |
| `video_response_invalid` | 2xx create/status payload is empty, malformed, missing required fields, has malformed usage/error, or exceeds the response cap (common path and overrides) |

Existing kinds reused: `invalid_input`, `unknown_provider`,
`credentials_missing`, `credentials_invalid`, `unsupported_credentials`,
`ssrf_blocked`, `upstream_http`, `upstream_biz`, `upstream_network`, and
`canceled`.

### Video baseline references

- Create common path: `packages/model-runtime/src/core/openaiCompatible/createVideo.ts:126-192`.
- Query and poll common path: `createVideo.ts:41-108`.
- Payload/response/usage/poll types: `packages/model-runtime/src/types/video.ts:16-76`.
- Model ID mapping: `packages/model-runtime/src/utils/modelIdMapping.ts:1-15`.
- Common runtime dispatch and default capabilities:
  `packages/model-runtime/src/core/openaiCompatible/index.ts:129-135,466-519`.
- Completion mode resolution:
  `packages/model-runtime/src/utils/videoCompletionMode.ts:23-74`.
- Video generation parameters:
  `packages/model-bank/src/standard-parameters/video.ts:42-219`.
- Async video metadata/route types: `packages/types/src/asyncTask.ts:227,266-276`.
- Provider override implementations:
  `packages/model-runtime/src/providers/{fal,google,hunyuan,minimax,qwen,siliconcloud,wenxin,xai,zhipu}/createVideo.ts`,
  `packages/model-runtime/src/providers/volcengine/video/createVideo.ts`, and
  their `providers/*/index.ts` dispatch/capability hooks (see the mapping table
  above for exact line ranges).

### Not implemented in the video runtime

- Webhook handling/providers, background polling daemons, retry loops, async
  task persistence, completion charging, and callback URL delivery.
- Volcengine status polling (`QueryVideoStatus`/`PollVideoStatus` return
  `video_unsupported`; only webhook submission is implemented).
- Google Vertex video generation (`vertexai` does not advertise
  `video_generation` in the frozen baseline) and Gemini Omni on Vertex.
- Provider-specific model-card validation and any request behavior outside
  the frozen baseline provider files (for example pricing/cost calculation,
  where `Cost` remains unset).
- Common-path `callbackUrl` and `previousInteractionId` transmission; both are
  accepted for type parity but are not sent by the common path. Provider
  overrides send `callbackUrl` only in webhook mode (Google Omni,
  Volcengine) and `previousInteractionId` only for Google Omni continuations.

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
  URI/SSRF-protected URL conversion, usage normalization, typed errors, and
  the ComfyUI workflow dispatch adapter.
- OpenAI-compatible speech runtime (`SpeechRuntime`): TTS `/audio/speech`
  binary + SSE (`speech.audio.delta`/`speech.audio.done`/`[DONE]`/error),
  Fish Audio gateway validation and usage, MiniMax character billing, and ASR
  multipart `/audio/transcriptions` with data-URI/SSRF-protected audio sources,
  response formats, and usage conversion.
- fal music runtime (`MusicRuntime`): queue submit, built-in/generic fal input
  builders with OpenAPI schema coercion, status/result polling, track mapping,
  typed error mapping, polling helper defaults/timeouts, SSRF guard, and
  bounded/closed responses.
- OpenAI-compatible video runtime (`VideoRuntime`): `/videos` creation,
  single-shot `/videos/{id}` query and polling normalization, model-ID mapping,
  provider-specific `input_reference` shape, optional usage mapping, SSRF-safe
  HTTP, response caps, provider-aware completion capabilities, typed errors,
  and dedicated overrides for fal, Google (Omni + Veo), Hunyuan, MiniMax
  (legacy + H3), Qwen, SiliconCloud, Volcengine (webhook submission), Wenxin,
  xAI, and Zhipu.
- Provider authentication (`app/auth`): AWS SigV4 and Bedrock API-key mode,
  Vertex service-account/authorized-user/external-account ADC token exchange
  with caching/refresh and Vertex endpoint derivation, and GitHub Copilot
  token exchange/caching with typed error mapping and secret redaction.

Gaps intentionally left for later layers:

- OAuth access-token refresh for providers other than Copilot/Vertex, and the
  remaining Vertex ADC discovery/source variants listed above.
- Dedicated adapter providers (`adapter` protocol) outside the implemented
  ComfyUI image, fal music, and video surfaces, such as remaining speech
  providers and the Copilot model-routing adapter (the `github_token` auth
  scheme itself is implemented).
- Quota, rate-limit, credential store, and usage persistence implementations
  (only the ports exist here).
- Non-streaming response decoding and multimodal/embedding surfaces beyond the
  modeled normalized streaming chat request plus the OpenAI-compatible image,
  speech, and video runtimes and the fal music runtime.
- Music router/channel selection, music generation services/DB/API/async
  tasks, webhook receivers, and non-fal music providers.
- Provider-specific payload rewrites, model-ID mapping beyond the video
  runtime's `ModelIDMapping`, retries/failover, pricing/cost calculation,
  prompt cache controls, and dynamic model catalogs.
- Provider-specific reasoning/tool quirks beyond what the protocol adapters
  already encode.
