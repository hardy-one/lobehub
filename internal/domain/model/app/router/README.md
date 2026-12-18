# Model RouterRuntime (`internal/domain/model/app/router`)

This package implements the Layer 2B chat RouterRuntime on top of LOBE-631's
provider assembly and middleware chain (`internal/domain/model/app`). It owns
routing selection, per-attempt assembly, same-option retry, cross-channel
fallback, streaming fallback boundaries, typed errors, and attempt/usage
attribution. It does not reimplement protocol engines, credential resolution,
SSRF, rate limiting, quota checks, or usage recording.

```go
invoker, _ := app.New(app.Options{ /* 631 options */ })
runtime, _ := router.New(router.Options{
    ID:      "lobehub",
    Invoker: invoker,
    Routers: []router.Router{{
        ID:       "router-openai",
        Provider: "openai",
        APIType:  "openai",
        Models:   []string{"gpt-4o-mini"},
        Options: []router.Option{
            {ID: "channel-a", Provider: "openai", APIKey: keyA, BaseURL: urlA},
            {ID: "channel-b", Provider: "openai", APIKey: keyB, BaseURL: urlB},
        },
    }},
    ShouldFallbackChatAttempt: func(ctx context.Context, attempt router.AttemptRecord) (bool, error) {
        return attempt.Outcome == router.OutcomeEmpty, nil
    },
    OnAttempt: func(ctx context.Context, attempt router.AttemptRecord) error {
        // persist/observe attempt
        return nil
    },
})

result, err := runtime.Chat(ctx, router.ChatRequest{
    Request: protocol.Request{
        Model:    "gpt-4o-mini",
        Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
    },
    Metadata: map[string]any{"traceId": "trace-1", "topicId": "tpc_1"},
}, emit)
```

`Chat` emits normalized `protocol.Event` values only after an attempt produces
visible output. It returns a non-nil `*router.Result` even on failure so callers
can inspect every started attempt. `Options.Invoker` accepts any implementation
of the 631 `Invoker` interface; when nil, `router.New` builds an `*app.Invoker`
from the supplied 631 options.

### Exported API

- `New(Options) (*Runtime, error)` and `(*Runtime).Chat(ctx, ChatRequest, emit) (*Result, error)`.
- Routing preview helpers without starting attempts:
  `(*Runtime).ResolveRouters(ctx, req) ([]Router, error)`,
  `(*Runtime).ResolveMatchedRouter(ctx, req) (Router, error)`, and
  `(*Runtime).SelectRoute(ctx, req) (*RouteSelection, error)`. Returned options
  are cloned so callers cannot mutate runtime configuration.
- Attempt/outcome/usage types: `AttemptRecord`, `AttemptOutcome` (`completed`,
  `empty`, `interrupted`, `cancelled`, `failed`), `Result`, `RouteSuccess`,
  `RetryContext`, and `AddTokenUsage`/`AggregateUsage`.
- Error helpers: `Error`, `AsError`, `IsKind`, `IsNonRetryable`.
- Injection helpers: `Invoker`, `InvokeFunc`, and all `Options` callbacks.

## Configuration model

### `Router`

| Field | Meaning | Baseline / notes |
| --- | --- | --- |
| `ID`, `Name` | Router identity and display name. `ID` is reported on attempts and success events. | `RouterInstance` (`packages/model-runtime/src/core/RouterRuntime/routerOptions.ts:74`). |
| `Enabled` | `nil`/`true` enabled; `false` is dropped during `resolveRouters`. | Additive config extension over the dynamic baseline resolver. |
| `APIType` | Default runtime classification (for example `openai`, `anthropic`). Defaults to `Provider`. | `RouterInstance.apiType`. |
| `Provider` | Default LOBE-631 provider manifest ID. Channel options may override it. | Go-native bridge to 631 assembly. |
| `Protocol`, `APIMode` | Optional explicit protocol engine / API mode passed to 631 `InvokeInput`. | 631 protocol selection precedence applies (`assembly.go:79`). |
| `Protocols` | Declared protocol capabilities for `ChatRequest.AllowedProtocols` filtering. | Additive. |
| `SupportedAPITypes` | Optional declared API types; matching channels outside this set are excluded. | Additive; empty means unrestricted. |
| `Capabilities` | Optional `*providers.Capabilities`. When non-nil, `Tools`, `Streaming`, and `AudioInput` are enforced. | Additive; `nil` preserves baseline (no capability filter). |
| `BaseURLPattern` | `*regexp.Regexp` matched against `Options.BaseURL` (priority 1 after pinning). | `RouterInstance.baseURLPattern` (`routeSelection.ts:88-104`). |
| `Models` | Static model list for model matching. Empty matches no model, but the router can still be the last-router catch-all. | `RouterInstance.models` (`routeSelection.ts:106-121,124-136`). |
| `ModelsFunc` | Dynamic model resolver `func(ctx, ModelResolveContext) ([]string, error)`. Replaces `Models` for matching. | Go extension requested by L2B-6; context carries model, metadata, pricing context, base URL, tools count. |
| `APIKey`, `BaseURL`, `DefaultHeaders`, `ModelParams`, `ProviderParams` | Router-level defaults inherited by channels. | Options merge order: runtime < router < option; request values override request parameters. |
| `Options` | Ordered channels. Must contain at least one enabled channel. | `RouterInstance.options` (`RouterOptionItem | RouterOptionItem[]`, `routerOptions.ts:59,77`). |

### `Option` (channel)

| Field | Meaning |
| --- | --- |
| `ID` | Baseline `channelId`; used by pinned routes, callbacks, attempts, and usage attribution. |
| `Remark`, `Enabled`, `Weight` | Remark; enable switch (additive); baseline weight (`routerOptions.ts:69`). Weight is reported to `OnRouteSuccess` and never reorders channels; `sortRouterOptions` owns ordering. |
| `APIType`, `Provider`, `Protocol`, `APIMode` | Per-channel overrides of the router values. |
| `APIKey`, `BaseURL`, `DefaultHeaders`, `ModelParams`, `ProviderParams` | Per-channel provider/request configuration. Channel values win over router values; runtime values are the lowest default. |
| `UnsupportedMethods` | Channels listing `chat` are skipped before sorting and fallback (`routeSelection.ts:274-288`). |

`Option.Provider` falls back to `Router.Provider`, then option/router `APIType`.
A missing provider on the selected channel fails with
`invalid_configuration`.

### `Options` hooks

| Hook | Baseline equivalent | Error/panic policy |
| --- | --- | --- |
| `ResolveRouters` | Dynamic `routers(options, runtimeContext)` (`routeSelection.ts:45-78`) | Wrapped as `route_resolution`. |
| `ModelsFunc` on a router | Static `models` matching (`routeSelection.ts:106-121`) | Wrapped as `model_resolution`. |
| `SortRouterOptions` | `applySortRouterOptions` (`routeSelection.ts:160-221`) | Error/non-permutation/panic -> keep original order. Options passed to and returned from the hook are cloned; mutation cannot corrupt router config. |
| `IsImageOutputModel` | `resolveHoldReasoning` (`chatFallbackHooks.ts:12`) | Error -> false. |
| `ShouldFallbackChatAttempt` | `createChatAttemptFallbackCheck` (`chatFallbackHooks.ts:25`) | Error -> false; non-nil enables stream-terminal fallback (`createRuntime.ts:143,459`). |
| `ShouldRetryChatAttempt` | `shouldRetryChatAttempt` (`routerOptions.ts:207`, `chatStreamFallback.ts:73-99`) | Error -> false. Receives `RetryContext{Elapsed, RetryCount}`. |
| `ShouldStopFallback` | `shouldStopFallback` (`routeSelection` callers, `routeRun.ts:133-159`) | Error -> continue fallback; `true` -> stop immediately and return the attempt error. |
| `OnAttempt` | Terminal result of `onRouteAttempt` / `onRouteAttemptFinished` (`routerOptions.ts:187-188`) | Error/panic logged and ignored. |
| `OnAttemptDiscarded` | `callback.onAttemptDiscarded` (`types/chat.ts:383`, `createRuntime.ts:226-244`) | Error/panic logged and ignored. Receives the discarded empty/interrupted attempt, including usage. |
| `OnRouteSuccess` | `onRouteSuccess` / `notifyRouteSuccess` (`routeRun.ts:181-210`) | Error/panic logged and ignored; only called for `completed`. |

`MaxSameOptionRetries` is an optional safety cap. `0` (default) preserves the
baseline contract where `ShouldRetryChatAttempt` decides the limit from
`RetryCount`.

## Routing selection

`resolveRouters` uses `ResolveRouters` when set, otherwise the static `Routers`
slice. Disabled routers are dropped. Any empty result is the typed
`no_available_provider` error with message `empty providers`
(`routeSelection.ts:45-78`, baseline test
`createRuntime.test.ts:670`).

Priority, highest first:

1. **Pinned route.** `ChatRequest.PinnedRoute{RouterID, ChannelID}` finds the
   router/channel without normal matching, skips filters/sorting, and returns
   only that channel so cross-channel fallback is disabled
   (`routeSelection.ts:223-256`). Same-option retry remains available because it
   does not switch channels (`chatStreamFallback.ts:73-99`). Missing router or
   channel is typed `route_unavailable`.
2. **`BaseURLPattern`.** First enabled router whose regex matches
   `Options.BaseURL` (`routeSelection.ts:88-104`).
3. **Model match.** First enabled router whose static `Models` or dynamic
   `ModelsFunc` result contains the requested model
   (`routeSelection.ts:106-121`).
4. **Last enabled router catch-all** (`routeSelection.ts:124-136`). The baseline
   does not emit "no matching route" when a router list is non-empty; a model
   that matches nothing routes to the last router. Typed "no route" errors occur
   for empty routers, a missing pinned route, empty options, or filters removing
   every option.
5. **Option filters**, then **sorting**, then ordered fallback within the
   selected router's options:
   - Channel enable state and non-empty option list (`invalid_configuration`
     `empty provider options`, baseline `routeSelection.ts:139-158`).
   - `AllowedAPITypes` (or the baseline raw-audio allowlist `google`, `openai`,
     `vertexai`, `xiaomimimo`; `createRuntime.ts:73`,
     `routeSelection.ts:265-272`). Empty result -> `no_eligible_option`; the raw
     audio message matches `No provider route supports raw audio input for model <model>`.
   - `UnsupportedMethods` (`chat`) -> `capability_not_supported`
     (`routeSelection.ts:274-288`).
   - `AllowedProtocols`, `Router.SupportedAPITypes`, and optional
     `Router.Capabilities` (tools/streaming/raw audio) are additive filters.
   - `SortRouterOptions` receives the eligible options in a cloned slice. The
     result must be a permutation; otherwise the original order is kept
     (`routeSelection.ts:160-221`).

`PricingContext` and request metadata are passed to dynamic router/model
resolution; the core does not compute prices. `ToolsCount` is passed to dynamic
router, model, and sort hooks; capability enforcement runs only when a router
declares `Capabilities`, preserving the baseline where `toolsCount` is
diagnostic rather than a filter.

## Per-attempt assembly and configuration merge

For each attempt, the runtime builds an `app.InvokeInput` and runs it through
the supplied 631 `Invoker` (the fixed middleware chain; `app/runtime.go:175`):

```text
Tracing -> QuotaCheck -> KeyVaultsDecrypt -> SSRFGuard -> RateLimit ->
ProtocolInvoke -> UsageExtract & AsyncRecord
```

Assembled values:

- `Provider`: option -> router -> API type.
- `Protocol` / `APIMode`: option -> router. Empty values defer to 631
  `app.Assembler.Resolve` (model override / API mode / manifest).
- `Credentials.APIKey` and `Credentials.BaseURL`: option -> router -> runtime
  defaults. 631's credential resolver runs first and inline non-empty values
  overlay it field-by-field.
- `ExtraHeaders`: canonicalized merge of runtime -> router -> option -> request
  headers. 631 treats `ExtraHeaders` as the highest-priority header layer (over
  manifest, model override, and auth headers).
- `Request` model fields: requested `Temperature`/`MaxTokens` win; otherwise
  option -> router -> runtime defaults. `Stream` defaults to `true` (baseline
  `payload.stream !== false`), is overridden by option -> router -> runtime
  `ModelParams.Stream`, and finally by `ChatRequest.Stream` when non-nil.
  `ChatRequest.Request.Stream` is overwritten by this resolved value.
- `Attempt`: a `*model.UsageAttempt` carrying request/attempt/runtime/router/
  channel/option index and cloned metadata. 631 copies it into
  `UsageRecord.Attempt` and trace attributes.
- `ProviderParams`: merged router/option maps, copied onto the attempt for
  observability. Arbitrary provider init parameters are not yet consumed by 631
  assembly (see Gaps).

## Attempt outcome and records

One `AttemptRecord` is produced per attempt and passed to `OnAttempt` exactly
once at terminal state. `Result.Attempts` preserves every record in order;
`Result.Serving` points to the completed attempt and `Result.ServingUsage` is
its usage. `Result.TotalUsage` (and `router.AggregateUsage`) sums usage across all
attempts, including failed and discarded ones.

| Outcome | When | `Error` / terminal handling |
| --- | --- | --- |
| `completed` | Stream emitted visible output and ended cleanly, or non-streaming body reached EOF without error. | `Success=true`; buffered events flushed; `OnRouteSuccess` runs. |
| `empty` | Streaming request ended with no visible text, reasoning, or tool-call output. Refusal finish reasons (`refusal`, `content_filter`, `safety`, `sensitive`, `prohibited_content`, `blocklist`, `spii`) produce `model_refusal`; otherwise `empty_completion`. | Can retry/fallback only before commit when configured. |
| `interrupted` | A 2xx stream error/decode failure (`upstream_stream`), an error after visible output, or a protocol error event. | Once committed, fallback/retry is forbidden. |
| `cancelled` | Context cancellation, deadline expiry, or a 631 `canceled` error. | Never retried or failed over; returns typed `canceled`. |
| `failed` | Pre-response failure (HTTP error, network error, quota/rate/credential/config failure). | May advance to the next channel if retryable. |

`AttemptRecord` fields include `RequestID`, `AttemptID`, `RuntimeID` (baseline
`providerId`), `RouterID`, `ChannelID`, `OptionIndex`, `APIType`, `Provider`,
`Protocol`, `Model`, `Remark`, `UserID`, `Streaming`, `Weight`, `Outcome`,
`Success`, `Committed`, `Error`/`ErrorKind`/`ErrorType`/`StatusCode`/`Category`,
`Duration`, `StartedAt`/`CompletedAt`, `FinishReason`, `Usage`, cloned
`Metadata`, merged `ProviderParams`, `NonRetryable`/`NonRetryableReason`, and
`Discarded`/`DiscardedReason` (`retry` or `fallback`).

Request metadata reaches:

- `AttemptRecord.Metadata` and `model.UsageAttempt.Metadata` (deep-cloned by
  `model.CloneMetadata`),
- the 631 invocation span (`route.request_id`, `route.attempt_id`,
  `route.runtime_id`, `route.router_id`, `route.channel_id`,
  `route.option_index`, `route.trace_id`, `route.metadata` JSON), and
- the parent `model.route` span (`route.request_id`, `route.trace_id`).

## Fallback and retry decision table

`ShouldFallbackChatAttempt != nil` enables the stream-terminal fallback path
(baseline `createRuntime.ts:143,459`). Without it, a terminal `empty` or
`interrupted` attempt is returned to the caller and is not retried/failed over;
pre-response `failed` attempts still advance across channels using error
classification, matching the baseline warning path.

| Situation | Stream fallback enabled | Stream fallback disabled |
| --- | --- | --- |
| Attempt `completed` | Commit and return; `OnRouteSuccess`. | Commit and return; `OnRouteSuccess`. |
| `empty`/`interrupted` before any emitted output | Call `ShouldRetryChatAttempt` first. If true: increment retry count, discard attempt (`OnAttemptDiscarded`), retry same channel. Otherwise if another channel exists and `ShouldFallbackChatAttempt` true: discard and advance. Otherwise return terminal error. | Return attempt error immediately. |
| `empty`/`interrupted` after visible output emitted (`Committed=true`) | Return attempt error immediately; never retry/fallback. | Same. |
| `cancelled` | Return typed `canceled`; no retry/fallback. | Same. |
| `failed`, non-retryable (see below) | Return original error immediately. | Return original error immediately. |
| `failed`, retryable | If `ShouldStopFallback` true: return original error. Otherwise advance to next channel. When the last channel fails: typed `all_attempts_failed` wrapping the last error and carrying all attempts. | Same. |

Same-option retry semantics match the baseline tests
(`createRuntime.sameOptionRetry.test.ts:77,114,142,162`):

- Trigger only for an uncommitted terminal `empty` or `interrupted` attempt;
  never after visible output (text, non-held reasoning, or tool-call delta).
- `ShouldRetryChatAttempt` receives `RetryContext{Elapsed, RetryCount}`. The
  baseline has no built-in retry cap; tests use `retryCount < 2` for three total
  attempts. `MaxSameOptionRetries` can add an optional cap.
- Buffered events from a retried/fallback attempt are discarded. `OnAttempt`
  receives the terminal attempt record and `OnAttemptDiscarded` receives the
  discarded record with its usage so callers can account for billed attempts.
- `retryCount` is request-scoped and increments across same-option retries.
- A pinned route still allows same-option retry but has only one option, so it
  cannot fall back across channels.

Visible-output boundary:

- Non-whitespace `TextDelta` commits.
- Non-whitespace `ReasoningDelta` commits unless reasoning is held
  (`IsImageOutputModel` / `HoldReasoning`; baseline image-output behavior).
- Any non-empty `ToolCallDelta` commits.
- `Usage`, `Done`, and errors do not commit by themselves.
- Before commit, all events are buffered; a discarded attempt leaks nothing to
  the caller. Buffered events are flushed in order on commit. A committed
  consumer-emit failure aborts the attempt and never triggers fallback.
- `Stream=false` commits buffered events at EOF and completes without
  stream-terminal fallback (baseline `createRuntime.test.ts:1043`).

## Error classification

`IsNonRetryable` ports `shouldStopFallbackForError`
(`packages/model-runtime/src/utils/routeFallback.ts:7-62,165-173`) in this order:

1. 631 error kind: `canceled`, `invalid_input`, `unknown_provider`,
   `unsupported_protocol`, `unsupported_credentials`, and `ssrf_blocked` stop.
   Channel-level credential/rate/quota failures follow the normalized error type
   and may fall back.
2. Normalized `providers.ErrorType`: `context_window_exceeded`,
   `request_body_too_large`, `input_file_too_large`, `invalid_ollama_args` stop;
   `invalid_api_key`, `permission_denied`, `rate_limit_exceeded`,
   `insufficient_quota`, `model_not_found`, `provider_network_error`,
   `stream_chunk_error`, and token/credential error types allow fallback.
3. Content-filter code/type/category stops.
4. Fallback HTTP statuses `401, 403, 404, 408, 409, 423, 425, 429` allow
   fallback and take precedence over terminal message phrases (for example a
   429 containing "unable to process input image" still falls back).
5. Fallback error codes (`invalid_api_key`, `insufficient_quota`,
   `rate_limit_exceeded`, `model_not_found`, ...) allow fallback; terminal codes
   (`context_length_exceeded`, `invalid_request_error`, `invalid_schema`, ...)
   stop.
6. Fallback message patterns (`rate limit`, `quota`, `timeout`, `overloaded`,
   ...) allow fallback; terminal message patterns (`context length exceeded`,
   `invalid request`, `unsupported parameter`, ...) stop. Image-decoding
   patterns report `NonRetryableReason="imageDecode"`.
7. Otherwise fallback is allowed (baseline default).

## Usage attribution

LOBE-631 changes are additive and backwards-compatible:

- `app.InvokeInput.Attempt *model.UsageAttempt` (optional).
- `model.UsageRecord.Attempt *model.UsageAttempt` (optional).
- `model.CloneMetadata` deep-copies metadata for async safety.

For every attempt that reaches 631 `ProtocolInvoke`, the existing async
`model.UsageRecorder` receives exactly one `UsageRecord` with the original 631
fields plus `Attempt{RequestID, AttemptID, RuntimeID, RouterID, ChannelID,
OptionIndex, Metadata}`. The attempt-level `Usage` captured from the stream is
also exposed synchronously on `AttemptRecord.Usage` for retry/fallback policy
and discarded-attempt accounting. Failed attempts retain their usage when the
provider emitted a usage event before failing. No database persistence is
implemented.

## Typed errors

| Kind | Meaning |
| --- | --- |
| `no_available_provider` | Static or dynamic router resolution returned no enabled routers (`empty providers`). |
| `route_unavailable` | Pinned router or channel disappeared. |
| `route_resolution` | Dynamic router resolver returned an error or panicked. |
| `model_resolution` | Dynamic `ModelsFunc` returned an error. |
| `no_eligible_option` | Enabled filters (API type, protocol, declared API types, disabled options) removed every channel. |
| `capability_not_supported` | Every channel marks `chat` unsupported or fails declared capabilities. |
| `invalid_configuration`, `invalid_request` | Empty options, missing provider, missing model, runtime init failure. |
| `empty_completion` | Terminal empty streaming completion after retries/fallback exhausted. Contains all attempts. |
| `model_refusal` | Empty completion with a provider policy-refusal finish reason. |
| `stream_interrupted` | Uncommitted interrupted stream after fallback/retry exhausted; wraps the attempt error. |
| `all_attempts_failed` | Every channel failed with a retryable error; wraps the last error and carries all attempts. |
| `canceled` | Context cancellation or deadline expiry; `errors.Is` matches `context.Canceled` / `context.DeadlineExceeded`. |

Non-retryable errors, `ShouldStopFallback=true`, committed-stream errors, and
stream-fallback-disabled terminal errors are returned immediately (preserving the
original error identity where applicable). `AttemptRecord` still records the
failure. Router errors implement `Unwrap`, and `AsError`/`IsKind` are provided.

## Baseline references (`5270b46b30a`)

Adopted behavior:

- Router/option config and hook contracts:
  `packages/model-runtime/src/core/RouterRuntime/routerOptions.ts:59-78,181,187-225`.
- Router resolution, baseURL/models/last-router priority, option normalization,
  sorting, pinning, and filtering:
  `packages/model-runtime/src/core/RouterRuntime/routeSelection.ts:45-78,80-137,139-158,160-221,223-256,258-305`.
- Attempt lifecycle, hooks, and route success:
  `packages/model-runtime/src/core/RouterRuntime/routeRun.ts:47-224`,
  `routeAttempt.ts:5-48`, `attemptErrors.ts:4-9`.
- Attempt-scoped usage identity:
  `packages/model-runtime/src/core/RouterRuntime/attemptIdentity.ts:27-43`.
- Chat streaming attempt observation and empty/refusal outcomes:
  `packages/model-runtime/src/core/RouterRuntime/chatAttempt.ts:83-311`.
- Buffered streaming fallback, same-option retry decision, and discard:
  `packages/model-runtime/src/core/RouterRuntime/chatStreamFallback.ts:35-205`,
  `chatFallbackHooks.ts:12-34`.
- Chat/fallback entry points and raw-audio allowlist:
  `packages/model-runtime/src/core/RouterRuntime/createRuntime.ts:73,143-253,255-389,442-510`.
- Route fallback error classification:
  `packages/model-runtime/src/utils/routeFallback.ts:7-62,165-190`.
- Behavioral test sources: `createRuntime.routeOrder.test.ts:24`,
  `createRuntime.sameOptionRetry.test.ts:77,114,142,162`,
  `createRuntime.usageAttribution.test.ts:56-127`,
  `createRuntime.requestMetadata.test.ts:26-64`,
  `createRuntime.abort.test.ts:55`,
  `createRuntime.hookContract.test.ts:72`,
  `createRuntime.test.ts:670,776,1043,1082,1107,1168,1204,1249,1317,1340,1391,1468,1511,1550,1573,1698,1735,1766,1799,1846,1892,1922,1957,2008,2036,2064,2090,2134,2180,2223,2824,2853,2909,2931,2955,2978,3008,3034`.

### Not adopted / deliberate differences

- **No cross-router fallback chain.** Baseline `selectRouteOptions` selects one
  matched router and falls back across that router's ordered options/channels
  (`routeSelection.ts:258-305`); it does not fall back to other routers.
- **No decision runtime, multimodal generation (image/video/music/TTS/ASR),
  embeddings/generateObject/textToSpeech/transcribe, music polling, or video
  polling/webhook** in this task. `Chat` only implements chat streaming.
- **No pricing/cost calculation, speed metrics, provider diagnostics payloads,
  or `ModelEmptyCompletionDiagnostics`.** Token usage is captured and
  aggregated, but USD cost is not computed. Baseline cost-based policies
  (`createRuntime.sameOptionRetry.test.ts:72,125`) map to `Usage` presence/tokens
  or caller policy in Go.
- **No intermediate `completionPending` attempt event.** Go `Chat` is synchronous
  through stream completion, so `OnAttempt` reports each attempt once at its
  terminal outcome instead of the baseline pre-stream `onRouteAttempt` plus
  `onRouteAttemptFinished` pair. `AttemptRecord.Committed` distinguishes
  committed output.
- **No mutation of caller metadata with `metadata.routeAttempt`.** Baseline
  `attachRouteAttemptMetadata` (`attemptContext.ts:11-19`) and
  `validateRouteAttemptContext`'s development-only diagnostic throw
  (`attemptContext.ts:21-63`, `createRuntime.test.ts:142-354`) are replaced by
  explicit `Result.Serving`, `AttemptRecord`, `UsageRecord.Attempt`, and
  `OnRouteSuccess` data. Caller metadata maps are cloned rather than mutated.
- **`OnAttempt` + `OnAttemptDiscarded` replace callback-oriented client
  callbacks.** There is no `onUsage` variant on the attempt options; usage is on
  `AttemptRecord.Usage`, `Result.TotalUsage`, and 631's `UsageRecorder`.
- **Provider-specific init parameters** (`region`, `sdkType`,
  `modelIdMapping`, gateway-specific knobs) are preserved in `ProviderParams`
  for observability but are not yet consumed by 631 assembly.
- **`Router.Enabled`, `ModelsFunc`, `AllowedProtocols`,
  `SupportedAPITypes`, `Capabilities`, `MaxSameOptionRetries`, and typed
  `AllAttemptsFailed` aggregation** are additive Go extensions; default zero/nil
  values preserve baseline behavior.
- **Model discovery (`models()`), `onRouteSuccess` affinity storage, deferred
  route request tasks (`scheduleRouteRequestSettled`), and request-task
  management** are outside this task.

## Gaps

- Decision runtime (`runDecision`), image/video/music/TTS/ASR adapters, and
  video/music polling and webhook surfaces.
- Pricing/cost computation, pricing-aware dynamic filtering beyond forwarding
  `PricingContext`, and usage database persistence (a port exists; no store).
- Provider-specific payload rewrites, model-ID mapping, provider init options
  beyond 631 assembly, and advanced capability matrices.
- Request-scoped async work tracking (`scheduleRouteRequestSettled` equivalent)
  and route-affinity storage.
- Streaming non-chat methods, tool-call execution semantics, and richer
  diagnostics (grounding/image counts) that are not represented in 631's
  normalized event set.

## Tests

All tests run offline with injected fake invokers and loopback `httptest`
servers, without skips:

```bash
go test -count=1 ./internal/domain/model/...
go vet ./internal/domain/model/...
golangci-lint run ./internal/domain/model/...
go build ./...
```

- `selection_test.go`: dynamic/empty routers, priority matrix, dynamic models,
  API type/protocol/capability/unsupported-method filters, sort permutation and
  failure handling, pinned routes.
- `fallback_test.go`: cross-channel and multi-hop fallback, non-retryable
  classification, `shouldStopFallback`, all-attempts-failed aggregation,
  same-option retry budget/discard, stream commit boundaries (text, reasoning,
  held reasoning, tool calls), non-streaming completion, cancellation/timeouts.
- `attempt_test.go`: configuration merge and headers, attempt record fields,
  metadata closure, outcome matrix, usage aggregation, callback isolation, and
  error classification.
- `integration_test.go`: real 631 assembly + middleware + OpenAI Chat SSE via
  `httptest`, HTTP-429 -> SSE fallback, usage attribution, and empty-stream
  fallback.
- `internal/domain/model/app/attempt_attribution_test.go`: 631 usage record and
  span attribute propagation for `InvokeInput.Attempt`.
