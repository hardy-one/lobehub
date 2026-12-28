# Fork Commit Ledger (`hardy-one/lobehub` `next`)

This ledger tracks every commit carried on `next` ahead of `upstream/canary`.

- **Key**: exact commit subject (never commit hash, which changes on every rebase).
- **Maintenance rules**: see `AGENTS.md` -> **Fork Maintenance**.
  - On rebase conflict, check the entry's **Purpose** against `upstream/canary` first; if upstream already achieves the same outcome in another shape, drop the fork commit and delete its entry here.
  - When upstream behavior shifts in an area a fork commit still overrides, update the **Upstream** bullet.
  - When adding, amending, squashing, or dropping commits on `next`, update this ledger in the same change.

---

## 1. Mobile, PWA, Theme, Editor & UI Rendering

### 🐛 fix(topic): hide verify sessions from remaining lists and nightly summary

- **Purpose**: Keep background verify sessions out of project/group sidebars, the Home Inbox display, and nightly automatic-summary candidates while clarifying their saved-data access.
- **Upstream**: The main sidebar exclusion list and topicSummary's local system-topic list omit verify, and the Inbox selector returns unfiltered replica rows; the sidebar comments do not explain verify access.
- **Fork**: Adds verify to `MAIN_SIDEBAR_EXCLUDE_TRIGGERS` and topicSummary's local `SYSTEM_TOPIC_TRIGGERS`, filters it from the Inbox display selector while preserving undefined before initialization, and documents access through task detail and acceptance reports. All data remains fully saved; replica storage, writes, deletion and status logic are unchanged. The shared message-search blacklist is untouched, so message search remains unaffected.

### 🐛 fix(topic): hide verify check topics from sidebar and home lists

- **Purpose**: Exclude acceptance-check topics from both the main agent sidebar and Home/Recent lists while fully preserving their saved data and access through task pages and acceptance reports.
- **Upstream**: `TopicTrigger` has no `Verify` member, `SIDEBAR_HIDDEN_TRIGGERS` omits `verify`, and the Home/Recent server-side `SYSTEM_TOPIC_TRIGGERS` blacklist also omits it, allowing acceptance-check topics into both lists.
- **Fork**: Defines `TopicTrigger.Verify`, adds it to `SIDEBAR_HIDDEN_TRIGGERS` for the existing sidebar filters and to `SYSTEM_TOPIC_TRIGGERS` for Home/Recent queries. Only list query filters change: all topics remain fully saved, without deletion or hidden-marker writes, and remain accessible through task pages and acceptance reports; the task-only source whitelist and Recent sidebar branch stay unchanged.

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
- **Upstream**: `index.mobile.html` lacks PWA manifest, `apple-touch-icon`, `viewport-fit=cover`, and `theme-color`; the Hono `/manifest.webmanifest` route (`apps/server/src/router-hono/spa/seoRoutes.ts`) advertises `maskable` icons and defaults to `#000000`; Workbox precaches `html` without copying SW assets to `public/_spa`; no SW cleanup/registration or mobile install prompt exists.
- **Fork**: Adds mobile PWA meta tags, safe-area viewport, and `#1a1b1d` surface color; drops `maskable` icons from the Hono manifest route and sets the dark `#1a1b1d` default with `color_scheme_dark`; removes `html` from Workbox precaching and copies `sw.js`/`workbox-*.js` into `public/_spa/`; unregisters legacy `/` Service Workers on both web and mobile before registering `/_spa/sw.js` on mobile; mounts `ThemeColorMeta` and a dismissible mobile `PWAInstall` prompt.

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
- **Upstream**: Mobile `/agent/:aid/profile` reuses the desktop profile view; `AgentCategory` retains a legacy `Prompt` tab and adds a `Speaking` tab; mobile `ChatHeader` has no new-topic button; the bottom `NavBar` shows three tabs (Chats, Market, Me) and Profile lacks Agents/Tasks/Market links.
- **Fork**: Adds a dedicated fullscreen `MobileAgentProfile` route, adds `NewTopicButton` with auto-sized header slots in mobile `ChatHeader`, removes the legacy `Prompt` settings tab while keeping upstream's `Speaking` tab, trims the bottom `NavBar` to two tabs (renaming Chats to Agents and dropping Market), and adds Agents, Tasks, and Market entries under Profile.

### ✨ feat(mobile): refine phone session list, placeholders, CLI tags, and search actions

- **Purpose**: Tighten mobile session list typography, remove desktop hotkey hints from mobile input placeholders, and add CLI badges and row actions to mobile agent lists and search results.
- **Upstream**: Mobile `CollapseGroup` headers use a filled background band; `ListItem` headings lack explicit typography constraints; mobile input placeholders display desktop `<hotkey>` hints; mobile agent lists and `AgentSearchList` omit heterogeneous CLI badges, pin indicators, action menus, and a working create-group modal.
- **Fork**: Removes the header fill band and refines heading typography; adds mobile-specific placeholders without hotkeys; renders heterogeneous CLI tags on mobile agent rows and search results; adds pin badges, dropdown row actions, and `useCreateGroupModal` to `AgentSearchList`; exposes `heterogeneousType` and `updatedAt` on `AgentRow`.

### 🐛 fix(chat-input): project composer text via markdown writers without escaping

- **Purpose**: Stop remark serialization from backslash-escaping ordinary characters, inflating blank lines, or leaving trailing spaces after full-width punctuation when sending or re-editing composer text, while preserving formatting and topic reference tags.
- **Upstream**: `ChatInput` and `EditorModal` read content via `getDocument('markdown', { format: false })`, which runs remark escaping; `ReferTopicNode` has no `toTag()`; `groupOfBlock` in `messageIndex.ts` only indexes `assistantGroup` and omits `supervisor`.
- **Fork**: Adds `readEditorText.ts` to serialize blocks directly through Lexical `markdownWriters` (joining non-empty blocks with `\n\n`, skipping cursor nodes, trimming trailing spaces after full-width punctuation, emitting `<refer_topic ... />` via `ReferTopicNode.toTag()`, and falling back to plain-text projection when markdown writers are absent); includes `supervisor` in `isTurnGroup` and adds optional `taskCompletions` to `UIChatMessage`.

### ✨ feat(markdown): keep streaming formulas intact and copy them as LaTeX source

- **Purpose**: Prevent unclosed LaTeX delimiters during streaming from letting regex preprocessing rewrite Markdown table pipes (`|`) into `\vert{}` and silence strict-mode KaTeX warnings during streaming validation; let users copying rendered math formulas from chat messages get editable `$...$` / `$$...$$` LaTeX source instead of broken rendered glyphs.
- **Upstream**: `@lobehub/ui`'s `useMarkdownContent` preprocesses the entire streaming string regardless of unclosed formula delimiters; `@lobehub/streamdown` validates LaTeX with default/warn KaTeX strictness; `MarkdownMessage` renders KaTeX formulas without loading `katex/contrib/copy-tex`.
- **Fork**: Patches `@lobehub/ui` with `findSafeBoundary` so LaTeX preprocessing stops before unclosed `\(`, `\[`, `$$`, or code fences (leaving single `$` untouched), patches `@lobehub/streamdown` to set `strict: false` in streaming formula validation, and adds a retryable `loadOnce` helper that lazy-loads `katex/contrib/copy-tex` once on `MarkdownMessage` mount to intercept formula copy events.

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
- **Upstream**: After the Next.js removal, `apps/server/src/router-hono/spa/publicFile.ts` marks only `/_spa*/assets/` immutable and revalidates every other public file with `public, max-age=0, must-revalidate`; `vercel.json` no longer exists.
- **Fork**: Extends the Hono `servePublicFile` hashed-asset matcher to all six content-hashed SPA directories (`assets`, `devtools`, `i18n`, `model-bank`, `shiki`, `vendor`) across the `_spa*` entry prefixes, so hashed files get `public, max-age=31536000, immutable` while `sw.js` and other unhashed files keep revalidating.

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
- **Upstream**: `createAgentRuntime` reads `contextWindowTokens` from the frozen `modelFacts.userModelRow` snapshot on `modelRuntimeConfig` (when its model/provider match), falling back to static `model-bank` via `getModelPropertyWithFallback`.
- **Fork**: Extends `resolveContextWindowTokens` to keep the frozen snapshot first, then query `AiModelModel.findByIdAndProvider` live when `serverDB` and `userId` are available (for operations without a matching snapshot), falling back to `model-bank` on miss or error.

### 🐛 fix(model-list): preserve manual abilities on refresh

- **Purpose**: Keep user-edited model ability toggles intact across remote model list refreshes without freezing untouched abilities.
- **Upstream**: Remote list refresh rebuilds abilities from remote data and overwrites user overrides on remote models.
- **Fork**: Adds `settings.manualAbilities` to record ability keys changed in `updateAiModelsConfig`, preserves explicit `false` values from remote lists, and merges non-custom models in `manualAbilities > remote > existing` order on refresh.

### 🐛 fix(model-runtime): read model ids through a gateway's namespace

- **Purpose**: Let OpenAI protocol detection recognize models served behind multi-segment gateway or routing prefixes (such as `remote-magpie/group/gpt-6-luna` or `workbuddy/gpt-6-luna`).
- **Upstream**: `providers/openai/modelId.ts` only strips direct `codex/` or `openai/` prefixes and checks raw IDs against `responsesAPIModels`.
- **Fork**: Adds `stripGatewayNamespace` to locate the first OpenAI model segment after `/` while preserving `codex/` (Responses) vs `openai/` (OpenRouter Chat Completions) semantics, and applies it across normalization and static rule lookups.

### ✨ feat(magpie): read the gateway's model catalog, pricing and capabilities over model-bank's (#14)

- **Purpose**: Let Magpie gateway metadata override static `model-bank` cards for modalities, pricing, display names, limits and capabilities; cover gateway-hosted image, video, decision and reasoning-level models; and detect tool calling and search from the gateway.
- **Upstream**: `magpie/index.ts` maps only image input (`vision`), ignoring audio, video, image output, tool capability, `web_search` and pricing; `ChatModelCard` and client refresh lack `audio`; `modelParse.ts` prefers `model-bank` after the OpenCode commit; `fetchMagpieModels` calls `client.models.list()` without extra headers, receiving only chat models and dropping duplicate IDs; and `settings.reasoningEffort` is read only from `model-bank`.
- **Fork**: Adds `preferCardValues` to `modelParse.ts` (enabled for Magpie so gateway capabilities, limits, names and prices win over `model-bank`), maps `audio`, `video`, `imageOutput`, per-token and `magpie_price` tiered/volume pricing, `web_search` and tool capability from the gateway, wires `audio` through `ChatModelCard` and client model refresh, sends `X-Magpie-Drawers`, `X-Magpie-Videomakers`, `X-Magpie-Deciders` and `X-Magpie-Prices` headers, maps `kind` to model `type`, merges duplicate chat+image IDs into a `type: 'chat'` card with `imageOutput: true`, and builds `settings.reasoningEffort` (`gatewayEffort`) from valid gateway `reasoning_levels` / `supported_reasoning_levels` when `model-bank` has no card.

### 🐛 fix(model-runtime): tolerate image usage without token breakdown (#33)

- **Purpose**: Prevent image generation jobs from failing when OpenAI-compatible gateways omit `usage.input_tokens_details`.
- **Upstream**: `convertOpenAIImageUsage` dereferences `usage.input_tokens_details.image_tokens` and `.text_tokens` directly, throwing `TypeError` when the breakdown is missing.
- **Fork**: Treats `input_tokens_details` as optional, attributing `input_tokens` to text tokens with `0` image input tokens and falling back `total_tokens` to input plus output.

### 🐛 fix(model-runtime): add structured output diagnostics, conservative JSON repair, and content fallback

- **Purpose**: Improve resilience and diagnosability of `generateObject` when gateways treat forced tool calling as advisory or emit minor JSON syntax defects, and honor explicit `apiMode`.
- **Upstream**: `StructuredOutputError` carries only a message; `parseStructuredToolArguments` runs a single `JSON.parse`; empty `tool_calls` throws immediately; `generateObject` ignores `payload.apiMode` and lacks tool-calling fallback on Responses.
- **Fork**: Adds `reason` and protocol/truncation `context` to `StructuredOutputError` (including `jsonErrorMessage`, plus up to 700-char snippets when `DEBUG_STRUCTURED_OUTPUT=1`); applies up to 4 conservative repairs on non-truncated JSON (trailing text or leading extra `}`); wires `payload.apiMode` into `shouldUseResponsesForGenerateObject`; lifts `json_schema` unsupported fallback to cover Responses; adds a Chat Completions fallback that parses JSON object text in `message.content` into a synthetic tool call when `tool_calls` is empty.

---

## 3. Voice Dictation, QQ & Bot Gateway, Heterogeneous Agents & CLI

### ✨ feat(heterogeneous): add Pi thinking-level probing, steering, background wait, and PWD sync

- **Purpose**: Complete Pi heterogeneous-agent UX with model-specific thinking levels, in-flight steering, and background-task waiting, and fix `PWD` mismatch for daemon-spawned CLIs.
- **Upstream**: Pi adapter/RPC exists without thinking-level probing or switching, desktop steering/queue sync, or background-task waiting/notification rendering; heterogeneous CLI launchers set `cwd` without updating POSIX `PWD`; connectionless CLI device-control deps are centralized in `connectionlessDeviceControlDeps`.
- **Fork**: Probes supported thinking levels per model via short-lived `pi --mode rpc` across device-control (registered through `connectionlessDeviceControlDeps`), server TRPC (aligned with current catalog types including `antigravity` / `deepseek-harness` and `auth_required`), desktop IPC, and 5-minute SWR cache, applying the chosen level via `set_thinking_level` RPC; adds desktop Pi steering and queue updates; renders `background-task-notification` in `PiAdapter` and adds CLI-side background task waiting; synchronizes POSIX `PWD` via `withWorkingDirectoryEnv` across all heterogeneous launchers.

### 🐛 fix(cli): do not block login on the browser process

- **Purpose**: Prevent `lh login` from hanging before device-code polling when the launched browser or URL handler stays open.
- **Upstream**: `login.ts` awaits `openBrowser(verifyUrl)`, which uses `execFile` and waits for the child process to exit.
- **Fork**: Fires `openBrowser` without blocking polling, switches to detached `spawn(..., { stdio: 'ignore' })` with `unref()`, and updates `.gitignore` (`.pi/`, `.pw-cache/`, `.amp/settings.json`) and a chat-input draft test mock.

### ✨ feat(chat): enable voice dictation for standard chat with a one-shot fallback

- **Purpose**: Stop treating unspecified `abilities.audio` as confirmed audio support on multimodal fallback, let standard chat models without native audio transcribe voice messages through configured ASR, restore a self-hosted realtime dictation flag, and fall back to record-then-transcribe one-shot ASR when no realtime `asr-gateway` is available.
- **Upstream**: Frontend and server multimodal fallback treat `abilities?.audio !== false` as audio-capable; standard chat never uses ASR for voice messages (only heterogeneous agents do); `voice_dictation` was removed and `enableVoiceDictation` is hardcoded to `ENABLE_BUSINESS_FEATURES`; composer dictation supports only realtime streaming via `/webapi/asr/realtime/session`.
- **Fork**: Tightens frontend and server multimodal fallback to require `abilities?.audio === true` (returning `MULTIMODAL_MODEL_AUDIO_UNSUPPORTED` otherwise); introduces `resolveVoiceSendMode` with priority `native audio > configured ASR transcription > confirmed multimodal fallback`; restores the default-off `voice_dictation` feature flag (`evaluateFeatureFlag || ENABLE_BUSINESS_FEATURES`) with `serverConfigSelectors.enableVoiceDictation` switched into `Dictation`; adds `VOICE_DICTATION_MODE` (`auto`/`realtime`/`oneshot`), an `OneshotDictationClient` (16 kHz PCM WAV capped at 60 s / 3 MB, posted inline to `asr.transcribe`), and `useDictation` probing realtime once in `auto` mode and degrading to one-shot on gateway/network unavailability (never on auth/billing errors).

### ✨ feat(xiaomimimo): add MiMo speech synthesis and recognition (#22)

- **Purpose**: Support Xiaomi MiMo-V2.5 TTS and ASR models, which ride on `/chat/completions` rather than standard `/audio/*` endpoints, and reject oversized audio locally.
- **Upstream**: `xiaomimimo` defines only chat models, inherits default OpenAI-compatible `/audio/*` handlers, and excludes only `tts` (not `asr`) during model list parsing.
- **Fork**: Adds 3 MiMo TTS models (including voice design and voice clone) and `mimo-v2.5-asr` with parameter definitions; overrides `textToSpeech` and `transcribe` in `LobeXiaomiMiMoAI` to speak MiMo's `/chat/completions` base64 audio protocol; enforces a 10 MB base64 limit (\~7.5 MiB raw) in `audioLimits.ts`; adds `asr` to `excludeKeywords`.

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
- **Upstream**: QQ uses generic access settings requiring manual openid entry and global `allowFrom`; `QQAdapter` handles only `@`-mentions, lacks `disconnect()`, and `BotMessageRouter.invalidateBot()` drops cache entries without shutting down old sockets; `AccessSection` hardcodes policy enums; `WakeRecords` takes a `source` object (`botWakeRecordsSource(botId)`) and `Body` disables records controls with the page's `disabled` flag.
- **Fork**: Adds Redis Lua rate-limited 15-minute `/bind` owner binding with polling UI; adds QQ-specific DM (`open`/`pairing`/`disabled`), group (`open`/`pairing`/`admins`), and device (`group`/reused `allowFrom`) policies plus group `/approve` pairing and schema-driven UI; supports `GROUP_MESSAGE_CREATE`, mention detection, hex openid stripping, and 3-second-timeout bot name lookup; implements `QQAdapter.disconnect()` and calls `chatBot.shutdown()` on invalidation or overwrite.

### ✨ feat(bot): configure wake models and fall back from native decisions (#30)

- **Purpose**: Allow self-hosted deployments to configure bot wake engine/model/provider via environment variables and fall back to structured-output emulation when native decision endpoints fail.
- **Upstream**: Bot wake classifiers always use built-in defaults, and `ModelRuntime.decide()` throws immediately when native `decision` fails.
- **Fork**: Adds `BOT_WAKE_ENGINE`, `BOT_WAKE_MODEL`, and `BOT_WAKE_PROVIDER`; retries native `decide()` failure once via `emulateDecision` (stripping `:decision`) when the error is not a caller/cancel/timeout/auth/rate-limit/quota/moderation error, rethrowing the original error if fallback also fails; records `decisionMode` (`native` / `emulated`) in generation trace metadata.

### ✨ feat(local-system): name the device and its capacity in the prompt (#32)

- **Purpose**: Tell agents which local device and static hardware capacity they are operating on without injecting dynamic load metrics that would bust prompt caches.
- **Upstream**: `DeviceSystemInfo` reports OS, arch, shell, and directories; `systemRole.ts` omits hostname and hardware capacity.
- **Fork**: Collects static `cpuCount`, `cpuModel`, `memoryTotalBytes`, and `diskTotalBytes` once on CLI/desktop connect, injects `**Device:** {{hostname}}` and `**Hardware:** {{hardware}}` into `local-system`'s system prompt on the server, and provides safe fallbacks outside server rendering.

### 🐛 fix(task): snapshot heterogeneous runtime model instead of wrapper model

- **Purpose**: Prevent heterogeneous Agent Tasks from inheriting the Agent row's legacy wrapper `model` as a CLI `--model` override, which overrides `heterogeneousProvider` defaults and causes gateway 404s.
- **Upstream**: `getAgentSnapshotForTaskCreate` and `TaskRunnerService.runTask` backfill `task.config` from `agents.model` / `agents.provider`; heterogeneous Agents keep their executable selection in `agencyConfig.heterogeneousProvider`, so a legacy wrapper model is copied into the Task and dispatched to Codex/Pi.
- **Fork**: Adds `resolveAgentTaskModelSnapshot` in `@lobechat/types` and uses it from both Task creation and execution backfill: subscription/local heterogeneous Agents snapshot the resolved `heterogeneousProvider` model (defaulting to `default`) with the runtime provider, personal API Agents snapshot `apiConfig.model` with its bound provider, unavailable API bindings stay unset, and regular Agents keep their wrapper snapshot unchanged.

---

## 4. Self-Hosting, Desktop Release Channels, Auth & Search

### ✨ feat(self-hosted): send queue callbacks to the deployment’s own address and audit schedules on boot

- **Purpose**: Let self-hosted queue services on the same private network call back LobeHub via an explicit internal base URL, unify callback URL resolution across workflows and schedulers, register the full set of background cron jobs on quota-free self-hosted queues, and audit queue health/schedules at startup.
- **Upstream**: No dedicated queue callback env var exists; workflows mix `INTERNAL_APP_URL || APP_URL` and `APP_URL`-only lookups inconsistently; `startServer.js` registers only 3 schedules using `APP_URL`, does not sync `UPSTASH_WORKFLOW_URL`, and performs no queue health or schedule audit; `packages/env/src/app.ts` does not declare `QSTASH_CALLBACK_BASE_URL`; `httpWebhook` has no Vercel bypass origin helper after upstream removed Vercel deployment support.
- **Fork**: Adds `getQStashCallbackBaseUrl()` (`QSTASH_CALLBACK_BASE_URL > APP_URL > INTERNAL_APP_URL`), applies it across all QStash/workflow dispatchers (preserving `AGENT_RUNTIME_BASE_URL` and explicit `webhook.baseUrl`), separates direct fetch vs QStash delivery in `httpWebhook`, and declares `QSTASH_CALLBACK_BASE_URL` in the env schema; `startServer.js` prefers `QSTASH_CALLBACK_BASE_URL || APP_URL`, defaults `UPSTASH_WORKFLOW_URL` to it, registers 7 extra background schedules (scheduled topics, task watchdog, verify sweep, trash purge, nightly agent-signal, hourly user memory, per-minute widget tick), audits `/v2/health` and `/v2/schedules` on boot for `QSTASH_PROVIDER=rustash`, and fills missing OpenAI mock fields in two server tests.

### 🐛 fix(task): align on-topic-complete webhook timeout and retry budget

- **Purpose**: Keep slow task settlements alive through the queue delivery and give redeliveries enough retry budget to outlast the 10-minute settle lease instead of dead-lettering after about 3 minutes.
- **Upstream**: `createTaskRunHooks` registers the `on-topic-complete` QStash webhook without a timeout or retry count, so `deliverWebhook` publishes it with the 30s default timeout; the `409 in-progress` response carries no `Retry-After`, and `agentHookWebhookSchema` has no `retries` field.
- **Fork**: Adds optional `retries` (0–100) to `agentHookWebhookSchema` and forwards it to QStash `publishJSON` only when set; configures the `on-topic-complete` webhook with `timeout: 300` and `retries: 11`, and returns `Retry-After: 60` on the `409 in-progress` response (status and body unchanged), so retries span 11 × 60s = 660s past the 10-minute lease on self-hosted rustash as well as managed QStash.

### ✨ feat(search): normalize relevance and authority scores and support a custom DeepSeek crawl base URL

- **Purpose**: Normalize relevance scores across search engines onto a common 0-3 scale and expose both relevance and source authority to the model, and allow self-hosted deployments to point DeepSeek web crawling at a custom API base URL while handling malformed URLs and missing titles safely.
- **Upstream**: Exa and Tavily emit raw 0-1 scores (vs DeepSeek's 0-3), `SearchContent` and `searchResultsPrompt` omit `score` and `authority`, `WebBrowsingManifest` does not document score/authority thresholds, and `crawImpl/deepseek.ts` hardcodes `https://api.deepseek.com/v1/tools/fetch`, leaves missing titles `undefined`, and parses `new URL(url)` without `try/catch`; `DeepSeekImpl` omits `authority` and `search.test.ts` omits `'deepseek'` from `allImpls`.
- **Fork**: Normalizes relevance across providers: DeepSeek passes `rerank_score` through unchanged on the 0-3 scale, Exa/Tavily/Anspire scale their 0-1 `score` by 3 onto 0-3, and engines without a real relevance score return `score: -1`; every provider now sets `authority` (DeepSeek passes 0-4 through, `-1` when unknown; the rest return `-1`), with missing or non-finite values mapping to `-1`; carries `score` and `authority` into XML `<item>` attributes, documents the 0-3/0-4 scales and `-1` unknown meaning in the model-facing search description, reads `DEEPSEEK_SEARCH_API_URL` in `crawImpl/deepseek.ts` with safe hostname parsing and title fallback, forwards `authority` in `DeepSeekImpl`, and adds `'deepseek'` to `search.test.ts`.

### ✨ feat(database): keep fork tables on their own migration chain

- **Purpose**: Isolate fork-owned PostgreSQL tables in a dedicated schema and migration chain so upstream Drizzle snapshots and migration timestamps are never polluted or skipped.
- **Upstream**: Only `packages/database/migrations` exists and `drizzle.config.ts` scans all of `packages/database/src/schemas`.
- **Fork**: Adds `hardy` schema (`schemas/hardy.ts`), `drizzle.fork.config.ts`, `packages/database/migrations-fork/` (`0000_fork_schema.sql`), and `db:generate:fork`; excludes `hardy.ts` from `drizzle.config.ts`; updates server, Docker, and test DB migration runners to apply upstream migrations first and fork migrations second under `__lobehub_fork_migrations`; adds `AUTH_INVITATION_CODES=""` to `Dockerfile` and `@codesandbox/nodebox` / `katex` to root `package.json`.

### ✨ feat(desktop): add the HARDY channel with full-package updates

- **Purpose**: Publish a fork-specific desktop `HARDY` release channel backed by `hardy-one/lobe-release` with distinct app identifiers and full-package updates only (no Core OTA), and pick the updater engine each channel actually uses while matching lowercase `-hardy.` GitHub release tags.
- **Upstream**: Runtime `UpdateChannel` only supports `stable` and `canary`, macOS always uses Sparkle, and non-macOS-Stable channels load external Core OTA bundles; `UpdaterManager` instantiates one engine at startup and never switches engines on `switchChannel()`; `electronUpdaterEngine` passes uppercase `'HARDY'` directly to `autoUpdater.channel`.
- **Fork**: Adds `HARDY` across desktop types, normalization, settings UI, packaging (`LobeHub-Hardy`, `lobehub-hardy`, `hardy-one/lobe-release`), rescue updater, macOS engine selection (skipping Sparkle for `electron-updater`), and disables Core OTA for `HARDY`; adds `resolveUpdateEngineKind(channel)`, caches engines per kind in `UpdaterManager` with serialized switching on init and update checks, and lowercases `'HARDY'` to `'hardy'` via `toUpdaterChannel`.

### 🔐 feat(auth): add invitation-code registration gate with magic-link support

- **Purpose**: Gate self-hosted account creation behind `AUTH_INVITATION_CODES` across password sign-up, OAuth/SSO creation, and cross-device magic-link verification.
- **Upstream**: No invitation-code env var, Better Auth plugin, or registration/sign-in UI gate exists.
- **Fork**: Adds `AUTH_INVITATION_CODES`, `GlobalServerConfig.enableInvitationCode`, and the Better Auth `invitationCode()` plugin enforcing codes in `databaseHooks.user.create.before` via header, 16-minute HttpOnly cookie, or 15-minute HMAC-SHA256 signed magic-link `callbackURL` (verified before token consumption); adds invitation-code inputs to registration and magic-link sign-in pages.

### 🐛 fix(memory): log processTopics WorkflowAbort at debug level (#2)

- **Purpose**: Stop normal Upstash Workflow step-suspension aborts in `processTopics` from spamming `console.warn` in production logs.
- **Upstream**: `processTopics.ts` logs `console.warn('workflow aborted:', error.message)` before rethrowing `WorkflowAbort`.
- **Fork**: Logs through `debug('lobe-server:workflows:memory-user-memory:process-topics')` and rethrows unchanged.

### 🔧 chore(docker): switch self-hosted compose to hardyone images and rustash

- **Purpose**: Point repository Docker Compose stacks and setup script to `hardyone/*` images and replace QStash with self-hosted `hardyone/rustash`.
- **Upstream**: Compose files and `setup.sh` use official `lobehub/*` images without a bundled queue (except `eval` using Upstash QStash).
- **Fork**: Switches `lobehub` and `lobehub-gateway` images to `hardyone/*`, adds `hardyone/rustash` with health checks to `deploy`/`dev`/`grafana`, and replaces QStash in `eval`.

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
- **Upstream**: `orchestrator.ts` instantiates intent judges with hardcoded `DEFAULT_MINI_SYSTEM_AGENT_ITEM`; `runMemoryActionAgent` uses the reviewed agent's model; `enqueueSelfIterationRun` starts from the builtin `slug` and only forwards optional caller-provided `input.model` / `input.provider` (used by the skill curator dispatch to pin `DEFAULT_MODEL`).
- **Fork**: Adds `systemAgent.agentSignalJudge` for the three intent classifiers, passes `resolveExpertiseModelConfig` (`systemAgent.expertise`) into `runMemoryActionAgent`, and resolves `expertise` `model` and `provider` into `execAgent` in `enqueueSelfIterationRun` as the fallback for callers without explicit overrides (`input.model ?? model`, `input.provider ?? provider`).

### 🐛 fix(verify): resolve account model for checklist generation and provider Responses API mode

- **Purpose**: Use the account's configured `verify` model for checklist/plan generation and make `generateObject` honor provider-level `enableResponseApi` settings.
- **Upstream**: `planGenerator.ts` hardcodes `VERIFY_PLAN_MODEL_CONFIG`; client relay watches only the default provider; `initModelRuntimeFromDB` scopes each provider-config read to its local branch and does not pass provider `enableResponseApi` or verify `supportResponsesApi` to runtime initialization.
- **Fork**: Resolves verify model in `user systemAgent.verify > SYSTEM_AGENT env > constant` order and relays all candidate providers; carries `enableResponseApi` out of the upstream request-scoped provider read without reusing the branch-local config, and injects validated `responseApiMode` and `modelSdkType` into server/client OpenAI-compatible runtimes and resolves them in `shouldUseResponsesAPI`.

### ✨ feat(expertise): retire lessons unused across recent topics

- **Purpose**: Automatically retire stale expertise lessons that have not been hit across recent conversations so the lesson store does not grow unbounded.
- **Upstream**: Nightly `ExpertiseIngestionService` writes hits and exits with no staleness retirement.
- **Fork**: Adds `ExpertiseModel.retireStaleLessons` over a 100-topic activity window (skipping young scopes with fewer than 100 topics), retiring active lessons older than the window with `<= maxHits` (default `0`) topic-level hits while preserving audit records, invoked best-effort after nightly ingestion.

### 🐛 fix(database): exclude AgentSignal review messages from nightly targets (#50)

- **Purpose**: Break self-triggering loops where nightly review prompts count as new activity and re-select the same agent every night.
- **Upstream**: `nightlyReview.ts` aggregates active agents without filtering `trigger = 'agent_signal'` topics or messages.
- **Fork**: Filters out `topics.trigger = 'agent_signal'` and `messages.metadata->>'trigger' = 'agent_signal'` in the nightly candidate query.

### ⚡️ perf(memory): bound and split memory retrieval and context pagination (#65, #68, #69)

- **Purpose**: Speed up ParadeDB BM25 lexical memory search and semantic context retrieval by avoiding cross-table `OR` conditions over wide joins and wide-row `ROW_NUMBER()` deduplication, and bound context pagination before parent lookup with deterministic ordering and an offset-independent `total`.
- **Upstream**: Lexical queries join `user_memories` with child tables before running cross-table `paradedb.match` (binding field names as parameters), and `searchContextsLexical` deduplicates over a wide join that matches legacy `userMemoryIds` through ids expanded by `contextMemoryIds`; `searchContextsSemantic` joins `user_memories` inside the candidate CTE through ids expanded from `userMemoryIds` and deduplicates all rows via `row_number()` before limiting; context pagination joins wide non-vector columns from `user_memories` and `user_memories_contexts` before `ORDER BY ... LIMIT/OFFSET`. All four semantic searches filter out rows with a NULL embedding vector via `hasEmbedding(...)`, because PostgreSQL sorts NULL first under `ORDER BY ... DESC` and unembedded rows can fill the candidate window.
- **Fork**: Splits parent and child BM25 lookups into two concurrent capped single-table queries (max 200 IDs each), maps/deduplicates IDs in memory, rewrites `searchContextsLexical` with single-table lookup plus a visible-parent `EXISTS` over ids expanded from both `userMemoryId` and `userMemoryIds` (`contextParentIds.ts`), passes validated SQL literal field names to `paradedb.match`, scans `userMemoriesContexts` directly in `searchContextsSemantic` with parent filters in a correlated `EXISTS` and `ORDER BY ... LIMIT` pushed into the candidate CTE, and bounds context pagination with narrow ID/sort-key CTEs (`contextVisibility.ts`) that compute `total` via `COUNT(DISTINCT memoryId)`, and preserves upstream's `hasEmbedding(userMemoriesContexts.descriptionVector)` filter in `searchContextsSemantic`'s `baseConditions`.

### ⚡️ perf(context-replay): skip document Markdown export in access checks

- **Purpose**: Avoid blocking the Node.js event loop with headless-editor `editorData`-to-Markdown projection when context replay only needs to check `accessSelf`.
- **Upstream**: `revokedContextSources` calls `AgentDocumentsService.getDocumentById`, which runs Markdown export on every checked document.
- **Fork**: Extracts raw DB row lookup into `findReadableDocumentById` and calls it directly in `revokedContextSources`.

### ⚡️ perf(message): cut list payload and coalesce gateway refreshes (#80)

- **Purpose**: Shrink chat message list payloads by omitting unused attachment document bodies and collapse bursts of gateway-triggered message refetches.
- **Upstream**: `message.getMessages` / `getMessagesByCursor` always fetch and return `documents.content` on `fileList`, including their guest-run fallback reads; `gatewayEventHandler` awaits full refetches independently on each event, and `notify_update` goes through `refreshAfterNotify`, which also refreshes the topic's credential requests when the event carries `credentialRequest`.
- **Fork**: Adds `includeFileContent` (default `true` in DB model for server LLM context, default `false` on tRPC list endpoints unless non-gateway browser context requests it) to skip selecting `documents.content` on both primary and guest-run reads; adds `messageRefreshCoordinator` to coalesce refreshes within a 32 ms window with at most one trailing refresh and immediate flush on `agent_runtime_end`, scheduling the tool-end refresh through the coordinator while `dispatchOnAfterCall` still receives the full conversation context.

### ✨ feat(personality): add the personality analysis module with behavioural-evidence Big Five evaluation

- **Purpose**: Add a standalone user personality analysis system (MBTI 4 dimensions + Big Five 30 facets) independent of upstream's memory layers, covering extraction, stability accumulation, history/rollback, context injection, settings, and UI; keep dimension scores stable across overlapping runs and read material incrementally without token waste, derive Big Five from a behavioural-evidence ledger with on-demand qualitative derivation instead of 0–100 numeric scores, while adapting personality memory retrieval to upstream's removal of the `experience` memory layer.
- **Upstream**: No personality tables, extractor, workflow, prompt injection section, TRPC router, or `/memory/personality` UI exist; upstream removed the `experience` layer from `RetrievedMemories` (leaving `Activity`, `Context`, and `Preference`), and no behavioural-evidence Big Five ledger exists.
- **Fork**: Adds `user_personality_profiles` and `user_personality_profile_histories` under `hardy` (`migrations-fork/0001_personality_tables.sql`) with retention pruning and rollback, and partial index `0002_messages_personality_cursor_index.sql` on `public.messages`; implements concurrent Call A (Big Five behavioural indicator judgement) + Call B (MBTI with `X` undetermined, strength/clearRounds accumulation, and 2-round `pending` flips) + attribution check + Call C summary with Call B `trend` (`stronger`/`same`/`weaker`/`new`), evidence deduplication via `m:<messageId>` / FNV-1a text fingerprints (`metadata.confirmation`, 40 per dimension, downgrading all-seen `stronger`/`weaker` to `same`), material watermark short-circuit (`no_new_material`), and `no_change` metadata-only updates; triggers `personalityUpdate` from `processTopics` gated by `memory.personalityAnalysis`; upgrades `metadata.material` to `(cursorAt, cursorId, lastRunAt)` with late-arrival catch-up, reads forward in 200-message batches with head-preserving budget trimming (min 3 user messages, scanning up to 1000 on sparse assistant runs), uses a `LIMIT 1` workflow pre-check, and advances the cursor only when both halves are `fresh` or the round is `no_change`; injects `<user_personality>` inside `<user_memory>` (without raw quotes); adds personal-space `personality` TRPC router, `deleteAll` integration, and `/memory/personality` page; introduces versioned indicator set `bigfive-1` (100 indicators across 30 facets) judged per message window into `hit` / `miss` / `n/a` / `pending` with verbatim quote verification (downgrading unverified `hit` to `pending`), per-window failure isolation with targeted missing-indicator retry, and bounded `metadata.evidenceLedger` storage (up to 12 windows plus per-indicator `rollup` counts, `facetIntervals` freeze baselines, and single `lastWindowFailure` audit); advances the material cursor on every persisted write and restores `metadata` alongside `document` on rollback; derives facet observations on demand (`derive.ts`, excluding `n/a`/`pending` from denominators) for `<user_personality>` injection and qualitative tier/coverage rendering in `/memory/personality`; updates `retrieval.ts` to query only `Activity`, `Context`, and `Preference` and bumps `promptVersion` to `personality-extraction.v4`; collects material through a single forward-only path (`collectPersonalityExtractionMaterial` scans forward with `selectForwardCandidates` and trims the head with `takeMaterialHead` against `MATERIAL_TOKEN_LIMIT`).

### 🐛 fix(memory): enforce persona length ceiling and trimming

- **Purpose**: Make the user persona writer actually produce a bounded persona at generation time instead of growing the document on every refresh.
- **Upstream**: `packages/memory-user-memory/src/prompts/persona.ts` asks to `aim for about 400-3000 words; go longer only when real detail exists` right after `merge new information rather than rewriting everything`, so the merge instruction overrides the soft length target and an oversized persona is never rewritten down.
- **Fork**: Makes the length rule the highest-priority refresh rule with a \~1000-word target, 400–3000 acceptable range and 3000-word hard ceiling that overrides preserving existing wording; requires rewriting an oversized baseline down toward the target by merging repeated facts, collapsing dated delivery logs into durable judgments, and replacing superseded events rather than truncating; replaces the merge-only instruction with preserving the user's substance rather than exact wording or superseded detail, and obeys the length rule first; keeps heading count small and asks for missing-signal invitations at most once per document.

### 🐛 fix(personality): retry conclusion call in place and harden structured output fallback

- **Purpose**: Keep a single failed conclusion call (Call C) from failing the whole personality extraction round and making the workflow step retry the completed measurements, since Call A judges every message window and can take minutes while Call C only reads the derived observation; and stop forced tool-call structured output (`generateObjectViaToolCalling`, used by DeepSeek-family and json\_schema-incompatible models) from failing when the model answers with schema-valid JSON in `message.content` instead of a tool call, forwarding the caller's `strict` schema flag only when the schema satisfies strict mode.
- **Upstream**: No personality extractor or conclusion recovery exists upstream; in the fork baseline `PersonalityExtractor.extractConclusion` makes a single conclusion call and lets a `StructuredOutputError` (for example `no tool calls returned`) or a transient provider error escape the extractor, so the workflow step retries the entire round including the completed A/B measurements. `generateObjectViaToolCalling` also throws `StructuredOutputError('no tool calls returned')` whenever no tool call is present even if `content` holds valid JSON, and `tool.function` never carries `strict`; `ChatCompletionFunctions` has no `strict` field.
- **Fork**: Adds `packages/memory-user-memory/src/personality/conclusionRecovery.ts` (`PERSONALITY_CONCLUSION_RECOVERY` enabled by default with 2 retries and 1 s / 3 s delays, `resolveConclusionRecovery`, `withConclusionRecovery`, `EmptyConclusionError`) and wraps only the conclusion call in it, retrying in place on `StructuredOutputError`, `ZodError` (schema parse failures), `EmptyConclusionError`, or `isTransientModelError` while reusing the in-memory measurement results; adds the `conclusionRecovery` extractor config override. On the structured-output side, adds `strict?: boolean` to `ChatCompletionFunctions` and forwards `strict: true` only when `processedSchema.strict === true` and `isStrictSchemaCompatible` accepts the schema (every object requires all properties, sets `additionalProperties: false`, and uses no constraint keywords such as `minLength`; incompatible schemas omit `strict` so DeepSeek `/beta` does not 400); when no tool call is returned, parses non-empty `content` with `parseStructuredOutputText` and accepts it only after validation against `processedSchema.schema` by a local JSON Schema draft-7 validator covering the `z.toJSONSchema` subset (`jsonSchemaValidation.ts`) that rejects malformed keyword shapes fail-closed; on parse/validation failure keeps the original `no tool calls returned` error and diagnostics plus an optional `fallbackReason`. Adds golden tests covering a retried conclusion call, a retried 503 provider error, a retried schema parse failure, and exhaustion without re-running measurements, plus strict-compatibility and malformed-validator tests.

### 🐛 fix(personality): use function tools for extraction calls

- **Purpose**: Avoid OpenAI rejecting personality extraction requests with `400 invalid_json_schema` because optional Zod fields were omitted from `required` under strict structured output.
- **Upstream**: The personality extractor sends all three structured calls through `response_format` with a strict JSON Schema, while persona extraction uses non-strict function tool calling.
- **Fork**: Routes the three personality extraction calls through the `personality_indicators`, `personality_dimensions`, and `personality_conclusion` function tools with an explicit `strict: false`, generates each tool's parameters from the existing Zod schema, and validates the returned arguments locally with Zod and `parseModelOutput` (malformed JSON arguments fall through to the schema failure instead of a raw `SyntaxError`); the business judgement logic is unchanged.

### ✨ feat(memory): expose nightly review switch on rustash self-hosted deployments

- **Purpose**: Let self-hosted deployments with `QSTASH_PROVIDER=rustash` show and toggle Nightly review in Settings → Memory, matching the nightly cron the rustash launcher registers, instead of hiding the switch behind the business-only gate.
- **Upstream**: `Memory.tsx`, its loading skeleton, and the `memory-nightly-review` Settings Search item all gate Nightly review on `ENABLE_BUSINESS_FEATURES`; `memory.nightlyReview.note` always starts with the paid-plan prefix; `GlobalServerConfig` has no runtime flag for the nightly job.
- **Fork**: Adds `GlobalServerConfig.enableNightlyReview` (`ENABLE_BUSINESS_FEATURES || QSTASH_PROVIDER === 'rustash'`) to `getServerGlobalConfig`, `serverConfigSelectors.enableNightlyReview`, and `SettingsSearchContext.enableNightlyReview`; gates the Memory switch, skeleton row, and search entry on that runtime flag; uses the new `memory.nightlyReview.selfHostedNote` (the existing note without the paid-plan prefix) outside business builds; adds regression tests for the server config flag and Memory settings.

---

## 6. Reasoning Compression

### ✨ feat(agent): add optional reasoning compression

- **Purpose**: Let users opt into compressing model reasoning before it is emitted in final results and persisted, using a separately selectable compression model, while keeping the main run successful on compression failure, timeout, or cancellation.
- **Upstream**: `finalizeCallLlmTurn` emits and persists raw reasoning unchanged; agent chat config and system-agent settings have no reasoning compression switch or model slot; `LLMTransport.stream` has no way to request a thinking-off compression call.
- **Fork**: Adds default-off `enableReasoningCompression` to agent chat config and the advanced chat params panel, adds `systemAgent.reasoningCompression` to the Flash model tier with default-mini fallback, compresses reasoning in magpie-style segments (first 300 / later 1100 chars, 3 concurrent calls, 20 s timeout, 64-segment cap) before final events and persistence only when the run model belongs to the DeepSeek, HY/Hunyuan, or Qwen families, resolves the compression model per run for client and server transports, maps `disableThinking` to model-card/provider-specific off parameters, and falls back to raw segments on failure, timeout, abort, signed reasoning, or multimodal reasoning.

---

## 7. Deterministic Context Compression

### ✨ feat(agent): add deterministic context compression

- **Purpose**: Preserve user input, assistant text and compact tool activity in compressed history instead of replacing the whole transcript with a model summary, while bounding the result.
- **Upstream**: `compressContext` sends the selected history to a model for every compression and stores only the generated hand-off summary; `ServerCompressionTransport` selects compression-group rows from the run's own conversation branch; `AgentEventCompressionComplete` and `compressContext` emit `durationMs` (wall time of the whole compression, failed attempts included) alongside `cache`; `applyCompressionToMessages` applies a finished compression to a run holding unsaved (non-persisted) messages; group-membership integration tests wait on LLM `[Context compression]` requests and read `outline()` from OpenAI Responses bodies.
- **Fork**: Adds `compressionHistory.ts` to render deterministic history (drops reasoning, keeps user/assistant text and non-standard role content, compresses tool calls and results), writes it directly when it fits the model-scaled budget (at most 50k raw tokens with the recent-block budget capped at 20k), and otherwise summarizes older deterministic blocks with a cold summary model while keeping the newer deterministic blocks; uses the same summary-planning helper for manual compaction with the same model-window-scaled cap, independent of the recompression threshold ratio; passes existing summaries separately and keeps recent deterministic text outside the summary prompt; preserves upstream's run-branch selection on compression-group reads; drops the `warm_prefix` strategy, its context-stream transport hook, the legacy raw-message prompt serializer and the `prefix` / `cache` payload fields from compression instructions, transports and completion events; records `deterministic_history` on the completion event.

---

## 8. Credential Tool Execution Gate

### 🐛 fix(creds): gate lobe-creds on creds-capable execution

- **Purpose**: Remove the `lobe-creds` builtin (and its creds facts / credential prompt) from runs that cannot actually consume saved credentials, so personal devices and sandbox-less topics stop surfacing credential-related behavior.
- **Upstream**: `discoverTools` always includes `lobe-creds` when the agent pins it or the activator discovers it, and reads credential facts whenever it is enabled or discoverable, regardless of the run's execution plan or sandbox provider.
- **Fork**: Adds pure `isCredsExecutionCapable` to `src/helpers/executionTarget.ts` (Market cloud sandbox per the existing reachable formula with `getSandboxProviderKind() === 'market'`, or a managed cloud device under `target === 'device'` / `device-wakeable`; everything else disabled) and appends `CredsIdentifier` to a copied disabled list passed to both `createServerAgentToolsEngine` and `resolveDiscoveryPool` when the run is not capable.

---

## 9. Global System Role

### ✨ feat(agent): add global system role prepend and append settings (#123)

- **Purpose**: Let users define one prepend and one append text block in `user_settings.general` (with a Settings UI entry) that wrap every conversational agent's resolved system role without a database migration.
- **Upstream**: `UserGeneralConfig` has no global system instruction fields, `resolveAgentConfig` only merges builtin runtime roles, reply-language instructions, page/task roles, and per-run instructions, and the conversation settings page has no global system role section.
- **Fork**: Adds optional `globalSystemRolePrepend` / `globalSystemRoleAppend` to `UserGeneralConfig` (no migration), a shared `composeSystemRoleWithGlobals` helper in `@lobechat/mecha` (trims blocks, treats blank as unset, returns the original role untouched when both are empty, joins non-empty parts with `\n\n` in Prepend → agent role → Append order, and keeps the reply-language instruction after Append while page/task roles remain part of the agent-role segment), carries the fields on `AgentConfigSnapshot` for both server and client resolvers (including page/task merged roles and builtin runtime roles, with group supervisor globals applied once to the final role), reads the same settings identity as the reply language in `resolveRunAgentConfig` so share visitors use their own instructions and isolated visitor snapshots never inherit the owner's, appends per-run `instructions` after the locale instruction, and passes the composed role through to heterogeneous CLI runs while preserving the explicit no-system-prompt contract for `bareRuntime` non-appending runtimes. Adds the `GlobalSystemRole` conversation settings section and `useGlobalSystemRole` autosave hook with two rich-text / Markdown source editor fields reading and writing the two fields through `setSettings` with debounced autosave plus blur flush, matching loading skeleton rows (without duplicate Chat Assist skeleton), settings-search anchors, and hand-written en-US / zh-CN `settingConversation.globalSystemRole.*` copy stating that regular, built-in, and heterogeneous CLI conversation agents are covered while background tasks such as memory and title generation are not.
- **Rebase note**: On upstream `3bd7029b50c` (next-message suggestion), `ChatAssistSectionSkeleton` also renders the conditional `nextMessageSuggestion` row; keep it alongside `GlobalSystemRoleSectionSkeleton` when resolving conflicts in `src/components/Skeleton/Settings/tabs/Conversation.tsx`.

---

## 10. Web Browsing Image Search

### ✨ feat(web-browsing): support image search modes

- **Purpose**: Let web browsing run normal web search, text-to-image search, or image-to-image search through one provider-agnostic execution path, with image references resolved uniformly on the server and in the client while leaving web-search retry behavior unchanged.
- **Upstream behavior**: Web search always runs as a text web query with sequential provider retries; `WebBrowsingExecutionRuntime` accepts only a non-empty query, DeepSeek has no image-search request/result modes, and the `search` tool schema always exposes the same category list without `image` input or provider capability guidance.
- **Fork behavior**: Adds shared image-search and crop-region types plus an `imageSearchModes` capability flag, an image-specific manifest builder covering all five capability states, and `image.ref`/`image.url` validation and matching through shared full-ref and shorthand helpers; `image_N` shorthand anchors to the nearest user message at or before the tool-call trigger (falling back to the last user message) on both server and client. Web and text-to-image search require a non-empty query while image-to-image may omit it. DeepSeek implements text-to-image and image-to-image request bodies and image result mapping without exposing `base64` to the model; the generic search service confirms a capable provider before any download, filters by mode and requested engine, preserves image parameters across provider fallback, converts public image URLs to base64 only when `LLM_VISION_IMAGE_USE_BASE64=1`, normalizes data-URI image inputs to raw base64, and returns `ImageSearchNotSupported` instead of throwing when no provider supports the mode. Server runtimes resolve persisted image refs through topic/thread/group messages (passing `groupId` for group runs when no topic or thread is present), file records, and `FileService` (returning raw base64 for data-URI results); client runtimes resolve refs from the calling conversation's `dbMessagesMap` entry instead of the active conversation and convert desktop-local static URLs to base64. Plain-text `webSearch` remains a GET `.query`; requests carrying an image use the POST `webSearchWithImage` mutation. Server tool discovery injects the enabled providers' modes into the manifest context. Client manifest context remains unknown because it has no synchronous provider-capability source without crossing into `packages/mecha`; the static unknown-state schema and retry guidance are the client fallback. `buildSearchApiSpec` lives in the leaf `searchApiSpec.ts` module so `manifest.ts` and `resolveManifest.ts` do not import each other, and the package root exports `resolveWebBrowsingManifest` alongside `WebBrowsingManifest`.
- **Review integration**: Image-reference resolution reads only files accessible in the ordinary workspace scope, enforces the 10 MiB reference cap plus JPEG/PNG/WebP/GIF magic-byte validation, passes accessible file bytes directly as base64, and fails closed instead of falling back to a stored URL. Search arguments validate category and engine arrays, empty image search results prefer a successful provider over another provider's error, and environments without image-search providers remove only the image-specific system-role rules while keeping score/authority guidance.

---

## 11. Image Search Thumbnails and Gallery Guidance

### ✨ feat(search): polish image search experience with thumbnails and gallery guidance

- **Purpose**: Align image search with DeepSeek's official ChatBot and LobeHub's web-search skill conventions so the model presents a small, relevant Markdown image gallery while the UI shows thumbnails and degrades gracefully when cached links expire or are hotlink-blocked.

- **Upstream behavior**: DeepSeek image results prefer the third-party `originurl` for `imgSrc` and the long `summary` for `content`; `WebBrowsingExecutionRuntime` returns only the plain search XML without image-specific guidance; inline search results render as shared `ToolResult` rows showing only a favicon, title, and hostname; image-to-image searches without a query show only a generic "Search pages" label with no query text; the portal list shows only a favicon.

- **Fork behavior**: DeepSeek maps `imgSrc` to `image.url` (falling back to `originurl`) and prefers the short `snippet` for `content` (falling back to `summary`), leaving plain web mapping unchanged. `WebBrowsingExecutionRuntime` appends an `<imageSearchGuidance>` block after the search XML only when image results are returned, instructing the model to prefer `renderUI` when available, otherwise display a curated few images with Markdown `![](imgSrc)`, plus `url` attribution, use the temporary (\~7 day) `imgSrc`/`thumbnail` links verbatim, pass `imgSrc` as `image.url` for chained image-to-image search, and avoid proactive image reading; plain web search content stays byte-identical and `state` is untouched with no `state.images`. The system role and all image-capable manifest branches carry the same guidance. Inline search results stay on the shared `ToolResult` rows: image results show a 36×36 thumbnail with loading/error states that retries `imgSrc` once after a failed `thumbnail` and falls back to a centered placeholder icon when no image loads, ordinary web results keep the favicon row, and invalid result URLs degrade to an empty hostname instead of throwing; the expanded `SearchInspector` uses image-to-image and text-to-image labels plus a reference-image placeholder when the query is empty (ordinary web search still renders only the query text), the portal list shows a 48×48 thumbnail with favicon fallback, and the three image-search i18n keys are added to the default bundle, en-US, and zh-CN.

- **Review integration**: Image-link guidance now limits temporary availability to cached links such as DeepSeek's \~7-day links, notes that other providers may return direct origin-host links, and tells the model to search again when a link fails to load.

---

## 12. Web Browsing Image Viewing

### ✨ feat(search): add fetchSingleImage and fetchMultiImage tools for web browsing

- **Purpose**: Let the model inspect the real pixels of search result candidates before showing them to the user, while preserving both the source page title and the image's own alt text and summary after an image search.
- **Upstream behavior**: DeepSeek image search returns the source page title in `title` and prefers the short `snippet` for `content`, dropping `image_alt`; `lobe-web-browsing` exposes only `search`, `crawlSinglePage`, and `crawlMultiPages`, with guidance that forbids proactively reading images; stale tool result image trimming only handles `lobe-message` reads.
- **Fork behavior**: DeepSeek image results keep `title: result.title || ''`, pass optional `imageAlt` from `image.image_alt`, and prefer `summary` over `snippet` for `content` (superseding the earlier `snippet`-first note) while the plain text search branch remains unchanged. `UniformSearchResult`, inline shared-surface rows (`ResultRow`), model-facing XML (`imageAlt` after `thumbnail`, omitted when empty), and the image row label (`imageAlt || title`) carry the new field. `lobe-web-browsing` adds `fetchSingleImage` and `fetchMultiImage` (1–12 unique URLs aligned with `CRAWL_MAX_URLS`, deduped preserving order, strict argument/URL validation, out-of-order resolver correlation, a 16 MiB batch base64 payload budget that skips over-budget images with contiguous attached numbering, inline or file-backed `state.images`); successful lines mark `attached image #N` matching `state.images` order, and the truncation notice reports requested and unique counts only when the unique count exceeds the cap. Server-side `ssrfSafeFetch` downloads (15s timeout, 5 MB cap, JPEG/PNG/WebP/GIF magic sniffing) upload via `FileService` under content-addressed SHA-256 keys (first 16 hex chars of image bytes, so query-distinguished thumbnails never overwrite each other and URL tokens never enter keys), pre-check and transact with `businessFileUploadCheck` against the user's quota, record `source: ToolResult` and `visibility: private`, and fall back to data URLs without DB, never persisting base64 when storage exists. The client `WebBrowsingExecutor` dispatches both APIs and batches public image URLs through the authenticated `webBrowsing.readRemoteImages` server proxy (15s download timeout, 5 MB cap, JPEG/PNG/WebP/GIF only, four concurrent downloads, 12 URLs per request, per-image failures isolated) to avoid browser CORS restrictions while keeping desktop-local static URLs on the client-side fetch path. `StaleToolResultTrim` drops old fetch image attachments and appends a re-call notice only after the result leaves the recent window (`keepRecentMessages`) and total tool chars reach the trim threshold (`minTotalToolChars`, default 100k); system role, manifest guidance, and runtime guidance prefer selection by `title`/`imageAlt`/`content`, prefer an inline `a2ui` `ImageGrid` when `<inline_visuals>` is in context or another suitable image-presentation tool with a Markdown `imgSrc` fallback, and allow targeted inspection; the client adds a shared Inspector (image icon, label, truncated URL or count) and Render (`PreviewGroup` + `Image`, max height 240, radius 8, wrapped row, text fallback); default, en-US, and zh-CN plugin labels (including workflow display/running names) are added.
- **Review integration**: Web-image storage uses per-user random UUID pathnames rather than content hashes and relies on `uploadFromBuffer`'s transactional quota callback, so two uploads of identical bytes cannot delete each other's object during rollback. Downloads enforce HTTP(S), embedded credentials, magic-byte, timeout cause-chain and 16 MiB batch-budget checks before upload; `webBrowsing.storeRemoteImages` requires `file:write` scope and returns authenticated file URLs, so client `state.images` never receives data URLs. The fetch-image projector keeps failure text, search thumbnail rows retry alternate image sources, and saved filters/image-to-image labels stay intact in the edit UI.
- **Scope**: DeepSeek image mapping, search result types and XML prompt, `packages/builtin-tool-web-browsing` (manifest, runtime, guidance, client Inspector/Render), including `ExecutionRuntime/fetchImages.ts` for strict argument validation, HTTP(S)-only URL checks, deduplication and `CRAWL_MAX_URLS` capping, ordered resolver correlation, per-image status lines, `attached image #N` markers, and `state.images`; `apps/server/src/services/toolExecution/serverRuntimes/storeWebImages.ts` and web-browsing runtime wiring, including SSRF-safe downloads (15s timeout, 5 MB limit), magic-byte media sniffing, content-addressed keys, quota-checked private `ToolResult` uploads, data URL fallback, and per-image errors; `apps/server/src/routers/lambda/webBrowsing.ts` and `src/services/webBrowsing.ts` for the authenticated `readRemoteImages` proxy; `StaleToolResultTrim`; workflow/chat labels in `locales/{en-US,zh-CN}/chat.json` and `packages/locales/src/default/chat.ts`, API-name label mapping in `src/features/Conversation/Messages/AssistantGroup/constants.ts`, and plugin labels in `packages/locales/src/default/plugin.ts` and `locales/{en-US,zh-CN}/plugin.json`; no schema/migrations, other search engines, tool-view-model projection, `analyzeMedia`, or `lobe-agent` changes.

---

## 13. Memory Writer Orphan Topic

### 🐛 fix(chat): keep memory-writer messages out of the blank draft view

- **Purpose**: Stop synchronous memory-writer runs from leaving `topic_id IS NULL` messages that the blank new-chat view picks up as an orphan draft, and make `Alt+N` draft saving collect folded tool-chain messages without creating multiple topics on repeated presses.
- **Upstream behavior**: `runMemoryActionAgent` skips creating a thread and seed user message when `input.topicId` is absent and passes `topicId: null` into `baseAppContext`, so the runtime's assistant/tool messages land under `NULL`; `SIDEBAR_HIDDEN_TRIGGERS` does not include `agent_signal`; `saveToTopic` takes only top-level display message ids and has no re-entrancy guard.
- **Fork behavior**: When `input.topicId` is absent, `runMemoryActionAgent` creates one hidden `trigger: 'agent_signal'` ownership topic via injectable `topicModel.create`, fails with `status: 'failed'` if that creation returns no id (never falling back to an orphan `topicId: null` run), persists the seed user message under it, and passes its id in `baseAppContext` while preserving `executeSync` and the synchronous result contract; `suppressSignal` is not set because this path calls `AgentRuntimeService.createOperation` directly and bypasses `turnSetup`, so the isolation-thread branch, async dispatch path, and operation marker remain unchanged. `TopicTrigger.AgentSignal` joins both `MAIN_SIDEBAR_EXCLUDE_TRIGGERS` and `SIDEBAR_HIDDEN_TRIGGERS` while `SIDEBAR_TOPIC_SOURCES` stays unchanged, so the default sidebar `excludeTriggers`, `matchesTopicTriggerFilter`, project/group sidebar queries, home `Recent` blacklist, and desktop tray recents hide it without offering it in the source filter. `listTopicsForMemoryExtractor` and `countTopicsForMemoryExtractor` share a NULL-safe `notMemoryWriterTopic()` predicate (`isNull(trigger) OR trigger <> 'agent_signal'`) so bulk/history memory extraction and its count agree while skipping the hidden topic without dropping normal untagged chats. `saveToTopic` delegates draft resolution to a sibling helper that collects raw bucket message ids (falling back to displayed ids including `assistantGroup` children and their `tools[].result_msg_id`, deduped with a `Set`) and guards concurrent calls with a private lock, leaving `switchTopic` untouched so the blank new-conversation view stays put after the draft is saved.
