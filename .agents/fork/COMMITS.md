# Fork Commit Ledger (`hardy-one/lobehub` `next`)

This ledger tracks every commit carried on `next` ahead of `upstream/canary`.

- **Key**: exact commit subject (never commit hash, which changes on every rebase).
- **Maintenance rules**: see `AGENTS.md` -> **Fork Maintenance**.
  - On rebase conflict, check the entry's **Purpose** against `upstream/canary` first; if upstream already achieves the same outcome in another shape, drop the fork commit and delete its entry here.
  - When upstream behavior shifts in an area a fork commit still overrides, update the **Upstream** bullet.
  - When adding, amending, squashing, or dropping commits on `next`, update this ledger in the same change.

---

## 1. Mobile, PWA, Theme, Editor & UI Rendering

### ✨ feat(theme): add Solarized and Catppuccin neutral presets
- **Purpose**: Reduce dark-mode glare from near-black backgrounds by adding Solarized and Catppuccin neutral palettes with distinct page, container, and elevated surface steps.
- **Upstream**: `ThemeSwatchesNeutral` exposes only `@lobehub/ui`'s five built-in neutral palettes regardless of appearance mode, and `AppTheme` passes `neutralColor` directly without mode filtering.
- **Fork**: Registers five 13-step neutral scales (`solarized`, `catppuccin-mocha`, `catppuccin-macchiato`, `catppuccin-frappe`, plus light-mode `catppuccin-latte`) via `registerLobeNeutral`, filters the swatch picker by active appearance mode, and falls back to `defaultNeutralColor` when switching to an incompatible appearance.

### ✨ feat(shell): use the dark page colour for web shells and auth fallback
- **Purpose**: Eliminate pure `#000` flashes on dark-mode first paint, auth fallback views, and browser chrome by aligning them with the `#1a1b1d` dark page surface.
- **Upstream**: `index.html`, `index.auth.html`, `index.workbench.html`, and `AuthErrorBoundary` hardcode `#000` in dark mode; `index.html` lacks `<meta name="theme-color">` and system dark-mode CSS fallback.
- **Fork**: Adds shared surface tokens (`#f8f8f8` / `#1a1b1d`), `ThemeColorMeta`, and `themeColor` helpers; updates the three HTML shells and `AuthErrorBoundary` to `#1a1b1d`, and adds `theme-color` meta tags plus an inline first-paint sync script in `index.html`.

### ✨ feat(pwa): make the app installable on phones
- **Purpose**: Enable standalone mobile PWA installation without Android maskable icon cropping, stale root-scoped Service Workers trapping phones in the desktop shell, or repeated install prompts.
- **Upstream**: `index.mobile.html` lacks PWA manifest, `apple-touch-icon`, `viewport-fit=cover`, and `theme-color`; `manifest.ts` uses `#000000` and `maskable` icons; Workbox precaches `html` without copying SW assets to `public/_spa`; no SW cleanup/registration or mobile install prompt exists.
- **Fork**: Adds mobile PWA meta tags, safe-area viewport, and `#1a1b1d` surface color; drops `maskable` icons from the manifest; removes `html` from Workbox precaching and copies `sw.js`/`workbox-*.js` into `public/_spa/`; unregisters legacy `/` Service Workers on both web and mobile before registering `/_spa/sw.js` on mobile; mounts `ThemeColorMeta` and a dismissible mobile `PWAInstall` prompt.

### ✨ feat(mobile): paint MobileNavLayout container surface and fix isMobile precedence
- **Purpose**: Give mobile scroll areas a distinct container background surface and prevent desktop bundle flags from overriding server-reported mobile state.
- **Upstream**: `MobileNavLayout` leaves its background transparent to `body`; `SPAGlobalProvider` evaluates `(serverConfig?.isMobile ?? typeof __MOBILE__ !== 'undefined') ? __MOBILE__ : false`, which returns `false` whenever `__MOBILE__` is `false`; `clientMetadata.ts` does not export `isMobileClient`.
- **Fork**: Paints `MobileNavLayout` with `cssVar.colorBgContainer`, fixes `SPAGlobalProvider` to prefer `serverConfig?.isMobile` before falling back to `__MOBILE__`, and exports `isMobileClient(userAgent)` in `clientMetadata.ts`.

### ✨ feat(mobile): make the phone composer controls reachable
- **Purpose**: Make mobile chat input usable by letting Enter insert newlines, exposing model parameters and token details without hover or desktop sidebars, compacting model triggers, and supporting full-viewport expand.
- **Upstream**: `InputEditor` handles Enter identically on mobile and desktop; `Plus` parameter settings toggle the desktop sidebar; `TokenTag` requires hover at desktop size; model selectors always display full model names; composer expand relies on a desktop portal container ref.
- **Fork**: Dispatches paragraph breaks on mobile Enter; turns mobile `Plus` parameters into a viewport-bounded submenu rendering `<Controls variant="sidebar" />`; switches mobile `TokenTag` to click with smaller dimensions; collapses selected model triggers to icon plus chevron on mobile; uses `fixed` `100vw x 100dvh` safe-area fullscreen when no desktop container ref exists; replaces `ModelCatalogSelector` submenu arrows with a matching inline SVG triangle.

### ✨ feat(mobile): add fullscreen agent profile, new-topic button, and reorganized phone navigation
- **Purpose**: Provide a dedicated mobile agent profile screen and chat header new-topic button while simplifying the phone bottom bar and moving secondary destinations into the Profile tab.
- **Upstream**: Mobile `/agent/:aid/profile` reuses the desktop profile view; `AgentCategory` retains a legacy `Prompt` tab; mobile `ChatHeader` has no new-topic button; the bottom `NavBar` shows three tabs (Chats, Market, Me) and Profile lacks Agents/Tasks/Market links.
- **Fork**: Adds a dedicated fullscreen `MobileAgentProfile` route, adds `NewTopicButton` with auto-sized header slots in mobile `ChatHeader`, removes the legacy `Prompt` settings tab, trims the bottom `NavBar` to two tabs (renaming Chats to Agents and dropping Market), and adds Agents, Tasks, and Market entries under Profile.

### ✨ feat(mobile): refine phone session list, placeholders, CLI tags, and search actions
- **Purpose**: Tighten mobile session list typography, remove desktop hotkey hints from mobile input placeholders, and add CLI badges and row actions to mobile agent lists and search results.
- **Upstream**: Mobile `CollapseGroup` headers use a filled background band; `ListItem` headings lack explicit typography constraints; mobile input placeholders display desktop `<hotkey>` hints; mobile agent lists and `AgentSearchList` omit heterogeneous CLI badges, pin indicators, action menus, and a working create-group modal.
- **Fork**: Removes the header fill band and refines heading typography; adds mobile-specific placeholders without hotkeys; renders heterogeneous CLI tags on mobile agent rows and search results; adds pin badges, dropdown row actions, and `useCreateGroupModal` to `AgentSearchList`; exposes `heterogeneousType` and `updatedAt` on `AgentRow`.

### 🐛 fix(chat-input): project composer text via markdown writers without escaping
- **Purpose**: Stop remark serialization from backslash-escaping ordinary characters, inflating blank lines, or leaving trailing spaces after full-width punctuation when sending or re-editing composer text, while preserving formatting and topic reference tags.
- **Upstream**: `ChatInput` and `EditorModal` read content via `getDocument('markdown', { format: false })`, which runs remark escaping; `ReferTopicNode` has no `toTag()`; `groupOfBlock` in `messageIndex.ts` only indexes `assistantGroup` and omits `supervisor`.
- **Fork**: Adds `readEditorText.ts` to serialize blocks directly through Lexical `markdownWriters` (joining non-empty blocks with `\n\n`, skipping cursor nodes, trimming trailing spaces after full-width punctuation, emitting `<refer_topic ... />` via `ReferTopicNode.toTag()`, and falling back to plain-text projection when markdown writers are absent); includes `supervisor` in `isTurnGroup` and adds optional `taskCompletions` to `UIChatMessage`.

### 🐛 fix(markdown): keep streaming formulas and tables intact
- **Purpose**: Prevent unclosed LaTeX delimiters during streaming from letting regex preprocessing rewrite Markdown table pipes (`|`) into `\vert{}`, and silence strict-mode KaTeX warnings during streaming validation.
- **Upstream**: `@lobehub/ui`'s `useMarkdownContent` preprocesses the entire streaming string regardless of unclosed formula delimiters; `@lobehub/streamdown` validates LaTeX with default/warn KaTeX strictness.
- **Fork**: Patches `@lobehub/ui` with `findSafeBoundary` so LaTeX preprocessing stops before unclosed `\(`, `\[`, `$$`, or code fences (leaving single `$` untouched), and patches `@lobehub/streamdown` to set `strict: false` in streaming formula validation.

### ✨ feat(markdown): copy formulas as LaTeX source
- **Purpose**: Allow users copying rendered math formulas from chat messages to get editable `$...$` / `$$...$$` LaTeX source instead of broken rendered glyphs.
- **Upstream**: `MarkdownMessage` renders KaTeX formulas without loading `katex/contrib/copy-tex`.
- **Fork**: Adds a retryable `loadOnce` helper and lazy-loads `katex/contrib/copy-tex` once on `MarkdownMessage` mount to intercept formula copy events.

### 💄 style(sidebar): give idle topics a placeholder icon
- **Purpose**: Eliminate the blank leading gap on ordinary idle topics in the sidebar list.
- **Upstream**: Idle topics without a workspace avatar, creator avatar, running spinner, or source icon render an empty 16px transparent `<span>`.
- **Fork**: Renders a muted `Hash` (`#`) placeholder icon for idle topics, keeping the empty `<span>` only during the active topic's masked running-tail window to avoid flicker.

### 🐛 fix(editor): stop overwriting clipboard text/plain with escaped markdown
- **Purpose**: Preserve native plain text when copying from `@lobehub/editor` instead of overwriting `text/plain` with escaped Markdown syntax.
- **Upstream**: `@lobehub/editor`'s `COPY_COMMAND` handler unconditionally calls `clipboardData.setData('text/plain', markdown)` after Lexical populates clipboard data.
- **Fork**: Patches `@lobehub/editor` (plugin and headless builds) to write Markdown into `text/plain` only when Lexical did not already populate `text/plain` (such as image-only selections), keeping Markdown in `text/markdown`.

### ✨ feat(model-icons): add plant icons for routed model groups
- **Purpose**: Give custom routed model groups (`group/maple`, `group/sage`, `group/fern`, `group/moss`) dedicated icons that scale stroke weight cleanly across sizes and themes.
- **Upstream**: `LobeIcons` only matches brand models and `@lobehub/icons` entries.
- **Fork**: Adds `plantModel.ts` and `PlantModelIcon.tsx` with four 48x48 SVGs, light/dark palettes, and size-adaptive stroke widths, intercepted in `ModelIcon`.

### ⚡️ perf(shell): cache SPA assets from the app itself
- **Purpose**: Apply proper SPA asset caching headers on self-hosted deployments without caching unhashed files like `sw.js` as `immutable`.
- **Upstream**: SPA cache headers exist only in `vercel.json`, omit `/_spa-auth`, and mark all `/_spa/(.*)` files `max-age=86400, immutable`.
- **Fork**: Moves SPA cache rules into `define-config.ts` `headers()` covering both `/_spa` and `/_spa-auth`: unhashed files default to `no-cache, must-revalidate`, while the six content-hashed asset subdirectories (`assets`, `devtools`, `i18n`, `model-bank`, `shiki`, `vendor`) get `public, max-age=31536000, immutable`.

### 🐛 fix(token): keep TokenTag visible at low context usage (#74)
- **Purpose**: Keep the context-window token usage pill and breakdown popover accessible from the beginning of a conversation.
- **Upstream**: `TokenTag` returns `null` whenever `maxTokens > 0 && totalToken / maxTokens <= 0.5`.
- **Fork**: Removes the 50% minimum threshold so `TokenTag` renders at any context utilization level.

---

## 2. Model Catalog, Magpie Gateway & Model Runtime

### ✨ feat(model-bank): expand OpenCode Go/Zen catalogs and add per-model sdkType routing
- **Purpose**: Track full OpenCode Go and Zen model catalogs split by vendor and route each model through its actual wire protocol (Anthropic, Google, OpenAI Responses, or Chat Completions).
- **Upstream**: OpenCode Go and Zen each use a single catalog file without `sdkType`; Zen statically mounts `zenModels` and lacks native Gemini routing; Go fetches `models.dev` synchronously; `modelParse.ts` matches exact IDs only with remote values taking precedence; model refresh skips `settings` merging and drops custom model metadata.
- **Fork**: Splits Go (36 models) and Zen (85 models) into per-vendor files with `sdkType` and empties Zen's static `chatModels`; adds end-to-end `ModelSdkType` persistence and routing (`modelSdkRouting.ts`, single-flight `modelsDev.ts`, 4-way `opencodeGateway.ts` with native Gemini URL rewriting and `x-opencode-session`); changes `modelParse.ts` to strip slash prefixes and prefer `model-bank` over remote fields; merges `settings` and empty/`id`-equal display names on refresh while preserving custom model metadata; omits missing Google display names/token limits and adds `LOBE_USER_AGENT` on Google requests.

### ✨ feat(runtime): identify outbound requests as LobeHub
- **Purpose**: Standardize outbound HTTP `User-Agent` headers as `lobehub/<version>` across runtimes, link parsers, and quota samplers.
- **Upstream**: No shared UA constant exists; `openaiCompatible` sends no default UA, while other clients either omit it or hardcode inconsistent strings such as `LobeChat/1.0` or `LobeHub/<version>`.
- **Fork**: Defines `LOBE_USER_AGENT` in `@lobechat/const`, injects it by default via `withLobeUserAgent` in `openaiCompatible` (overridable by provider headers), and adopts it across OpenAI/Azure/Ollama/Replicate/Vertex/Volcengine/GitHub Copilot providers, `uriParser`, and `kimiCode/quotaSampler`.

### 🔇 fix(model-runtime): stop warning when Gemini schema is sanitised
- **Purpose**: Remove noisy `console.warn` output during routine Gemini tool and structured-output schema sanitization.
- **Upstream**: `sanitizeGeminiSchema` logs `console.warn` whenever stripping invalid `enum` or `required` fields.
- **Fork**: Strips those invalid fields silently without logging warnings.

### 🐛 fix(agent-runtime): read the window size from the user’s model record
- **Purpose**: Prevent custom-provider or user-configured long-context models from falling back to the 128k compression budget when absent from `model-bank`.
- **Upstream**: `createAgentRuntime` reads `contextWindowTokens` only from static `model-bank` via `getModelPropertyWithFallback`.
- **Fork**: Adds `resolveContextWindowTokens` to query `AiModelModel.findByIdAndProvider` first when `serverDB` and `userId` are available, falling back to `model-bank` on miss or error.

### 🐛 fix(model-list): preserve manual abilities on refresh
- **Purpose**: Keep user-edited model ability toggles intact across remote model list refreshes without freezing untouched abilities.
- **Upstream**: Remote list refresh rebuilds abilities from remote data and overwrites user overrides on remote models.
- **Fork**: Adds `settings.manualAbilities` to record ability keys changed in `updateAiModelsConfig`, preserves explicit `false` values from remote lists, and merges non-custom models in `manualAbilities > remote > existing` order on refresh.

### 🐛 fix(model-runtime): read model ids through a gateway's namespace
- **Purpose**: Let OpenAI protocol detection recognize models served behind multi-segment gateway or routing prefixes (such as `remote-magpie/group/gpt-6-luna` or `workbuddy/gpt-6-luna`).
- **Upstream**: `providers/openai/modelId.ts` only strips direct `codex/` or `openai/` prefixes and checks raw IDs against `responsesAPIModels`.
- **Fork**: Adds `stripGatewayNamespace` to locate the first OpenAI model segment after `/` while preserving `codex/` (Responses) vs `openai/` (OpenRouter Chat Completions) semantics, and applies it across normalization and static rule lookups.

### ✨ feat(magpie): read the gateway's modalities, prices and names over model-bank's (#14)
- **Purpose**: Let Magpie gateway metadata (modalities, pricing, display names, context/output limits) override static `model-bank` cards and propagate `audio` capability end-to-end.
- **Upstream**: `magpie/index.ts` only maps image input (`vision`), ignoring audio, video, image output, and pricing; `ChatModelCard` and client refresh lack `audio`; `modelParse.ts` prefers `model-bank` after the OpenCode commit.
- **Fork**: Adds `preferCardValues` to `modelParse.ts` (enabled for Magpie so gateway capabilities, limits, names, and prices win over `model-bank`), maps `audio`, `video`, `imageOutput`, and per-token pricing in `magpie/index.ts`, and wires `audio` through `ChatModelCard` and client model refresh.

### 🐛 fix(magpie): read tool calls from the gateway (#31)
- **Purpose**: Detect tool-calling support for Magpie routed groups and uncataloged models directly from gateway metadata.
- **Upstream**: `magpie/index.ts` ignores gateway tool capability fields and relies solely on `model-bank`'s `abilities.functionCall`.
- **Fork**: Reads boolean `tool_call` or `'tools'` in `supported_parameters` from Magpie cards, falling back to `model-bank` only when absent.

### 🐛 fix(model-runtime): tolerate image usage without token breakdown (#33)
- **Purpose**: Prevent image generation jobs from failing when OpenAI-compatible gateways omit `usage.input_tokens_details`.
- **Upstream**: `convertOpenAIImageUsage` dereferences `usage.input_tokens_details.image_tokens` and `.text_tokens` directly, throwing `TypeError` when the breakdown is missing.
- **Fork**: Treats `input_tokens_details` as optional, attributing `input_tokens` to text tokens with `0` image input tokens and falling back `total_tokens` to input plus output.

### ✨ feat(magpie): fetch the gateway's image, video and decision models (#35)
- **Purpose**: Discover image, video, and decision models hosted on Magpie so LobeHub's media and decision selectors can use them.
- **Upstream**: `fetchMagpieModels` calls `client.models.list()` without extra headers, receiving only chat models and dropping duplicate IDs.
- **Fork**: Sends `X-Magpie-Drawers`, `X-Magpie-Videomakers`, and `X-Magpie-Deciders` headers, maps `kind` to model `type`, supplies default `CHAT_MODEL_IMAGE_GENERATION_PARAMS` for uncataloged drawers, and merges chat+image duplicate IDs into a single `type: 'chat'` card with `imageOutput: true`.

### ✨ feat(magpie): read the gateway's own price and the model's search
- **Purpose**: Support Magpie's native per-million and volume-tiered pricing (`magpie_price`) and `web_search` capability while avoiding search tags on embedding models.
- **Upstream**: Magpie parses only flat single-token `pricing`, sends no price header, and ignores `web_search`.
- **Fork**: Sends `X-Magpie-Prices: '1'`, parses `magpie_price` (fixed or ascending `tiered`/`volume` tiers) before falling back to `pricing`, sets `search: true` from `web_search`, and clears `search` on `embedding` models.

### 🐛 fix(model-runtime): add structured output diagnostics, conservative JSON repair, and content fallback
- **Purpose**: Improve resilience and diagnosability of `generateObject` when gateways treat forced tool calling as advisory or emit minor JSON syntax defects, and honor explicit `apiMode`.
- **Upstream**: `StructuredOutputError` carries only a message; `parseStructuredToolArguments` runs a single `JSON.parse`; empty `tool_calls` throws immediately; `generateObject` ignores `payload.apiMode` and lacks tool-calling fallback on Responses.
- **Fork**: Adds `reason` and protocol/truncation `context` to `StructuredOutputError` (including `jsonErrorMessage`, plus up to 700-char snippets when `DEBUG_STRUCTURED_OUTPUT=1`); applies up to 4 conservative repairs on non-truncated JSON (trailing text or leading extra `}`); wires `payload.apiMode` into `shouldUseResponsesForGenerateObject`; lifts `json_schema` unsupported fallback to cover Responses; adds a Chat Completions fallback that parses JSON object text in `message.content` into a synthetic tool call when `tool_calls` is empty.

### ✨ feat(magpie): offer the gateway's reasoning levels when model-bank has no card
- **Purpose**: Expose reasoning-effort selectors for Magpie models that lack a `model-bank` card but report supported reasoning levels from the gateway.
- **Upstream**: `magpie/index.ts` reads `settings.reasoningEffort` exclusively from `model-bank` and only uses gateway `reasoning_levels` to flip `reasoning: true`.
- **Fork**: Adds `gatewayEffort` to build `settings.reasoningEffort` from valid gateway `reasoning_levels` / `supported_reasoning_levels` when `model-bank` has no `reasoningEffort` and `reasoning` is not `false`.

---

## 3. Voice Dictation, QQ & Bot Gateway, Heterogeneous Agents & CLI

### ✨ feat(heterogeneous): add Pi thinking-level probing, steering, background wait, and PWD sync
- **Purpose**: Complete Pi heterogeneous-agent UX with model-specific thinking levels, in-flight steering, and background-task waiting, and fix `PWD` mismatch for daemon-spawned CLIs.
- **Upstream**: Pi adapter/RPC exists without thinking-level probing or switching, desktop steering/queue sync, or background-task waiting/notification rendering; heterogeneous CLI launchers set `cwd` without updating POSIX `PWD`.
- **Fork**: Probes supported thinking levels per model via short-lived `pi --mode rpc` across device-control, server TRPC (aligned with current catalog types including `antigravity` / `deepseek-harness` and `auth_required`), desktop IPC, and 5-minute SWR cache, applying the chosen level via `set_thinking_level` RPC; adds desktop Pi steering and queue updates; renders `background-task-notification` in `PiAdapter` and adds CLI-side background task waiting; synchronizes POSIX `PWD` via `withWorkingDirectoryEnv` across all heterogeneous launchers.

### 🐛 fix(cli): do not block login on the browser process
- **Purpose**: Prevent `lh login` from hanging before device-code polling when the launched browser or URL handler stays open.
- **Upstream**: `login.ts` awaits `openBrowser(verifyUrl)`, which uses `execFile` and waits for the child process to exit.
- **Fork**: Fires `openBrowser` without blocking polling, switches to detached `spawn(..., { stdio: 'ignore' })` with `unref()`, and updates `.gitignore` (`.pi/`, `.pw-cache/`, `.amp/settings.json`) and a chat-input draft test mock.

### ✨ feat(chat): require confirmed audio support for multimodal fallback and enable ASR for standard chat
- **Purpose**: Stop treating unspecified `abilities.audio` as confirmed audio support on multimodal fallback, and let standard chat models without native audio transcribe voice messages through configured ASR.
- **Upstream**: Frontend and server multimodal fallback treat `abilities?.audio !== false` as audio-capable; standard chat never uses ASR for voice messages (only heterogeneous agents do).
- **Fork**: Tightens frontend and server multimodal fallback to require `abilities?.audio === true` (returning `MULTIMODAL_MODEL_AUDIO_UNSUPPORTED` otherwise) and introduces `resolveVoiceSendMode` with priority `native audio > configured ASR transcription > confirmed multimodal fallback`.

### ✨ feat(xiaomimimo): add MiMo speech synthesis and recognition (#22)
- **Purpose**: Support Xiaomi MiMo-V2.5 TTS and ASR models, which ride on `/chat/completions` rather than standard `/audio/*` endpoints, and reject oversized audio locally.
- **Upstream**: `xiaomimimo` defines only chat models, inherits default OpenAI-compatible `/audio/*` handlers, and excludes only `tts` (not `asr`) during model list parsing.
- **Fork**: Adds 3 MiMo TTS models (including voice design and voice clone) and `mimo-v2.5-asr` with parameter definitions; overrides `textToSpeech` and `transcribe` in `LobeXiaomiMiMoAI` to speak MiMo's `/chat/completions` base64 audio protocol; enforces a 10 MB base64 limit (~7.5 MiB raw) in `audioLimits.ts`; adds `asr` to `excludeKeywords`.

### ✨ feat(chat): gate realtime dictation behind a voice_dictation flag (#19)
- **Purpose**: Let self-hosted deployments enable composer realtime dictation via a feature flag without enabling all business features.
- **Upstream**: `voice_dictation` was removed; `enableVoiceDictation` is hardcoded to `ENABLE_BUSINESS_FEATURES` and `Dictation` reads `enableBusinessFeatures` directly.
- **Fork**: Restores the default-off `voice_dictation` feature flag (`evaluateFeatureFlag || ENABLE_BUSINESS_FEATURES`), exposes `serverConfigSelectors.enableVoiceDictation`, switches `Dictation` to it, and documents the flag.

### 🐛 fix(chat): keep a transcribed recording out of the model request (#20)
- **Purpose**: Prevent ASR-transcribed voice recordings kept for UI playback from being sent to models as audio attachments or counted in prompt tokens.
- **Upstream**: Transcribed voice messages carry no flag, so `MessageContentProcessor` and token accounting include the full `audioList`.
- **Fork**: Writes `metadata.voiceMessage = { fileId, transcribed: true }` on ASR send and adds `getModelVisibleAudioList` in `context-engine` to strip only the transcribed recording from model inputs and token accounting.

### 🐛 fix(qq): bind heartbeat timers to their socket
- **Purpose**: Fix ghost heartbeat timers from closed QQ WebSocket connections triggering `Heartbeat ACK missed` and closing freshly reconnected sockets.
- **Upstream**: `QQGatewayConnection` schedules the initial jitter heartbeat via an untracked `setTimeout` and closes global `this.ws` on timeout without binding timers, ACK state, or open errors to the specific socket; the initial jitter ping also omits resetting `heartbeatAcked`.
- **Fork**: Tracks `heartbeatJitterTimer` and binds timers, ACK state, Identify/Resume, close cleanup, and open errors to each `WebSocket` instance, clearing stale timers immediately and resetting `heartbeatAcked = false` before the initial jitter ping.

### 🐛 fix(gateway): connect each bot once when startup races
- **Purpose**: Prevent concurrent `GatewayManager.start()` calls during boot from creating duplicate bot connections (which QQ rejects with `code=4903`).
- **Upstream**: `this.running = true` is set only after `await this.sync()`, allowing overlapping startup callers to connect every bot twice, and `stop()`/`startClient()` do not await in-flight startup.
- **Fork**: Coalesces concurrent `start()` calls with `startPromise` (cleared in `finally`) and makes `stop()` and `startClient()` await any in-flight `startPromise`.

### 🔐 feat(qq): add scoped access and owner binding
- **Purpose**: Align QQ bot access control with QQ's identity model via `/bind` owner verification, scoped DM/group/device policies, full group message ingestion, and clean socket teardown on config reload.
- **Upstream**: QQ uses generic access settings requiring manual openid entry and global `allowFrom`; `QQAdapter` handles only `@`-mentions, lacks `disconnect()`, and `BotMessageRouter.invalidateBot()` drops cache entries without shutting down old sockets; `AccessSection` hardcodes policy enums.
- **Fork**: Adds Redis Lua rate-limited 15-minute `/bind` owner binding with polling UI; adds QQ-specific DM (`open`/`pairing`/`disabled`), group (`open`/`pairing`/`admins`), and device (`group`/reused `allowFrom`) policies plus group `/approve` pairing and schema-driven UI; supports `GROUP_MESSAGE_CREATE`, mention detection, hex openid stripping, and 3-second-timeout bot name lookup; implements `QQAdapter.disconnect()` and calls `chatBot.shutdown()` on invalidation or overwrite.

### ✨ feat(bot): configure wake models and fall back from native decisions (#30)
- **Purpose**: Allow self-hosted deployments to configure bot wake engine/model/provider via environment variables and fall back to structured-output emulation when native decision endpoints fail.
- **Upstream**: Bot wake classifiers always use built-in defaults, and `ModelRuntime.decide()` throws immediately when native `decision` fails.
- **Fork**: Adds `BOT_WAKE_ENGINE`, `BOT_WAKE_MODEL`, and `BOT_WAKE_PROVIDER`; retries native `decide()` failure once via `emulateDecision` (stripping `:decision`) when the error is not a caller/cancel/timeout/auth/rate-limit/quota/moderation error, rethrowing the original error if fallback also fails; records `decisionMode` (`native` / `emulated`) in generation trace metadata.

### ✨ feat(local-system): name the device and its capacity in the prompt (#32)
- **Purpose**: Tell agents which local device and static hardware capacity they are operating on without injecting dynamic load metrics that would bust prompt caches.
- **Upstream**: `DeviceSystemInfo` reports OS, arch, shell, and directories; `systemRole.ts` omits hostname and hardware capacity.
- **Fork**: Collects static `cpuCount`, `cpuModel`, `memoryTotalBytes`, and `diskTotalBytes` once on CLI/desktop connect, injects `**Device:** {{hostname}}` and `**Hardware:** {{hardware}}` into `local-system`'s system prompt on the server, and provides safe fallbacks outside server rendering.

### ✨ feat(chat): add a one-shot fallback for voice dictation (#34)
- **Purpose**: Make composer voice dictation work on self-hosted instances without a realtime `asr-gateway` by falling back to record-then-transcribe one-shot ASR.
- **Upstream**: Composer dictation supports only realtime streaming via `/webapi/asr/realtime/session` and fails whenever that endpoint is unavailable.
- **Fork**: Adds `VOICE_DICTATION_MODE` (`auto`/`realtime`/`oneshot`) and opens the microphone entry when self-hosted explicitly selects `realtime` or `oneshot`; adds `OneshotDictationClient` with 16 kHz PCM WAV packing (capped at 60 s / 3 MB) sent inline to `asr.transcribe`; replaces `useRealtimeDictation` with `useDictation`, which probes realtime once in `auto` mode and degrades to one-shot on gateway/network unavailability (never on auth/billing errors); extracts shared `resolveAsrModel.ts`.

### 🐛 fix(cli): fall back to device login in tool shells
- **Purpose**: Let `lh` run inside local-device tool shells authenticate with stored device credentials or API key instead of failing when no run-scoped JWT is injected.
- **Upstream**: `isInsideAgentRun` checks `LOBEHUB_TOPIC_ID || LOBEHUB_OPERATION_ID`, blocking device `credentials.json` and `LOBEHUB_CLI_API_KEY` whenever `LOBEHUB_OPERATION_ID` is inherited in a tool shell.
- **Fork**: Checks `LOBEHUB_JWT || LOBEHUB_JWT_FILE` for strict agent-run isolation so tool shells without a run JWT fall back normally to `LOBEHUB_CLI_API_KEY` and device login.

---

## 4. Self-Hosting, Desktop Release Channels, Auth & Search

### ✨ feat(self-hosted): send queue callbacks to the deployment’s own address
- **Purpose**: Let self-hosted queue services on the same private network call back LobeHub via an explicit internal base URL and unify callback URL resolution across workflows and schedulers.
- **Upstream**: No dedicated queue callback env var exists; workflows mix `INTERNAL_APP_URL || APP_URL` and `APP_URL`-only lookups inconsistently.
- **Fork**: Adds `getQStashCallbackBaseUrl()` (`QSTASH_CALLBACK_BASE_URL > APP_URL > INTERNAL_APP_URL`), applies it across all QStash/workflow dispatchers (preserving `AGENT_RUNTIME_BASE_URL` and explicit `webhook.baseUrl`), separates direct fetch vs QStash delivery in `httpWebhook`, and registers `QSTASH_CALLBACK_BASE_URL` in `isApplicationOrigin`.

### ✨ feat(search): support custom DeepSeek crawl base URL and pass through authority
- **Purpose**: Allow self-hosted deployments to point DeepSeek web crawling at a custom API base URL, handle malformed URLs/missing titles safely, and pass through DeepSeek authority scores.
- **Upstream**: DeepSeek search and crawl exist, but `crawImpl/deepseek.ts` hardcodes `https://api.deepseek.com/v1/tools/fetch`, leaves missing titles `undefined`, parses `new URL(url)` without `try/catch`, `DeepSeekImpl` omits `authority`, and `search.test.ts` omits `'deepseek'` from `allImpls`.
- **Fork**: Reads `DEEPSEEK_SEARCH_API_URL` in `crawImpl/deepseek.ts` with safe hostname parsing and title fallback, forwards `authority` in `DeepSeekImpl`, and adds `'deepseek'` to `search.test.ts`.

### ✨ feat(search): carry normalized relevance and authority scores
- **Purpose**: Normalize relevance scores across search engines onto a common 0-3 scale and expose both relevance and source authority to the model for conflict resolution.
- **Upstream**: Exa and Tavily emit raw 0-1 scores (vs DeepSeek's 0-3), `SearchContent` and `searchResultsPrompt` omit `score` and `authority`, and `WebBrowsingManifest` does not document score/authority thresholds.
- **Fork**: Adds `normalizeSearchScore` to clamp and scale Exa/Tavily scores to 0-3, carries `score` and non-negative `authority` into XML `<item>` attributes, and documents relevance/authority guidance in `WebBrowsingManifest`.

### ✨ feat(database): keep fork tables on their own migration chain
- **Purpose**: Isolate fork-owned PostgreSQL tables in a dedicated schema and migration chain so upstream Drizzle snapshots and migration timestamps are never polluted or skipped.
- **Upstream**: Only `packages/database/migrations` exists and `drizzle.config.ts` scans all of `packages/database/src/schemas`.
- **Fork**: Adds `hardy` schema (`schemas/hardy.ts`), `drizzle.fork.config.ts`, `packages/database/migrations-fork/` (`0000_fork_schema.sql`), and `db:generate:fork`; excludes `hardy.ts` from `drizzle.config.ts`; updates server, Docker, and test DB migration runners to apply upstream migrations first and fork migrations second under `__lobehub_fork_migrations`; adds `AUTH_INVITATION_CODES=""` to `Dockerfile` and `@codesandbox/nodebox` / `katex` to root `package.json`.

### ✨ feat(self-hosted): register extra scheduled jobs and audit queue state on boot
- **Purpose**: Register the full set of background cron jobs on quota-free self-hosted queues and audit queue health/schedules at startup.
- **Upstream**: `startServer.js` registers only 3 schedules using `APP_URL`, does not sync `UPSTASH_WORKFLOW_URL`, and performs no queue health or schedule audit.
- **Fork**: Prefers `QSTASH_CALLBACK_BASE_URL || APP_URL` and defaults `UPSTASH_WORKFLOW_URL` to `QSTASH_CALLBACK_BASE_URL` when unset; registers 7 extra background schedules (scheduled topics, task watchdog, verify sweep, trash purge, nightly agent-signal, hourly user memory, per-minute widget tick) and audits `/v2/health` and `/v2/schedules` on boot (later renamed from `hellostash` to `rustash` in the Docker commit); fills missing OpenAI mock fields in two server tests.

### ✨ feat(desktop): add the HARDY channel with full-package updates
- **Purpose**: Publish a fork-specific desktop `HARDY` release channel backed by `hardy-one/lobe-release` with distinct app identifiers and full-package updates only (no Core OTA).
- **Upstream**: Runtime `UpdateChannel` only supports `stable` and `canary`, macOS always uses Sparkle, and non-macOS-Stable channels load external Core OTA bundles.
- **Fork**: Adds `HARDY` across desktop types, normalization, settings UI, packaging (`LobeHub-Hardy`, `lobehub-hardy`, `hardy-one/lobe-release`), rescue updater, macOS engine selection (skipping Sparkle for `electron-updater`), and disables Core OTA for `HARDY`.

### 🔐 feat(auth): add invitation-code registration gate with magic-link support
- **Purpose**: Gate self-hosted account creation behind `AUTH_INVITATION_CODES` across password sign-up, OAuth/SSO creation, and cross-device magic-link verification.
- **Upstream**: No invitation-code env var, Better Auth plugin, or registration/sign-in UI gate exists.
- **Fork**: Adds `AUTH_INVITATION_CODES`, `GlobalServerConfig.enableInvitationCode`, and the Better Auth `invitationCode()` plugin enforcing codes in `databaseHooks.user.create.before` via header, 16-minute HttpOnly cookie, or 15-minute HMAC-SHA256 signed magic-link `callbackURL` (verified before token consumption); adds invitation-code inputs to registration and magic-link sign-in pages.

### ✨ feat(desktop): follow the updater engine a channel actually uses
- **Purpose**: Fix macOS channel switching between Sparkle and `electron-updater` at runtime and match lowercase `-hardy.` GitHub release tags.
- **Upstream**: `UpdaterManager` instantiates one engine at startup and never switches engines on `switchChannel()`; `electronUpdaterEngine` passes uppercase `'HARDY'` directly to `autoUpdater.channel`.
- **Fork**: Adds `resolveUpdateEngineKind(channel)`, caches engines per kind in `UpdaterManager` with serialized switching on init and update checks, and lowercases `'HARDY'` to `'hardy'` via `toUpdaterChannel`.

### 🐛 fix(memory): log processTopics WorkflowAbort at debug level (#2)
- **Purpose**: Stop normal Upstash Workflow step-suspension aborts in `processTopics` from spamming `console.warn` in production logs.
- **Upstream**: `processTopics.ts` logs `console.warn('workflow aborted:', error.message)` before rethrowing `WorkflowAbort`.
- **Fork**: Logs through `debug('lobe-server:workflows:memory-user-memory:process-topics')` and rethrows unchanged.

### 🔧 chore(docker): switch self-hosted compose to hardyone images and rustash
- **Purpose**: Point repository Docker Compose stacks and setup script to `hardyone/*` images and replace QStash / `hellostash` with self-hosted `hardyone/rustash`.
- **Upstream**: Compose files and `setup.sh` use official `lobehub/*` images without a bundled queue (except `eval` using Upstash QStash); `startServer.js` checks `QSTASH_PROVIDER=hellostash`; `packages/env/src/app.ts` does not declare `QSTASH_CALLBACK_BASE_URL`.
- **Fork**: Switches `lobehub` and `lobehub-gateway` images to `hardyone/*`, adds `hardyone/rustash` with health checks to `deploy`/`dev`/`grafana` and replaces QStash in `eval`, renames `QSTASH_PROVIDER` check in `startServer.js` to `rustash`, and declares `QSTASH_CALLBACK_BASE_URL` in `packages/env/src/app.ts`.

### 🐛 fix(self-hosted): hide cloud machine recommendation card (#77)
- **Purpose**: Hide the cloud-machine upsell card in the execution-environment switcher on self-hosted open-source builds.
- **Upstream**: `HeteroDeviceSwitcher` renders the cloud-machine card whenever `!hasCloudMachine` without checking `ENABLE_BUSINESS_FEATURES`.
- **Fork**: Gates visibility behind `ENABLE_BUSINESS_FEATURES` via `shouldShowCloudMachineCard`.

### 📝 docs(agents): target next as fork trunk and add fork commit ledger (#57)
- **Purpose**: Keep AI agents and maintainers aligned on `next` as this fork's trunk branch, continuous rebase discipline, and per-commit upstream/fork behavior tracking.
- **Upstream**: `AGENTS.md`, `pr`, and `cleanup-git-worktrees` skills target `canary` and have no fork maintenance section or commit ledger.
- **Fork**: Retargets `AGENTS.md`, `.agents/skills/pr/SKILL.md`, and `.agents/skills/cleanup-git-worktrees/SKILL.md` to `next`, adds the **Fork Maintenance** section in `AGENTS.md`, and maintains this ledger at `.agents/fork/COMMITS.md`.

---

## 5. Self-Evolution, Context & Memory Performance, and Personality Analysis

### ⚡️ perf(context-engine): bucket document sizes to protect the prompt prefix
- **Purpose**: Preserve LLM prompt-cache prefix hits by preventing minor document edits from changing exact character counts or column alignment in the injected document index.
- **Upstream**: `AgentDocumentInjector` formats exact character counts / 1-decimal sizes and dynamically computes `sizeWidth` from the widest row.
- **Fork**: Buckets `formatSize` into six order-of-magnitude labels (`empty`, `<1k`, `~1k`, `~10k`, `~100k`, `~1M`) and fixes `SIZE_COLUMN_WIDTH` to `5`.

### ✨ feat(agent-signal): resolve user model settings for intent judges and self-evolution runs
- **Purpose**: Honor user-configured models for Agent Signal intent classifiers, self-evolution memory writes, and background self-iteration runs instead of hardcoded defaults or target agent models.
- **Upstream**: `orchestrator.ts` instantiates intent judges with hardcoded `DEFAULT_MINI_SYSTEM_AGENT_ITEM`; `runMemoryActionAgent` uses the reviewed agent's model; `enqueueSelfIterationRun` passes only the builtin `slug` to `execAgent`.
- **Fork**: Adds `systemAgent.agentSignalJudge` for the three intent classifiers, passes `resolveExpertiseModelConfig` (`systemAgent.expertise`) into `runMemoryActionAgent`, and forwards resolved `expertise` `model` and `provider` into `execAgent` in `enqueueSelfIterationRun`.

### 🐛 fix(verify): resolve account model for checklist generation and provider Responses API mode
- **Purpose**: Use the account's configured `verify` model for checklist/plan generation and make `generateObject` honor provider-level `enableResponseApi` settings.
- **Upstream**: `planGenerator.ts` hardcodes `VERIFY_PLAN_MODEL_CONFIG`; client relay watches only the default provider; OpenAI-compatible runtime initialization does not pass provider `enableResponseApi` or verify `supportResponsesApi`.
- **Fork**: Resolves verify model in `user systemAgent.verify > SYSTEM_AGENT env > constant` order and relays all candidate providers; injects validated `responseApiMode` and `modelSdkType` into server/client OpenAI-compatible runtimes and resolves them in `shouldUseResponsesAPI`.

### ✨ feat(expertise): retire lessons unused across recent topics
- **Purpose**: Automatically retire stale expertise lessons that have not been hit across recent conversations so the lesson store does not grow unbounded.
- **Upstream**: Nightly `ExpertiseIngestionService` writes hits and exits with no staleness retirement.
- **Fork**: Adds `ExpertiseModel.retireStaleLessons` over a 100-topic activity window (skipping young scopes with fewer than 100 topics), retiring active lessons older than the window with `<= maxHits` (default `0`) topic-level hits while preserving audit records, invoked best-effort after nightly ingestion.

### 🐛 fix(database): exclude AgentSignal review messages from nightly targets (#50)
- **Purpose**: Break self-triggering loops where nightly review prompts count as new activity and re-select the same agent every night.
- **Upstream**: `nightlyReview.ts` aggregates active agents without filtering `trigger = 'agent_signal'` topics or messages.
- **Fork**: Filters out `topics.trigger = 'agent_signal'` and `messages.metadata->>'trigger' = 'agent_signal'` in the nightly candidate query.

### ⚡️ perf(memory): split lexical retrieval candidates (#65)
- **Purpose**: Speed up ParadeDB BM25 lexical memory search by avoiding cross-table `OR` conditions over wide joins and wide-row `ROW_NUMBER()` deduplication on contexts.
- **Upstream**: Lexical queries join `user_memories` with child tables before running cross-table `paradedb.match` (binding field names as parameters), and `searchContextsLexical` deduplicates over a wide join.
- **Fork**: Splits parent and child BM25 lookups into two concurrent capped single-table queries (max 200 IDs each), maps/deduplicates IDs in memory, rewrites `searchContextsLexical` with single-table lookup plus `EXISTS` (supporting both `userMemoryId` and `userMemoryIds`), and passes validated SQL literal field names to `paradedb.match`.

### ⚡️ perf(memory): defer semantic context filtering (#69)
- **Purpose**: Eliminate wide `INNER JOIN` row explosion and full-set `ROW_NUMBER()` deduplication in `searchContextsSemantic` so HNSW ordering can stop at `LIMIT`.
- **Upstream**: `searchContextsSemantic` joins `user_memories` inside the candidate CTE and deduplicates all rows via `row_number()` before limiting.
- **Fork**: Scans `userMemoriesContexts` directly, moves parent visibility/category/tag filters into a correlated `EXISTS` (matching both `userMemoryId` and `userMemoryIds`), and pushes `ORDER BY ... LIMIT` into the candidate CTE with an early return on `limit <= 0`.

### ⚡️ perf(memory): bound context pagination before parent lookup (#68)
- **Purpose**: Narrow row width during `listMemories` and `queryMemories` context pagination, guarantee deterministic page ordering, and keep `total` independent of page offset.
- **Upstream**: Context pagination joins wide non-vector columns from `user_memories` and `user_memories_contexts` before `ORDER BY ... LIMIT/OFFSET` and joins only on `userMemoryIds ? id`.
- **Fork**: Uses narrow ID/sort-key CTEs (`contextVisibility.ts`) with deterministic tie-breakers to select the page's `(contextId, memoryId)` pairs (supporting both `userMemoryId` and `userMemoryIds`), joins wide columns only for the final page, and computes `total` across all visible pairs via `COUNT(DISTINCT memoryId)`.

### ⚡️ perf(context-replay): skip document Markdown export in access checks
- **Purpose**: Avoid blocking the Node.js event loop with headless-editor `editorData`-to-Markdown projection when context replay only needs to check `accessSelf`.
- **Upstream**: `revokedContextSources` calls `AgentDocumentsService.getDocumentById`, which runs Markdown export on every checked document.
- **Fork**: Extracts raw DB row lookup into `findReadableDocumentById` and calls it directly in `revokedContextSources`.

### ⚡️ perf(message): cut list payload and coalesce gateway refreshes (#80)
- **Purpose**: Shrink chat message list payloads by omitting unused attachment document bodies and collapse bursts of gateway-triggered message refetches.
- **Upstream**: `message.getMessages` / `getMessagesByCursor` always fetch and return `documents.content` on `fileList`; `gatewayEventHandler` awaits full refetches independently on each event.
- **Fork**: Adds `includeFileContent` (default `true` in DB model for server LLM context, default `false` on tRPC list endpoints unless non-gateway browser context requests it) to skip selecting `documents.content`; adds `messageRefreshCoordinator` to coalesce refreshes within a 32 ms window with at most one trailing refresh and immediate flush on `agent_runtime_end`.

### ✨ feat(personality): 性格分析模块（提取 / 强度累积 / 历史保留 / 页面与删除）
- **Purpose**: Add a standalone user personality analysis system (MBTI 4 dimensions + Big Five 30 facets) independent of upstream's memory layers, covering extraction, stability accumulation, history/rollback, context injection, settings, and UI.
- **Upstream**: No personality tables, extractor, workflow, prompt injection section, TRPC router, or `/memory/personality` UI exist.
- **Fork**: Adds `user_personality_profiles` and `user_personality_profile_histories` under `hardy` (`migrations-fork/0001_personality_tables.sql`) with retention pruning and rollback; implements concurrent Call A (Big Five) + Call B (MBTI with `X` undetermined, strength/clearRounds accumulation, and 2-round `pending` flips) + attribution check + Call C summary; triggers `personalityUpdate` from `processTopics` gated by `memory.personalityAnalysis`; injects `<user_personality>` inside `<user_memory>` (without raw quotes); adds personal-space `personality` TRPC router, `deleteAll` integration, and `/memory/personality` page.

### 🐛 fix(personality): 按 trend 累积强度并对证据指纹去重 (#107)
- **Purpose**: Prevent MBTI dimension strength from inflating on repeated runs over overlapping messages and avoid redundant version writes when nothing changed.
- **Upstream**: Not applicable (refines the fork's initial personality extractor, which incremented `clearRounds` on every same-direction `clear` output without tracking previously counted quotes and downgraded dimensions on no-evidence rounds).
- **Fork**: Requires Call B `trend` (`stronger`/`same`/`weaker`/`new`), preserves prior strength on `same` or no-evidence rounds, deduplicates evidence via `m:<messageId>` / FNV-1a text fingerprints (`metadata.confirmation`, 40 per dimension, downgrading all-seen `stronger`/`weaker` to `same`), and adds material watermark short-circuit (`no_new_material`) and `no_change` metadata-only updates.

### 🐛 fix(personality): converge Big Five facets by trend and evidence fingerprints (#108)
- **Purpose**: Stop Big Five 30-facet scores and derived domain levels from drifting when old evidence quotes are re-scored on subsequent runs.
- **Upstream**: Not applicable (refines the fork's Call A extractor, which overwrote facet scores whenever attributed quotes existed without trend or quote deduplication).
- **Fork**: Adds optional `trend` (`higher`/`same`/`lower`) to Call A facets and `resolveFacetTrends` backed by `metadata.facetConfirmation` (10 fingerprints per facet, falling back to prior document evidence); adopts `higher`/`lower` only with at least one unseen fingerprint and degrades invalid/unseen-free individual facets to `same` with a warning without failing the other 29 facets.

### ⚡️ perf(personality): 材料改按消息游标增量读取 (#109)
- **Purpose**: Replace sliding-window re-reading of the latest 1000 messages with forward cursor-based incremental reading to cut token waste and prevent bursty chats from dropping older messages.
- **Upstream**: Not applicable (refines the fork's personality retrieval, which fetched the newest 1000 messages backward and tail-trimmed to 200K tokens).
- **Fork**: Adds partial index `0002_messages_personality_cursor_index.sql` on `public.messages`, upgrades `metadata.material` to `(cursorAt, cursorId, lastRunAt)` with late-arrival catch-up, reads forward in 200-message batches with head-preserving budget trimming (min 3 user messages, scanning up to 1000 on sparse assistant runs), uses a `LIMIT 1` workflow pre-check, and advances the cursor only when both halves are `fresh` or the round is `no_change`.

### ✨ feat(personality): 大五改为行为证据评估（四值判定 + 证据账本 + 程度呈现） (#110)
- **Purpose**: Replace Big Five 0–100 numeric scoring with a behavioural-evidence ledger and on-demand qualitative derivation so stored scores never feed back into subsequent rounds, while adapting personality memory retrieval to upstream's removal of the `experience` memory layer.
- **Upstream**: Upstream removed the `experience` layer from `RetrievedMemories` (leaving `Activity`, `Context`, and `Preference`); no behavioural-evidence Big Five ledger exists upstream (replaces the fork's Call A 0–100 facet scoring and `personalityFacets.ts`).
- **Fork**: Introduces versioned indicator set `bigfive-1` (100 indicators across 30 facets) judged per message window into `hit` / `miss` / `n/a` / `pending` with verbatim quote verification (downgrading unverified `hit` to `pending`), per-window failure isolation with targeted missing-indicator retry, and bounded `metadata.evidenceLedger` storage (up to 12 windows plus per-indicator `rollup` counts, `facetIntervals` freeze baselines, and single `lastWindowFailure` audit); advances the material cursor on every persisted write and restores `metadata` alongside `document` on rollback; derives facet observations on demand (`derive.ts`, excluding `n/a`/`pending` from denominators) for `<user_personality>` injection and qualitative tier/coverage rendering in `/memory/personality` (never rendering retired 0–100 scores); updates `retrieval.ts` to query only `Activity`, `Context`, and `Preference` and bumps `promptVersion` to `personality-extraction.v4`.

### ✨ feat(personality): 反向游标补齐 v4 之前的历史证据
- **Purpose**: Re-judge conversations that predate the v4 behavioural-evidence ledger with the current 100-indicator standard so existing profiles accumulate behavioural evidence from day one instead of starting from an empty ledger.
- **Upstream**: Not applicable (extends the fork's personality evidence ledger and forward-only `metadata.material` cursor introduced in #110).
- **Fork**: Adds an independent `metadata.backfillCursor` (`cursorAt`, `cursorId`, `exhausted`) seeded at the pre-v4 forward cursor position on the first v4 round (exhausted immediately for accounts with no forward cursor); `collectPersonalityBackfillMaterial` reads one bounded 200-message batch strictly older than the reverse cursor in chronological order, and each round advances the reverse cursor backwards (marking it exhausted at the beginning of history); initially a metadata-only backfill round or the reverse half of a forward round judged indicators only via `extractor.extractIndicators` and appended the four-value counts to the same `metadata.evidenceLedger`, leaving MBTI, revision versions and history rows untouched; a rejected batch is recorded as a window failure and still advances the reverse cursor so it cannot pin the backfill. (The separate full-round path is unified by the next entry.)

### 🐛 fix(personality): 统一反向补判与正常轮并复用材料裁剪
- **Purpose**: Make historical backfill a normal personality round — the same judgement, evidence ledger, document, conclusion and revision pipeline — with only the message selection differing, so historical evidence updates the document conclusion instead of lagging behind, and bound reverse batches by the same token budget as forward rounds.
- **Upstream**: Not applicable (refines the fork's reverse-history backfill and forward material cursor from the preceding entry).
- **Fork**: Removes the `if (!forward)` metadata-only branch, `extractor.extractIndicators` and the `backfill_progress` result; `mergePersonalityExtractionMaterial` turns the selected reverse batch (older) and forward material (newer) into the single material of one extraction, so forward-only, reverse-only and combined rounds share one path and ledger accumulation; a reverse-only round now persists a new revision and history row with its own conclusion while carrying the forward `material` cursor over unchanged (both cursors advance when both sources are selected); `collectPersonalityBackfillMaterial` trims its newest-first batch with the forward `MATERIAL_TOKEN_LIMIT` head helper, truncating an oversized message and leaving older dropped rows for the next reverse round.

### 🐛 fix(personality): 统一单轮 token 预算：选完消息后合并再一次性裁剪
- **Purpose**: Keep a combined forward + reverse personality round within one 200K-token material budget instead of letting each collector spend 200K independently and merging to nearly 400K.
- **Upstream**: Not applicable (refines the fork's reverse-history backfill and unified material collector from the preceding entries).
- **Fork**: Splits message selection (`selectForwardCandidates`, `selectBackfillCandidates`, no token trimming inside either) from budget trimming; `collectPersonalityRoundMaterial` selects both sources from their own cursors, orders the forward head followed by the newest-first reverse head, and calls `takeMaterialHead` once against `MATERIAL_TOKEN_LIMIT`; the kept rows rebuild both inputs and their cursors so a dropped tail stays ahead of the forward/reverse cursor respectively (and an empty reverse side leaves the reverse cursor untouched); the workflow calls this single round collector while the single-source collectors wrap the same selection/trim path and keep their existing token behaviour.
