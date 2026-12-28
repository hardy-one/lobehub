# Fork Commit Ledger (`hardy-one/lobehub` `next`)

This ledger tracks every commit carried on `next` ahead of `upstream/canary`.

- **Key**: exact commit subject (never commit hash, which changes on every rebase).
- **Maintenance rules**: see `AGENTS.md` -> **Fork Maintenance**.
  - On rebase conflict, check the entry's **Purpose** against `upstream/canary` first; if upstream already achieves the same outcome in another shape, drop the fork commit and delete its entry here.
  - When upstream behavior shifts in an area a fork commit still overrides, update the **Upstream** bullet.
  - When adding, amending, squashing, or dropping commits on `next`, update this ledger in the same change.

---

## 4. Self-Hosting, Desktop Release Channels, Auth & Search

### 📝 docs(agents): target next as fork trunk and add fork commit ledger (#57)

- **Purpose**: Keep AI agents and maintainers aligned on `next` as this fork's trunk branch, continuous rebase discipline, and per-commit upstream/fork behavior tracking.
- **Upstream**: `AGENTS.md`, `pr`, and `cleanup-git-worktrees` skills target `canary` and have no fork maintenance section or commit ledger.
- **Fork**: Retargets `AGENTS.md`, `.agents/skills/pr/SKILL.md`, and `.agents/skills/cleanup-git-worktrees/SKILL.md` to `next`, adds the **Fork Maintenance** section in `AGENTS.md`, and creates this ledger at `.agents/fork/COMMITS.md` (header, rules, and section headings) so it exists from the first fork commit; each subsequent commit on `next` inserts its own entry block in the same commit.

---

### ✨ feat(self-hosted): send queue callbacks to the deployment’s own address and audit schedules on boot

- **Purpose**: Let self-hosted queue services on the same private network call back LobeHub via an explicit internal base URL, unify callback URL resolution across workflows and schedulers, register the full set of background cron jobs on quota-free self-hosted queues, and audit queue health/schedules at startup.
- **Upstream**: No dedicated queue callback env var exists; workflows mix `INTERNAL_APP_URL || APP_URL` and `APP_URL`-only lookups inconsistently; `AgentRuntimeService` derives its internal callback base from `appEnv.APP_URL` alongside the renamed `GoAgentRuntime` deployment configuration; `startServer.js` forwards shutdown signals to the server child and registers only 3 schedules using `APP_URL`, does not sync `UPSTASH_WORKFLOW_URL`, and performs no queue health or schedule audit; `packages/env/src/app.ts` does not declare `QSTASH_CALLBACK_BASE_URL`; `httpWebhook` has no Vercel bypass origin helper after upstream removed Vercel deployment support.
- **Fork**: Adds `getQStashCallbackBaseUrl()` (`QSTASH_CALLBACK_BASE_URL > APP_URL > INTERNAL_APP_URL`), applies it across the QStash/workflow dispatchers it touches, including `AgentRuntimeService` (preserving `AGENT_RUNTIME_BASE_URL` and explicit `webhook.baseUrl`), `StaleOperationReaper`, `httpWebhook` QStash deliveries (direct fetch keeps `INTERNAL_APP_URL || APP_URL`), lambda `userMemory`, goal/task schedulers, workflow handlers and workflow trigger URLs, separates direct fetch vs QStash delivery in `httpWebhook`, and declares `QSTASH_CALLBACK_BASE_URL` in the env schema; `startServer.js` prefers `QSTASH_CALLBACK_BASE_URL || APP_URL`, defaults `UPSTASH_WORKFLOW_URL` to it, registers 8 extra background schedules (scheduled topics, task watchdog, verify sweep, trash purge, agent-signal retention prune, nightly agent-signal, hourly user memory, per-minute widget tick), audits `/v2/health` and `/v2/schedules` on boot for `QSTASH_PROVIDER=rustash`, retains the upstream Docker signal-forwarding regression test alongside schedule registration tests, and fills missing OpenAI mock fields in two server tests. Rustash schedule registration and boot audit recognize existing schedules by target callback `destination` as well as `scheduleId`, reusing an existing schedule id on the expected destination to avoid duplicates and not flagging hand-configured schedules on expected destinations as unmanaged. Scope caveat: two dispatchers still build callback URLs from `INTERNAL_APP_URL || APP_URL` and were not converted: `apps/server/src/workflows/inboundWebhook/index.ts` and `apps/server/src/router-hono/workflows/memory-user-memory/workflows/autoDispatch.ts` (the scheduled-topic queue endpoints in `apps/server/src/services/agentRuntime/runSlotWake.ts` and `apps/server/src/services/aiAgent/pipeline/scheduledTopicDispatch.ts` also still use that fallback).

### ✨ feat(search): normalize relevance and authority scores and support a custom DeepSeek crawl base URL

- **Purpose**: Normalize relevance scores across search engines onto a common 0-3 scale and expose both relevance and source authority to the model, and allow self-hosted deployments to point DeepSeek web crawling at a custom API base URL while handling malformed URLs and missing titles safely.
- **Upstream**: Exa and Tavily emit raw 0-1 scores (vs DeepSeek's 0-3), `SearchContent` and `searchResultsPrompt` omit `score` and `authority`, `WebBrowsingManifest` does not document score/authority thresholds, and `crawImpl/deepseek.ts` hardcodes `https://api.deepseek.com/v1/tools/fetch`, leaves missing titles `undefined`, and parses `new URL(url)` without `try/catch`; `DeepSeekImpl` omits `authority` and `search.test.ts` omits `'deepseek'` from `allImpls`.
- **Fork**: Normalizes relevance across providers: DeepSeek passes `rerank_score` through unchanged on the 0-3 scale, Exa/Tavily/Anspire scale their 0-1 `score` by 3 onto 0-3, and engines without a real relevance score return `score: -1`; every provider now sets `authority` (DeepSeek passes 0-4 through, `-1` when unknown; the rest return `-1`), with missing or non-finite values mapping to `-1`; carries numeric `score` and `authority` into XML `<item>` attributes, emitting `authority` only when the value is numeric and `>= 0` (so `-1` unknown is omitted), documents the 0-3/0-4 scales and `-1` unknown meaning in the model-facing search description, reads `DEEPSEEK_SEARCH_API_URL` only in the crawler (`packages/web-crawler/src/crawImpl/deepseek.ts`, where it applies solely to fetching `/v1/tools/fetch`; the search implementation `apps/server/src/services/search/impls/deepseek/index.ts` still uses the hardcoded official `https://api.deepseek.com` endpoint) with safe hostname parsing and title fallback, forwards `authority` in `DeepSeekImpl`, and adds `'deepseek'` to `search.test.ts`.

### ✨ feat(database): keep fork tables on their own migration chain

- **Purpose**: Isolate fork-owned PostgreSQL tables in a dedicated schema and migration chain so upstream Drizzle snapshots and migration timestamps are never polluted or skipped.
- **Upstream**: Only `packages/database/migrations` exists and `drizzle.config.ts` scans all of `packages/database/src/schemas`.
- **Fork**: Adds `hardy` schema (`schemas/hardy.ts`), `drizzle.fork.config.ts`, `packages/database/migrations-fork/` (`0000_fork_schema.sql`), and `db:generate:fork`; excludes `hardy.ts` from `drizzle.config.ts`; updates server, Docker, and test DB migration runners to apply upstream migrations first and fork migrations second under `__lobehub_fork_migrations`; adds `AUTH_INVITATION_CODES=""` to `Dockerfile` and `@codesandbox/nodebox` / `katex` to root `package.json`.

### ✨ feat(desktop): add the HARDY channel with full-package updates

- **Purpose**: Publish a fork-specific desktop `HARDY` release channel backed by `hardy-one/lobe-release` with distinct app identifiers and full-package updates only (no Core OTA), and pick the updater engine each channel actually uses while matching lowercase `-hardy.` GitHub release tags.
- **Upstream**: Runtime `UpdateChannel` only supports `stable` and `canary`, macOS always uses Sparkle, and non-macOS-Stable channels load external Core OTA bundles; `UpdaterManager` instantiates one engine at startup and never switches engines on `switchChannel()`; `electronUpdaterEngine` passes uppercase `'HARDY'` directly to `autoUpdater.channel`.
- **Fork**: Adds `HARDY` across desktop types, normalization, settings UI, packaging (`LobeHub-Hardy` / `lobehub-desktop-hardy`, `hardy-one/lobe-release`), rescue updater, macOS engine selection (skipping Sparkle for `electron-updater`), and disables Core OTA for `HARDY` (`hardy-full-updates-only`, component feeds use `stable`); extends `UpdaterCtr` valid channels and `CliUpdateManager` (disables CLI OTA on HARDY with `hardy-full-updates-only`, toggling/restarting scheduled checks on channel switch); updates `apps/desktop/shell/{core-loader,main,rescue/index}.js` and `scripts/electronWorkflow/{buildDesktopChannel,setDesktopVersion}.ts` for HARDY local builds; adds `resolveUpdateEngineKind(channel)`, caches engines per kind in `UpdaterManager` with serialized switching on init and update checks, and lowercases `'HARDY'` to `'hardy'` via `toUpdaterChannel`.

### 🔐 feat(auth): add invitation-code registration gate with magic-link support

- **Purpose**: Gate built-in self-hosted account creation behind `AUTH_INVITATION_CODES`, covering email/password registration and new-user magic-link registration while leaving OAuth/SSO and existing-user sign-in unrestricted.
- **Upstream**: No invitation-code env var, Better Auth plugin, or registration/sign-in UI gate exists.
- **Fork**: Adds `AUTH_INVITATION_CODES`, `GlobalServerConfig.enableInvitationCode`, and the Better Auth `invitationCode()` plugin enforcing codes only during built-in account creation via header, 16-minute HttpOnly cookie, or 15-minute HMAC-SHA256 signed magic-link `callbackURL`; rejects tampered or expired signed decisions, permits existing users to request and verify Magic Link sign-in without a code, and never adds invitation state or cookies to OAuth/SSO; adds the invitation-code field to new-user email registration and reveals it on magic-link sign-in only after `check-user` identifies a new account.

### 🐛 fix(memory): log processTopics WorkflowAbort at debug level (#2)

- **Purpose**: Stop normal Upstash Workflow step-suspension aborts in `processTopics` from spamming `console.warn` in production logs.
- **Upstream**: `processTopics.ts` logs `console.warn('workflow aborted:', error.message)` before rethrowing `WorkflowAbort`.
- **Fork**: Logs through `debug('lobe-server:workflows:memory-user-memory:process-topics')` and rethrows unchanged.

### 🔧 chore(docker): switch self-hosted compose to hardyone images and rustash

- **Purpose**: Point repository Docker Compose stacks and setup script to `hardyone/*` images and replace QStash with self-hosted `hardyone/rustash`.
- **Upstream**: Compose files and `setup.sh` use official `lobehub/*` images without a bundled queue (except `eval` using Upstash QStash).
- **Fork**: Switches `lobehub` and `lobehub-gateway` images to `hardyone/*`, adds `hardyone/rustash` with health checks to `deploy`/`dev`/`grafana`, and replaces QStash in `eval`. `docker-compose/setup.sh` defaults `SOURCE_URL` to the fork repository (`hardy-one/lobehub`) on `next` so running it without `--url` downloads fork compose/env files (`hardyone/*` images, bundled rustash); `--url` override still works. On first run, `setup.sh` replaces the three Rustash/QStash placeholders in `.env` with independent random hex values and preserves existing non-placeholder values on later runs.

### 🐛 fix(task): align on-topic-complete webhook timeout and retry budget (#121)

- **Purpose**: Keep slow task settlements alive through the queue delivery and give redeliveries enough retry budget to outlast the 10-minute settle lease instead of dead-lettering after about 3 minutes.
- **Upstream**: `createTaskRunHooks` registers the `on-topic-complete` QStash webhook without a timeout or retry count, so `deliverWebhook` publishes it with the 30s default timeout; the `409 in-progress` response carries no `Retry-After`, and `agentHookWebhookSchema` has no `retries` field.
- **Fork**: Adds optional `retries` (0–100) to `agentHookWebhookSchema` and forwards it to QStash `publishJSON` only when set; configures the `on-topic-complete` webhook with `timeout: 300` and `retries: 11`, and returns `Retry-After: 60` on the `409 in-progress` response (status and body unchanged), so retries span 11 × 60s = 660s past the 10-minute lease on self-hosted rustash as well as managed QStash. The `SETTLED` delivery dedup marker TTL is 14 days (covering rustash default backoff across 11 retries, which caps at 24h per retry after the first few delays), not 3 days.

## 1. Mobile, PWA, Theme, Editor & UI Rendering

### ✨ feat(theme): add Solarized and Catppuccin neutral presets

- **Purpose**: Reduce dark-mode glare from near-black backgrounds by adding Solarized and Catppuccin neutral palettes with distinct page, container, and elevated surface steps.
- **Upstream**: `ThemeSwatchesNeutral` exposes only `@lobehub/ui`'s five built-in neutral palettes regardless of appearance mode, and `AppTheme` passes `neutralColor` directly without mode filtering.
- **Fork**: Registers five 13-step neutral scales (`solarized`, `catppuccin-mocha`, `catppuccin-macchiato`, `catppuccin-frappe`, plus light-mode `catppuccin-latte`) via `registerLobeNeutral`, filters the swatch picker by active appearance mode, and falls back to `defaultNeutralColor` when switching to an incompatible appearance.

### ✨ feat(shell): use the dark page colour for web shells and auth fallback

- **Purpose**: Eliminate pure `#000` flashes on dark-mode first paint, auth fallback views, and browser chrome by aligning them with the `#1a1b1d` dark page surface.
- **Upstream**: `index.html`, `index.auth.html`, `index.workbench.html`, `apps/workbench/index.html`, and `AuthErrorBoundary` hardcode `#000` in dark mode; `index.html` lacks `<meta name="theme-color">` and system dark-mode CSS fallback.
- **Fork**: Adds shared surface tokens (`#f8f8f8` / `#1a1b1d`), `ThemeColorMeta`, and `themeColor` helpers; updates the four HTML shells (`index.html`, `index.auth.html`, `index.workbench.html`, `apps/workbench/index.html`) and `AuthErrorBoundary` to `#1a1b1d`, and adds `theme-color` meta tags plus an inline first-paint sync script in `index.html`.

### ✨ feat(pwa): make the app installable on phones

- **Purpose**: Enable standalone mobile PWA installation without Android maskable icon cropping, stale root-scoped Service Workers trapping phones in the desktop shell, or repeated install prompts.
- **Upstream**: `index.mobile.html` uses white (`#fff`) / black (`#000`) first-paint backgrounds and (while it already links `<link rel="manifest" href="/manifest.webmanifest" />`) lacks `apple-touch-icon`, `viewport-fit=cover`, mobile web-app meta tags, and `theme-color`; the Hono `/manifest.webmanifest` route (`apps/server/src/router-hono/spa/seoRoutes.ts`) advertises `maskable` icons and defaults to `#000000`; Workbox precaches `html` without copying SW assets to `public/_spa`; no SW cleanup/registration or mobile install prompt exists.
- **Fork**: Adds mobile PWA meta tags, safe-area viewport, and `#1a1b1d` surface color; drops `maskable` icons from the Hono manifest route and sets the dark `#1a1b1d` default with `color_scheme_dark`; removes `html` from Workbox precaching, disables Workbox navigation fallback, and copies `sw.js`/`workbox-*.js` into `public/_spa/`; unregisters legacy `/` Service Workers on both web and mobile before registering `/_spa/sw.js` on mobile; mounts `ThemeColorMeta` and a dismissible mobile `PWAInstall` prompt.

---

### ✨ feat(mobile): paint MobileNavLayout container surface and fix isMobile precedence

- **Purpose**: Give mobile scroll areas a distinct container background surface and prevent desktop bundle flags from overriding server-reported mobile state.
- **Upstream**: `MobileNavLayout` leaves its background transparent to `body`; `SPAGlobalProvider` evaluates `(serverConfig?.isMobile ?? typeof __MOBILE__ !== 'undefined') ? __MOBILE__ : false`, which returns `false` whenever `__MOBILE__` is `false`; `clientMetadata.ts` does not export `isMobileClient`.
- **Fork**: Paints `MobileNavLayout` with `cssVar.colorBgContainer`, fixes `SPAGlobalProvider` to prefer `serverConfig?.isMobile` before falling back to `__MOBILE__`, and exports `isMobileClient(userAgent)` in `clientMetadata.ts`.
- **Dead code note**: `isMobileClient` has no production consumer at HEAD (only `packages/utils/src/server/__tests__/clientMetadata.test.ts` imports it).

### ✨ feat(mobile): add fullscreen agent profile, new-topic button, and reorganized phone navigation

- **Purpose**: Provide a dedicated mobile agent profile screen and chat header new-topic button while simplifying the phone bottom bar and moving secondary destinations into the Profile tab.
- **Upstream**: Mobile `/agent/:aid/profile` reuses the desktop profile view; `AgentCategory` has been removed, with speaking/opening settings moved to the mobile character card and connectors to the tools page; mobile `ChatHeader` no longer has a `TopicEngineSwitcher` (removed by #26521) but keeps slot sizing that holds action buttons beside a long title cut with grid ellipsis, and has no new-topic button; the bottom `NavBar` shows three tabs (Chats, Market, Me) and Profile lacks Agents/Tasks/Market links.
- **Fork**: Adds a dedicated fullscreen `MobileAgentProfile` route, adds `NewTopicButton` to the mobile `ChatHeader` while relying on upstream's revised header layout and title ellipsis, preserves upstream's removal of the obsolete `AgentCategory` and of `TopicEngineSwitcher`, trims the bottom `NavBar` to two tabs (renaming Chats to Agents and dropping Market), and adds Agents, Tasks, and Market entries under Profile.

### ✨ feat(mobile): refine phone session list, placeholders, CLI tags, and search actions

- **Purpose**: Tighten mobile session list typography, remove desktop hotkey hints from mobile input placeholders, and add CLI badges and row actions to mobile agent lists and search results.
- **Upstream**: Mobile `CollapseGroup` headers use a filled background band; `ListItem` title typography is already set by upstream's StyleX `BaseListItem` title style (density font size `14px`, weight 500, line-height 1.2); mobile input placeholders display desktop `<hotkey>` hints; mobile agent lists and `AgentSearchList` omit heterogeneous CLI badges, pin indicators, action menus, and a working create-group modal.
- **Fork**: Removes the `CollapseGroup` header fill band on mobile in StyleX, adds a 10px top margin and secondary label color there, keeps hover at `colorFillSecondary`, and tightens the mobile header title to 13px/500; adds mobile-specific placeholders without hotkeys (`sendPlaceholderMobile`, `sendPlaceholderChatMobile` in en-US, zh-CN, and default chat bundles); renders heterogeneous CLI tags on mobile agent rows and search results; adds pin badges, dropdown row actions, and `useCreateGroupModal` to `AgentSearchList`; exposes `heterogeneousType` and `updatedAt` on `AgentRow`; adds the `heteroAgent.modelSelector.reasoning.minimal` / `.off` locale keys (en-US, zh-CN, default) and `heteroAgent.defaultName` (default bundle).
- **Dead code note**: `AgentRow.heterogeneousType` and `AgentRow.updatedAt` in `useHomeAgentRows.ts` have no production consumer at HEAD (populated but never read by a component).

### 🐛 fix(chat-input): project composer text via markdown writers without escaping

- **Purpose**: Stop remark serialization from backslash-escaping ordinary characters, inflating blank lines, or leaving trailing spaces after full-width punctuation when sending or re-editing composer text, while preserving formatting and topic reference tags.
- **Upstream**: `ChatInput` and `EditorModal` read content via `getDocument('markdown', { format: false })`, which runs remark escaping; `ReferTopicNode` has no `toTag()`; `groupOfBlock` in `messageIndex.ts` only indexes `assistantGroup` and omits `supervisor`.
- **Fork**: Adds `readEditorText.ts` to serialize blocks directly through Lexical `markdownWriters` (joining non-empty blocks with `\n\n`, skipping cursor nodes, trimming trailing spaces after full-width punctuation, emitting `<refer_topic ... />` via `ReferTopicNode.toTag()`, and falling back to plain-text projection when markdown writers are absent); includes `supervisor` in `isTurnGroup` and adds optional `taskCompletions` to `UIChatMessage`.
- **Dead code note**: `UIChatMessage.taskCompletions` in `packages/types/src/message/ui/chat.ts` has no consumer at HEAD (type field only).

### ✨ feat(markdown): keep streaming formulas intact and copy them as LaTeX source

- **Purpose**: Prevent unclosed LaTeX delimiters during streaming from letting regex preprocessing rewrite Markdown table pipes (`|`) into `\vert{}` and silence strict-mode KaTeX warnings during streaming validation; let users copying rendered math formulas from chat messages get editable `$...$` / `$$...$$` LaTeX source instead of broken rendered glyphs.
- **Upstream**: `@lobehub/ui`'s `useMarkdownContent` preprocesses the entire streaming string regardless of unclosed formula delimiters; `@lobehub/streamdown` validates LaTeX with default/warn KaTeX strictness; `MarkdownMessage` renders KaTeX formulas without loading `katex/contrib/copy-tex`; `@lobehub/editor`'s `COPY_COMMAND` unconditionally overwrites `text/plain` with serialized Markdown.
- **Fork**: Adds patch files `patches/@lobehub__ui.patch`, `patches/@lobehub__streamdown.patch`, and `patches/@lobehub__editor.patch` and registers all three in `pnpm-workspace.yaml`; patches `@lobehub/ui` with `findSafeBoundary` so LaTeX preprocessing stops before unclosed `\(`, `\[`, `$$`, or code fences (leaving single `$` untouched), patches `@lobehub/streamdown` to set `strict: false` in streaming formula validation, and patches `@lobehub/editor` (plugin and headless builds) to keep Lexical's selection text in `text/plain` unless the selection has none (such as image-only selections), keeping serialized Markdown in `text/markdown`; adds `MarkdownMessage`'s mount hook and `latexCopy.ts` using a retryable `loadOnce` helper that lazy-loads `katex/contrib/copy-tex` once to intercept formula copy events.

### 💄 style(sidebar): give idle topics a placeholder icon

- **Purpose**: Eliminate the blank leading gap on ordinary idle topics in the sidebar list.
- **Upstream**: Idle topics without a workspace avatar, creator avatar, running spinner, or source icon render an empty 16px transparent `<span>`.
- **Fork**: Renders a muted `Hash` (`#`) placeholder icon for idle topics, keeping the empty `<span>` only during the active topic's masked running-tail window to avoid flicker.

### 🐛 fix(editor): stop overwriting clipboard text/plain with escaped markdown

- **Purpose**: Preserve native plain text when copying from `@lobehub/editor` instead of overwriting `text/plain` with escaped Markdown syntax.
- **Upstream**: `@lobehub/editor`'s `COPY_COMMAND` handler unconditionally calls `clipboardData.setData('text/plain', markdown)` after Lexical populates clipboard data.
- **Fork**: Adds `src/features/ChatInput/InputEditor/copyPlainText.test.ts` regression coverage for the `@lobehub/editor` patch: patch-file assertions for both published entry points (`es/plugins/markdown/plugin/index.js`, `es/headless.js`) and four copy scenarios exercised against the installed package. The patch file and `pnpm-workspace.yaml` entry themselves live in `c348e4b95b2`; this commit adds only the test and ledger entry. The actual installed/patched `@lobehub/editor` version is `7.7.0` (per `package.json`/`pnpm-workspace.yaml` catalog); the commit message still says `7.1.0` and is intentionally left untouched.

### ✨ feat(model-icons): add plant icons for routed model groups

- **Purpose**: Give custom routed model groups (`maple`, `sage`, `fern`, `moss`, listed with or without `group/`) dedicated icons that scale stroke weight cleanly across sizes and themes.
- **Upstream**: `LobeIcons` only matches brand models and `@lobehub/icons` entries.
- **Fork**: Adds `plantModel.ts` and `PlantModelIcon.tsx` with four 48x48 SVGs, light/dark palettes, and size-adaptive stroke widths, intercepted in `ModelIcon`; matches the four names case-insensitively both bare (Magpie bare model IDs) and as `group/<name>`, leaving other `provider/<name>` ids alone.

### ⚡️ perf(shell): cache SPA assets from the app itself

- **Purpose**: Apply proper SPA asset caching headers on self-hosted deployments without caching unhashed files like `sw.js` as `immutable`.
- **Upstream**: After the Next.js removal, `apps/server/src/router-hono/spa/publicFile.ts` marks only `/_spa*/assets/` immutable and revalidates every other public file with `public, max-age=0, must-revalidate`; `vercel.json` no longer exists.
- **Fork**: Extends the Hono `servePublicFile` hashed-asset matcher to all six content-hashed SPA directories (`assets`, `devtools`, `i18n`, `model-bank`, `shiki`, `vendor`) across the `_spa*` entry prefixes, so hashed files get `public, max-age=31536000, immutable` while `sw.js` and other unhashed files keep revalidating.

## 2. Model Catalog, Magpie Gateway & Model Runtime

### ✨ feat(model-bank): expand OpenCode Go/Zen catalogs and add per-model sdkType routing

- **Purpose**: Track full OpenCode Go and Zen model catalogs split by vendor and route each model through its actual wire protocol (Anthropic, Google, OpenAI Responses, or Chat Completions).
- **Upstream**: OpenCode Go and Zen each use a single catalog file without `sdkType`; Zen statically mounts `zenModels` and lacks native Gemini routing; Go fetches `models.dev` synchronously; `modelParse.ts` matches exact IDs only with remote values taking precedence; model refresh skips `settings` merging and drops custom model metadata; `userEndpointHosts.test.ts` counts `handleCreateVideoWebhook`/`handlePollMusicStatus` as network-asking methods only because that route resolution fetches `models.dev`.
- **Fork**: Splits Go (36 models) and Zen (85 models) into per-vendor files with `sdkType` and empties Zen's static `chatModels`; adds end-to-end `ModelSdkType` persistence and routing (`modelSdkRouting.ts`, single-flight `modelsDev.ts`, 4-way `opencodeGateway.ts` with native Gemini URL rewriting and `x-opencode-session`), injects per-model `modelSdkType`/`modelSdkOverrides` into server and client OpenCode runtime initialization, threads `modelSdkType` and a runtime-level `responseApiMode` option through `shouldUseResponsesAPI` (`apiMode.ts`, `factoryOptions.ts`, `openaiCompatible/index.ts`), and adds optional `apiMode` to `GenerateObjectPayload` plus the standalone `responseApiRoute.ts` routing helper; defines `LOBE_USER_AGENT` (`lobehub/<version>`) in `packages/const/src/version.ts` and sends it on Google requests; changes `modelParse.ts` to strip slash prefixes and prefer `model-bank` over remote fields; merges `settings` and empty/`id`-equal display names on refresh while preserving custom model metadata; omits missing Google display names/token limits. With no synchronous `models.dev` fetch on route resolution, the endpoint-host test's webhook and music payloads now exercise the providers' own network calls (webhook headers/raw body, a fal inference id) instead of relying on that fetch.

### ✨ feat(runtime): identify outbound requests as LobeHub

- **Purpose**: Standardize outbound HTTP `User-Agent` headers as `lobehub/<version>` across runtimes, link parsers, and quota samplers.
- **Upstream**: No shared UA constant exists; `openaiCompatible` sends no default UA, while other clients either omit it or hardcode inconsistent strings such as `LobeChat/1.0` or `LobeHub/<version>`.
- **Fork**: Consumes `LOBE_USER_AGENT` from `@lobechat/const` (defined by the earlier `a1c2d2ea766` model-bank commit), injects it by default via `withLobeUserAgent` in `openaiCompatible` (overridable by provider headers), and adopts it across Azure OpenAI, ChatGPT, GitHub Copilot, Ollama, Replicate, Vertex AI, Volcengine, `uriParser`, and `kimiCode/quotaSampler`; also extends `listOpenAICompatibleModels` to extract remote model metadata (`context_length` -> `contextWindowTokens`, `max_tokens`/`max_output_tokens` -> `maxOutput`, `name` -> `displayName`) as fallback fields under `model-bank` cards for known models and for unknown models.

### 🔇 fix(model-runtime): stop warning when Gemini schema is sanitised

- **Purpose**: Remove noisy `console.warn` output during routine Gemini tool and structured-output schema sanitization.
- **Upstream**: `sanitizeGeminiSchema` logs `console.warn` whenever stripping invalid `enum` or `required` fields.
- **Fork**: Strips those invalid fields silently without logging warnings.

### 🐛 fix(model-list): preserve manual abilities on refresh

- **Purpose**: Keep user-edited model ability toggles intact across remote model list refreshes without freezing untouched abilities.
- **Upstream**: Remote list refresh rebuilds abilities from remote data and overwrites user overrides on remote models, while generic updates replace the full settings object.
- **Fork**: Adds `settings.manualAbilities` and records only ability keys whose values changed from the prior model row, including explicit `false`; rows without the marker are treated as having no manual overrides. Refresh merges abilities as `manualAbilities > remote > existing`, preserves explicit `false` and non-empty all-false ability maps instead of collapsing them to `null`, and carries manual choices through database updates and unrelated settings or name edits.

### 🐛 fix(model-runtime): read model ids through a gateway's namespace

- **Purpose**: Let OpenAI protocol detection recognize models served behind multi-segment gateway or routing prefixes (such as `remote-magpie/group/gpt-6-luna` or `workbuddy/gpt-6-luna`).
- **Upstream**: `providers/openai/modelId.ts` only strips direct `codex/` or `openai/` prefixes and checks raw IDs against `responsesAPIModels`.
- **Fork**: Adds `stripGatewayNamespace` to locate the first OpenAI model segment after `/` while preserving `codex/` (Responses) vs `openai/` (OpenRouter Chat Completions) semantics, and applies it across normalization and static rule lookups.

### ✨ feat(magpie): read the gateway's model catalog, pricing and capabilities over model-bank's (#14)

- **Purpose**: Let Magpie gateway metadata override static `model-bank` cards for modalities, pricing, display names, limits and capabilities; list chat models under the bare/prefixed ids Magpie itself chooses while covering gateway-hosted image, video, embedding, speech, transcription and decision models; and detect tool calling and search from the gateway.
- **Upstream**: `magpie/index.ts` maps only image input (`vision`), ignoring audio, video, image output, tool capability, `web_search` and pricing; `ChatModelCard` and client refresh lack `audio`; `modelParse.ts` prefers `model-bank` after the OpenCode commit; `fetchMagpieModels` calls `client.models.list()` without extra headers, receiving only chat models, dropping bare ids that share a name with a `provider/model` id, and dropping duplicate IDs; `settings.reasoningEffort` is read only from `model-bank`; and the batch model update validates cards through `BatchUpdateAiModelWriteSchema` and `translateLegacyModelSettings` without accepting an explicit chat-type id set.
- **Fork**: Adds `preferCardValues` to `modelParse.ts` so Magpie gateway capabilities, limits, names and prices win over `model-bank`; maps `audio`, `video`, `imageOutput`, per-token and `magpie_price` tiered/volume pricing, `web_search` and tool capability from the gateway; wires `audio` through `ChatModelCard` and client model refresh; fetches chat models from a plain `/v1/models` call carrying only `X-Magpie-Prices: 1` (no `X-Magpie-Drawers`, which would mark LobeHub as another Magpie and suppress bare ids) and keeps every listed chat id as-is without dropping bare ids beside prefixed ones; fetches non-chat models in a second call with `?kind=image,video,embedding,speech,transcription` plus `X-Magpie-Deciders: 1` and `X-Magpie-Prices: 1` (`X-Magpie-Deciders` supplies the picker's decision rows that `?kind=decision` misses); maps `kind` to model `type` (`image`/`video`/`embedding`/`decision`/`speech`→`tts`/`transcription`→`asr`, or `tts`/`asr`) and keeps non-chat rows from that call only when they carry a non-chat `kind`; merges duplicate chat+image IDs into a `type: 'chat'` card with `imageOutput: true`; and builds `settings.reasoningEffort` from valid gateway levels when `model-bank` has no card. When Magpie explicitly returns `reasoning: false`, the parser drops inherited static reasoning effort and reasoning-specific `extendParams` while retaining unrelated static settings; when the gateway leaves reasoning undeclared, normal static-card inheritance is preserved. Extends the batch model update with an optional `explicitChatTypeIds` set (layered on upstream's `BatchUpdateAiModelWriteSchema` validation and `translateLegacyModelSettings` migration) so the database batch upsert can change an existing `image` row to `chat` for gateway-confirmed `chat` kinds and merged chat+image cards, while omitted `kind` and default `chat` values do not overwrite non-chat types.

### 🐛 fix(model-runtime): tolerate image usage without token breakdown (#33)

- **Purpose**: Prevent image generation jobs from failing when OpenAI-compatible gateways omit `usage.input_tokens_details`.
- **Upstream**: `convertOpenAIImageUsage` dereferences `usage.input_tokens_details.image_tokens` and `.text_tokens` directly, throwing `TypeError` when the breakdown is missing.
- **Fork**: Treats `input_tokens_details` as optional, attributing `input_tokens` to text tokens with `0` image input tokens and falling back `total_tokens` to input plus output.

### 🐛 fix(model-runtime): add structured output diagnostics, conservative JSON repair, and content fallback

- **Purpose**: Improve resilience and diagnosability of `generateObject` when gateways treat forced tool calling as advisory or emit minor JSON syntax defects, and honor explicit `apiMode`.
- **Upstream**: `StructuredOutputError` carries only a message; `parseStructuredToolArguments` runs a single `JSON.parse`; empty `tool_calls` throws immediately; `generateObject` ignores `payload.apiMode` and lacks tool-calling fallback on Responses.
- **Fork**: Adds `reason` and protocol/truncation `context` to `StructuredOutputError` (including `jsonErrorMessage`, plus up to 700-char snippets when `DEBUG_STRUCTURED_OUTPUT=1`); applies up to 4 conservative repairs on non-truncated JSON (trailing text or leading extra `}`); wires `payload.apiMode` into `shouldUseResponsesForGenerateObject`; lifts `json_schema` unsupported fallback to cover Responses; adds a Chat Completions fallback that parses JSON object text in `message.content` into a synthetic tool call when `tool_calls` is empty. The chat-completions tool fallback synthesizes a tool call from text only when exactly one tool is defined and the parsed value passes schema validation; `jsonErrorMessage` has echoed input excerpts stripped so default logs keep positions/categories without model text (DEBUG snippets unchanged). Union-typed schemas accept values matching at least one declared type.

---

## 5. Self-Evolution, Context & Memory Performance, and Personality Analysis

### ⚡️ perf(context-engine): bucket document sizes to protect the prompt prefix

- **Purpose**: Preserve LLM prompt-cache prefix hits by preventing minor document edits from changing exact character counts or column alignment in the injected document index.
- **Upstream**: `AgentDocumentInjector` formats exact character counts / 1-decimal sizes and dynamically computes `sizeWidth` from the widest row; the Go `go/pkg/contextengine/provider_documents.go` document index mirrors that exact formatting.
- **Fork**: Buckets `formatSize` into six order-of-magnitude labels (`empty`, `<1k`, `~1k`, `~10k`, `~100k`, `~1M`) and fixes `SIZE_COLUMN_WIDTH` to `5`; `go/pkg/contextengine/provider_documents.go` mirrors the same buckets and fixed SIZE width while keeping `formatChangeSize` exact for change notes, and the bothEngines document fixture expects the bucketed value.

### ✨ feat(agent-signal): resolve user model settings for intent judges and self-evolution runs

- **Purpose**: Honor user-configured models for Agent Signal intent classifiers, feedback-triggered memory actions, self-evolution memory writes, and background self-iteration runs instead of hardcoded defaults or target agent models.
- **Upstream**: `orchestrator.ts` instantiates intent judges with hardcoded `DEFAULT_MINI_SYSTEM_AGENT_ITEM`; `runMemoryActionAgent` uses the reviewed agent's model; `enqueueSelfIterationRun` starts from the builtin `slug` and only forwards optional caller-provided `input.model` / `input.provider` (used by the skill curator dispatch to pin `DEFAULT_MODEL`).
- **Fork**: Adds `systemAgent.agentSignalJudge` for the three intent classifiers, passes `resolveExpertiseModelConfig` (`systemAgent.expertise`) into `runMemoryActionAgent`, resolves the same `systemAgent.expertise` model and provider for `handleUserMemoryAction` feedback-triggered memory actions and self-evolution memory writes, resolves `expertise` `model` and `provider` into `execAgent` in `enqueueSelfIterationRun` as the fallback for callers without explicit overrides (`input.model ?? model`, `input.provider ?? provider`), and adds the matching `systemAgent.agentSignalJudge` setting locale keys (en-US, zh-CN, default) plus the zh-CN rename of `systemAgent.expertise.title` from `Agent 自进化` to `Agent 自进化写入`.

### 🐛 fix(verify): resolve account model for checklist generation and provider Responses API mode

- **Purpose**: Use the account's configured `verify` model for checklist/plan generation and make `generateObject` honor provider-level `enableResponseApi` settings.
- **Upstream**: `planGenerator.ts` hardcodes `VERIFY_PLAN_MODEL_CONFIG`; client relay watches only the default provider; `initModelRuntimeFromDB` scopes each provider-config read to its local branch and does not pass provider `enableResponseApi` or verify `supportResponsesApi` to runtime initialization.
- **Fork**: Resolves verify model in `user systemAgent.verify > SYSTEM_AGENT env > constant` order and relays all candidate providers; wires provider `enableResponseApi` (validated through `providerSupportsResponsesApi`, which checks the provider card's `supportResponsesApi` or `isResponsesApiSupportedSdkType`) as runtime `responseApiMode` in server `initModelRuntimeFromDB`/`resolveProviderResponseApiMode` and client `initializeWithClientStore`; moves `isResponsesApiSupportedSdkType` into the new shared `packages/const/src/aiProvider.ts` for provider settings and runtime checks; forwards `payload.apiMode` as `userApiMode` in `generateObject.ts` and adds routing unit tests. The `GenerateObjectPayload.apiMode` field, runtime `responseApiMode` option, and `shouldUseResponsesAPI` handling for `modelSdkType`/`responseApiMode` themselves were introduced by the earlier `a1c2d2ea766` model-bank commit.
- **Review integration**: `generateObject.ts` forwards `payload.apiMode` as `userApiMode` so the structured-output tests pass standalone; `isResponsesApiSupportedSdkType` moved to `@lobechat/const/aiProvider` so the provider settings UI, server `resolveProviderResponseApiMode`/`initModelRuntimeFromDB`, and custom-provider `enableResponseApi` checks share one rule.

### ✨ feat(expertise): retire lessons unused across recent topics

- **Purpose**: Automatically retire stale expertise lessons that have not been hit across recent conversations so the lesson store does not grow unbounded.
- **Upstream**: Nightly `ExpertiseIngestionService` runs `ExpertiseUpkeepService.upkeepAgent` after ingestion to fold repeated lessons and archive lessons unused for `EXPERTISE_UNUSED_DAYS` (90 days) once the domain has seen at least 10 runs since their last use, protecting lessons the user wrote, edited or restored and lessons that enforce a rule.
- **Fork**: Adds `ExpertiseModel.retireStaleLessons` scanning all `expertiseDomains` under the current `userId`/`workspaceId` (a broader scope than upstream's single agent-bound domain), resolving each domain's topic window from its explicit agent bindings or, for a user-level binding, from the owner's own recent topics within the domain's workspace; uses a 100-topic activity window (skipping scopes with fewer than 100 topics as young), retires active lessons older than the window with `<= maxHits` (default `0`) topic-level hits while preserving audit records and skipping the same protected lessons as upstream; invoked best-effort after nightly `upkeepAgent` and adds `retired` (and skipped-domain diagnostics) to the nightly review result so both the calendar/run-gated and topic-window policies hold.

### 🐛 fix(database): exclude AgentSignal review messages from nightly targets (#50)

- **Purpose**: Break self-triggering loops where nightly review prompts count as new activity and re-select the same agent every night.
- **Upstream**: `nightlyReview.ts` aggregates active agents without filtering `trigger = 'agent_signal'` topics or messages.
- **Fork**: Filters out `topics.trigger = 'agent_signal'` and `messages.metadata->>'trigger' = 'agent_signal'` in the nightly candidate query.

### ✨ feat(personality): add the personality analysis module with behavioural-evidence Big Five evaluation

- **Purpose**: Add a standalone user personality analysis system (MBTI 4 dimensions + Big Five 30 facets) independent of upstream's memory layers, covering extraction, stability accumulation, history/rollback, context injection, settings, and UI; keep dimension scores stable across overlapping runs and read material incrementally without token waste, derive Big Five from a behavioural-evidence ledger with on-demand qualitative derivation instead of 0–100 numeric scores, while adapting personality memory retrieval to upstream's removal of the `experience` memory layer.
- **Upstream**: No personality tables, extractor, workflow, prompt injection section, TRPC router, or `/memory/personality` UI exist; upstream removed the `experience` layer from `RetrievedMemories` (leaving `Activity`, `Context`, and `Preference`), and no behavioural-evidence Big Five ledger exists.
- **Fork**: Adds `user_personality_profiles` and `user_personality_profile_histories` under `hardy` (`migrations-fork/0001_personality_tables.sql`) with retention pruning and rollback, and partial index `0002_messages_personality_cursor_index.sql` on `public.messages`; implements concurrent Call A (Big Five behavioural indicator judgement) + Call B (MBTI with `X` undetermined, strength/clearRounds accumulation, and 2-round `pending` flips) + attribution check + Call C summary with Call B `trend` (`stronger`/`same`/`weaker`/`new`), evidence deduplication via `m:<messageId>` / FNV-1a text fingerprints (`metadata.confirmation`, 40 per dimension, downgrading all-seen `stronger`/`weaker` to `same`), material watermark short-circuit (`no_new_material`), and `no_change` metadata-only updates written under the same metadata revision CAS so concurrent unchanged rounds cannot overwrite each other; triggers `personalityUpdate` from `processTopics` gated by `memory.personalityAnalysis`, which is enabled by default as an opt-out setting (absent or `true` allows analysis, only `false` disables it; `isPersonalityAnalysisEnabled` checks `!== false`); persists `metadata.material` (the consumed material watermark carrying the newest included message, count and run timestamp), `metadata.scan` (the forward scan position, kept at the later of the material cursor and any scanned-but-not-consumed position), `metadata.stagedSamples` (bounded User utterances scanned but not yet consumed), and `metadata.revision` (independent metadata CAS counter, missing reads as 0) on every profile write; reads forward from `metadata.scan` in 200-message batches with head-preserving budget trimming (min 3 user messages, scanning up to 1000 messages for an existing profile and 10000 before the first profile, restoring staged samples before scanning), checkpoints scan progress plus staged samples with a revision CAS when a round stays below the User floor, uses a `LIMIT 1` workflow pre-check, and moves the material cursor on every persisted or `no_change` write while keeping it unchanged on skipped rounds; injects `<user_personality>` inside `<user_memory>` (without raw quotes); adds personal-space `personality` TRPC router, `deleteAll` integration, and `/memory/personality` page; introduces versioned indicator set `bigfive-1` (100 indicators across 30 facets) judged per message window into `hit` / `miss` / `n/a` / `pending` with verbatim quote verification (downgrading unverified `hit` to `pending`), per-window failure isolation with targeted missing-indicator retry, and bounded `metadata.evidenceLedger` storage (up to 12 windows plus per-indicator `rollup` counts, `facetIntervals` freeze baselines, and single `lastWindowFailure` audit); moves the material cursor and advances `metadata.revision` on every persisted write and `no_change` update, and restores `metadata` alongside `document` on rollback; derives facet observations on demand (`derive.ts`, excluding `n/a`/`pending` from denominators) for `<user_personality>` injection and qualitative tier/coverage rendering in `/memory/personality`; updates `retrieval.ts` to query only `Activity`, `Context`, and `Preference` and bumps `promptVersion` to `personality-extraction.v4`; collects material through a single forward-only path (`collectPersonalityExtractionMaterial` restores `metadata.stagedSamples`, scans forward from `metadata.scan`, and trims the head with `takeMaterialHead` against `MATERIAL_TOKEN_LIMIT`, persisting scan progress and staged User samples when a trimmed round cannot reach the three-message floor). Material cursors preserve PostgreSQL microsecond timestamps through `createdAtIso` and `messageStrictlyAfter`, so messages sharing a millisecond are neither repeated nor skipped.

### ✨ feat(agent): add optional reasoning compression (#115)

- **Purpose**: Let users opt into compressing model reasoning before it is emitted in final results and persisted, using a separately selectable compression model, while keeping the main run successful on compression failure, timeout, or cancellation.
- **Upstream**: `finalizeCallLlmTurn` emits and persists raw reasoning unchanged; agent chat config and system-agent settings have no reasoning compression switch or model slot; `LLMTransport.stream` has no way to request a thinking-off compression call; `ServerLLMTransport.streamCompletion` now takes a `{ model, onDevice, provider, watched }` options object and reports waits through `reportModelWait`, with provider silence watched by `watchModelResponse` (which accepts a `stopped` signal) and chats run through `chatUnderWatch`; deployment-name eligibility uses the shared `isProviderAcceptDeploymentName` helper.
- **Fork**: Adds default-off `enableReasoningCompression` to agent chat config and the advanced chat params panel, adds `systemAgent.reasoningCompression` to the Flash model tier with default-mini fallback, compresses reasoning in magpie-style segments (first 300 / later 1100 chars, 3 concurrent calls, 20 s timeout, 64-segment cap) before final events and persistence only when the run model belongs to the DeepSeek, HY/Hunyuan, or Qwen families, resolves the compression model per run for client and server transports, maps `disableThinking` to model-card/provider-specific off parameters, preserves the shared deployment-name predicate against the effective `requestPayload`, combines the caller abort signal with upstream's provider-silence watch on server compression streams, and falls back to raw segments on failure, timeout, abort, signed reasoning, or multimodal reasoning.

### 🐛 fix(creds): gate lobe-creds on creds-capable execution (#118)

- **Purpose**: Remove the `lobe-creds` builtin (and its creds facts / credential prompt) from runs that cannot actually consume saved credentials, so personal devices and sandbox-less topics stop surfacing credential-related behavior.
- **Upstream**: `discoverTools` applies deployment-level tool gating and sandbox-browser availability checks, but always includes `lobe-creds` when the agent pins it or the activator discovers it, and reads credential facts whenever it is enabled or discoverable, regardless of the run's execution plan or sandbox provider; `request.integration.test.ts` and `execAgent.pluginTriState.test.ts` fixtures assume `lobe-creds` is always discoverable.
- **Fork**: Adds pure `isCredsExecutionCapable` to `src/helpers/executionTarget.ts` (Market cloud sandbox per the existing reachable formula with `getSandboxProviderKind() === 'market'`, or a managed cloud device under `target === 'device'` / `device-wakeable`; everything else disabled) and appends `CredsIdentifier` to a copied disabled list passed to both `createServerAgentToolsEngine` and `resolveDiscoveryPool` when the run is not capable, preserving deployment-disabled tools in that same list. The pure `isCredsExecutionCapable` formula is preserved; the server tool-discovery gate additionally requires per-user Market sandbox availability (`isSandboxAvailableForUser`) before enabling `lobe-creds` through the Market cloud-sandbox branch (managed cloud device branch unaffected). Tests cover the creds-capable path by mocking `isSandboxAvailableForUser` in `request.integration.test.ts`, and the sandbox-less plugin fixture asserts `lobe-creds` is in `disabledPluginIds`.

### 🐛 fix(memory): enforce persona length ceiling and trimming (#117)

- **Purpose**: Make the user persona writer actually produce a bounded persona at generation time instead of growing the document on every refresh.
- **Upstream**: `packages/memory-user-memory/src/prompts/persona.ts` asks to `aim for about 400-3000 words; go longer only when real detail exists` right after `merge new information rather than rewriting everything`, so the merge instruction overrides the soft length target and an oversized persona is never rewritten down.
- **Fork**: Makes the length rule the highest-priority refresh rule with a \~1000-word target, 400–3000 acceptable range and 3000-word hard ceiling that overrides preserving existing wording; requires rewriting an oversized baseline down toward the target by merging repeated facts, collapsing dated delivery logs into durable judgments, and replacing superseded events rather than truncating; replaces the merge-only instruction with preserving the user's substance rather than exact wording or superseded detail, and obeys the length rule first; keeps heading count small and asks for missing-signal invitations at most once per document.

### 🐛 fix(personality): retry conclusion call in place and harden structured output fallback

- **Purpose**: Keep a single failed conclusion call (Call C) from failing the whole personality extraction round and making the workflow step retry the completed measurements, since Call A judges every message window and can take minutes while Call C only reads the derived observation; and stop forced tool-call structured output (`generateObjectViaToolCalling`, used by DeepSeek-family and json\_schema-incompatible models) from failing when the model answers with schema-valid JSON in `message.content` instead of a tool call, forwarding the caller's `strict` schema flag only when the schema satisfies strict mode.
- **Upstream**: No personality extractor or conclusion recovery exists upstream; in the fork baseline `PersonalityExtractor.extractConclusion` makes a single conclusion call and lets a `StructuredOutputError` (for example `no tool calls returned`) or a transient provider error escape the extractor, so the workflow step retries the entire round including the completed A/B measurements. `generateObjectViaToolCalling` also throws `StructuredOutputError('no tool calls returned')` whenever no tool call is present even if `content` holds valid JSON, and `tool.function` never carries `strict`; `ChatCompletionFunctions` has no `strict` field.
- **Fork**: Adds `packages/memory-user-memory/src/personality/conclusionRecovery.ts` (`PERSONALITY_CONCLUSION_RECOVERY` enabled by default with 2 retries and 1 s / 3 s delays, `resolveConclusionRecovery`, `withConclusionRecovery`, `EmptyConclusionError`) and wraps only the conclusion call in it, retrying in place on `StructuredOutputError`, `ZodError` (schema parse failures), `EmptyConclusionError`, or `isTransientModelError` while reusing the in-memory measurement results; adds the `conclusionRecovery` extractor config override. On the structured-output side, adds `strict?: boolean` to `ChatCompletionFunctions` and forwards `strict: true` only when `processedSchema.strict === true` and `isStrictSchemaCompatible` accepts the schema (every object requires all properties, sets `additionalProperties: false`, and uses no constraint keywords such as `minLength`; incompatible schemas omit `strict` so DeepSeek `/beta` does not 400); when no tool call is returned, parses non-empty `content` with `parseStructuredOutputText` and accepts it only after validation against `processedSchema.schema` by a local JSON Schema draft-7 validator covering the `z.toJSONSchema` subset (`jsonSchemaValidation.ts`) that rejects malformed keyword shapes fail-closed; on parse/validation failure keeps the original `no tool calls returned` error and diagnostics plus an optional `fallbackReason`. Adds golden tests covering a retried conclusion call, a retried 503 provider error, a retried schema parse failure, and exhaustion without re-running measurements, plus strict-compatibility and malformed-validator tests.

### 🐛 fix(personality): use function tools for extraction calls (#120)

- **Purpose**: Avoid OpenAI rejecting personality extraction requests with `400 invalid_json_schema` because optional Zod fields were omitted from `required` under strict structured output.
- **Upstream**: The personality extractor sends all three structured calls through `response_format` with a strict JSON Schema, while persona extraction uses non-strict function tool calling.
- **Fork**: Routes the three personality extraction calls through the `personality_indicators`, `personality_dimensions`, and `personality_conclusion` function tools with an explicit `strict: false`, generates each tool's parameters from the existing Zod schema, and validates the returned arguments locally with Zod and `parseModelOutput` (malformed JSON arguments fall through to the schema failure instead of a raw `SyntaxError`); the business judgement logic is unchanged.

## 3. Voice Dictation, QQ & Bot Gateway, Heterogeneous Agents & CLI

### ✨ feat(heterogeneous): add Pi thinking-level probing, steering, background wait, and PWD sync

- **Purpose**: Complete Pi heterogeneous-agent UX with model-specific thinking levels and background-task waiting, and fix `PWD` mismatch for daemon-spawned CLIs.
- **Upstream**: Pi adapter/RPC exists without thinking-level probing or switching, or background-task waiting/notification rendering; heterogeneous CLI launchers set `cwd` without updating POSIX `PWD`; connectionless CLI device-control deps are centralized in `connectionlessDeviceControlDeps`.
- **Fork**: Probes supported thinking levels per model via short-lived `pi --mode rpc` across device-control (registered through `connectionlessDeviceControlDeps`), server TRPC (aligned with current catalog types including `antigravity` / `deepseek-harness` and `auth_required`), desktop IPC, and 5-minute SWR cache, applying the chosen level via `set_thinking_level` RPC; renders `background-task-notification` in `PiAdapter` and adds CLI-side background task waiting; synchronizes POSIX `PWD` via `withWorkingDirectoryEnv` across all heterogeneous launchers.
- **Rebase note**: On upstream `74ecf0ecffd` (creative model picker), `SelectorMenu` and `CreativeSelector` share `useHeteroSelector`; the probe lives in that hook (using `cwd`/`deviceId`/`targetReady` from `useTargetModelCatalog`), `buildSelectorView` receives `runtimeEffortLevels`, and the reasoning row is hidden when the model serves a single level.

---

### 🐛 fix(cli): do not block login on the browser process

- **Purpose**: Prevent `lh login` from hanging before device-code polling when the launched browser or URL handler stays open.
- **Upstream**: `login.ts` awaits `openBrowser(verifyUrl)`, which uses `execFile` and waits for the child process to exit.
- **Fork**: Fires `openBrowser` without blocking polling and switches to detached `spawn(..., { stdio: 'ignore' })` with `unref()`; updates `.gitignore` to ignore `.pi/`, `.pw-cache/`, and `.amp/*` while `!.amp/` and `!.amp/settings.json` un-ignore and keep the Amp settings file trackable (replacing the blanket `.amp/` ignore), and updates a chat-input draft lexical-reader mock while preserving upstream's mobile-surface mock.

### ✨ feat(chat): enable voice dictation for standard chat with a one-shot fallback

- **Purpose**: Stop treating unspecified `abilities.audio` as confirmed audio support on multimodal fallback, let standard chat models without native audio transcribe voice messages through configured ASR, restore a self-hosted realtime dictation flag, and fall back to record-then-transcribe one-shot ASR when no realtime `asr-gateway` is available.
- **Upstream**: Frontend and server multimodal fallback treat `abilities?.audio !== false` as audio-capable; standard chat never uses ASR for voice messages (only heterogeneous agents do); `voice_dictation` was removed and `enableVoiceDictation` is hardcoded to `ENABLE_BUSINESS_FEATURES`; composer dictation supports only realtime streaming via `/webapi/asr/realtime/session`.
- **Fork**: Tightens frontend and server multimodal fallback to require `abilities?.audio === true` (returning `MULTIMODAL_MODEL_AUDIO_UNSUPPORTED` otherwise); introduces `resolveVoiceSendMode` with priority `native audio > configured ASR transcription > confirmed multimodal fallback`; restores the default-off `voice_dictation` feature flag (`evaluateFeatureFlag || ENABLE_BUSINESS_FEATURES`), exposes `serverConfigSelectors.enableVoiceDictation`, and switches `Dictation` to `serverConfigSelectors.enableVoiceDictationEntry`, which enables when the runtime flag is true or, on non-business self-hosted deployments only, when `VOICE_DICTATION_MODE` is pinned to `oneshot`/`realtime` (business deployments keep the flag authoritative); adds `VOICE_DICTATION_MODE` (`auto`/`realtime`/`oneshot`) to server config, `GlobalServerConfig.voiceDictationMode`, and `serverConfigSelectors.voiceDictationMode`, an `OneshotDictationClient` (16 kHz PCM WAV capped at 60 s / 3 MB, posted inline to `asr.transcribe`), and `useDictation` probing realtime once in `auto` mode and degrading to one-shot on admission or WebSocket handshake/transport failures, including connection timeouts and disconnects, while keeping account and quota errors (`AUTH_FAILED`, billing, session limits) on the realtime error path.
- **Review integration**: Removes the leftover `useRealtimeDictation(editor)` call in `Dictation/index.tsx` so type-check passes. Moves the audio/video ability cases into `lobeAgent.mediaAbilities.test.ts` so `lobeAgent.test.ts` stays within the 1200-line limit.

### 🐛 fix(qq): bind heartbeat timers to their socket

- **Purpose**: Fix ghost heartbeat timers from closed QQ WebSocket connections triggering `Heartbeat ACK missed` and closing freshly reconnected sockets.
- **Upstream**: `QQGatewayConnection` schedules the initial jitter heartbeat via an untracked `setTimeout` and closes global `this.ws` on timeout without binding timers, ACK state, or open errors to the specific socket; the initial jitter ping also omits resetting `heartbeatAcked`.
- **Fork**: Tracks `heartbeatJitterTimer` and binds timers, ACK state, Identify/Resume, close cleanup, and open errors to each `WebSocket` instance, clearing stale timers immediately and resetting `heartbeatAcked = false` before the initial jitter ping.

### 🐛 fix(gateway): connect each bot once when startup races

- **Purpose**: Prevent concurrent `GatewayManager.start()` calls during boot from creating duplicate bot connections (which QQ rejects with `code=4903`).
- **Upstream**: `this.running = true` is set only after `await this.sync()`, allowing overlapping startup callers to connect every bot twice; `stop()` does not cancel an in-flight `sync()` and `startClient()` can continue after `stop()` with no stopping/lifecycle guard.
- **Fork**: Coalesces concurrent `start()` calls with `startPromise` (cleared in `finally`) and adds a `stopping` flag plus monotonic `lifecycle` counter: `stop()` sets `stopping`, clears `running`/`startPromise`, increments `lifecycle`, and immediately stops already-registered clients without waiting for an in-flight `startPromise` to finish connecting, relying on the `stopping`/`lifecycle` checks to cancel the in-flight startup; `sync`, `syncPlatform`, `startClient` and `startTracked` re-check the active lifecycle after awaits so a cancelled startup exits without leaving clients running or resetting `running`; `startClient()` still waits on an in-flight `startPromise` before starting a point-to-point client and refuses to start when the lifecycle changed.

### 🔐 feat(qq): add scoped access and owner binding

- **Purpose**: Align QQ bot access control with QQ's identity model via `/bind` owner verification, scoped DM/group/device policies, full group message ingestion, and clean socket teardown on config reload.
- **Upstream**: QQ uses generic access settings requiring manual openid entry and global `allowFrom`; `QQAdapter` handles only `@`-mentions, lacks `disconnect()`, and `BotMessageRouter.invalidateBot()` drops cache entries without shutting down old sockets; `AccessSection` hardcodes policy enums; `WakeRecords` takes a `source` object (`botWakeRecordsSource(botId)`) and `Body` disables records controls with the page's `disabled` flag.
- **Fork**: Adds Redis Lua rate-limited 15-minute `/bind` owner binding with polling UI; adds QQ-specific DM (`open`/`pairing`/`disabled`), group (`open`/`pairing`/`admins`, with legacy `disabled` still accepted at runtime), and device (`owner` default, `allowlist` reusing `allowFrom`, `group` following the group policy) policies plus group `/approve` pairing and schema-driven UI; auto-migrates stored legacy QQ `allowlist` DM/group policies to `pairing` on read/save (`normalizeQqAccessSettings`, preserving stored `disabled`); supports `GROUP_MESSAGE_CREATE`, mention detection, hex openid stripping, and 3-second-timeout bot name lookup; implements `QQAdapter.disconnect()` and calls `chatBot.shutdown()` on invalidation or overwrite.

### ✨ feat(bot): configure wake models and fall back from native decisions (#30)

- **Purpose**: Allow self-hosted deployments to configure bot wake engine/model/provider via environment variables and fall back to structured-output emulation when native decision endpoints fail.
- **Upstream**: Bot wake classifiers always use built-in defaults, and `ModelRuntime.decide()` throws immediately when native `decision` fails.
- **Fork**: Adds `BOT_WAKE_ENGINE`, `BOT_WAKE_MODEL`, and `BOT_WAKE_PROVIDER`; retries native `decide()` failure once via `emulateDecision` (stripping `:decision`) when the error is not a caller/cancel/timeout/auth/rate-limit/quota/moderation error, rethrowing the original error if fallback also fails; records `decisionMode` (`native` / `emulated`) in generation trace metadata.

### ✨ feat(local-system): name the device and its capacity in the prompt (#32)

- **Purpose**: Tell agents which local device and static hardware capacity they are operating on without injecting dynamic load metrics that would bust prompt caches.
- **Upstream**: `DeviceSystemInfo` reports OS, arch, shell, and directories; `systemRole.ts` omits hostname and hardware capacity.
- **Fork**: Collects static `cpuCount`, `cpuModel`, `memoryTotalBytes`, and `diskTotalBytes` once on CLI/desktop connect, injects `**Device:** {{hostname}}` and `**Hardware:** {{hardware}}` into `local-system`'s system prompt on the server, and provides safe fallbacks outside server rendering.

### 🐛 fix(task): snapshot heterogeneous runtime model instead of wrapper model (#122)

- **Purpose**: Prevent heterogeneous Agent Tasks from inheriting the Agent row's legacy wrapper `model` as a CLI `--model` override, which overrides `heterogeneousProvider` defaults and causes gateway 404s.
- **Upstream**: `getAgentSnapshotForTaskCreate` and `TaskRunnerService.runTask` backfill `task.config` from `agents.model` / `agents.provider`; heterogeneous Agents keep their executable selection in `agencyConfig.heterogeneousProvider`, so a legacy wrapper model is copied into the Task and dispatched to Codex/Pi.
- **Fork**: Adds `resolveAgentTaskModelSnapshot` in `@lobechat/types` and uses it from both Task creation and execution backfill: subscription/local heterogeneous Agents snapshot the resolved `heterogeneousProvider` model (defaulting to `default`) with the runtime provider, personal API Agents snapshot `apiConfig.model` with its bound provider, unavailable API bindings stay unset, and regular Agents keep their wrapper snapshot unchanged.

---

## 9. Global System Role

### ✨ feat(agent): add global system role prepend and append settings (#123)

- **Purpose**: Let users define one prepend and one append text block in `user_settings.general` (with a Settings UI entry) that wrap every conversational agent's resolved system role without a database migration.
- **Upstream**: `UserGeneralConfig` has no global system instruction fields, `resolveAgentConfig` only merges builtin runtime roles, reply-language instructions, page/task roles, and per-run instructions, and the conversation settings page has no global system role section.
- **Fork**: Adds optional `globalSystemRolePrepend` / `globalSystemRoleAppend` to `UserGeneralConfig` (no migration), a shared `composeSystemRoleWithGlobals` helper in `@lobechat/mecha` (trims blocks, treats blank as unset, returns the original role untouched when both are empty, joins non-empty parts with `\n\n` in Prepend → agent role → Append order, and keeps the reply-language instruction after Append while page/task roles remain part of the agent-role segment), carries the fields on `AgentConfigSnapshot` for both server and client resolvers (including page/task merged roles and builtin runtime roles, with group supervisor globals applied once to the final role), reads the same settings identity as the reply language in `resolveRunAgentConfig` so share visitors use their own instructions and isolated visitor snapshots never inherit the owner's, appends per-run `instructions` after the locale instruction, and passes the composed role through to heterogeneous CLI runs while preserving the explicit no-system-prompt contract for `bareRuntime` non-appending runtimes. Adds the `GlobalSystemRole` conversation settings section and `useGlobalSystemRole` autosave hook with two rich-text / Markdown source editor fields reading and writing the two fields through `setSettings` with debounced autosave plus blur flush, matching loading skeleton rows (without duplicate Chat Assist skeleton), settings-search anchors, and hand-written en-US / zh-CN `settingConversation.globalSystemRole.*` copy stating that regular, built-in, and heterogeneous CLI conversation agents are covered while background tasks such as memory and title generation are not.
- **Rebase note**: On upstream `3bd7029b50c` (next-message suggestion), `ChatAssistSectionSkeleton` also renders the conditional `nextMessageSuggestion` row; keep it alongside `GlobalSystemRoleSectionSkeleton` when resolving conflicts in `src/components/Skeleton/Settings/tabs/Conversation.tsx`.

## 11. Image Search Thumbnails and Gallery Guidance

## 13. Memory Writer Orphan Topic
