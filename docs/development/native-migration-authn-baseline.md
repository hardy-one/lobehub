# 认证与 ActorContext 基线盘点（冻结基线 5270b46b30a）

- 基线 commit：`5270b46b30a5f292569709f82eb5d4a1cdc14bda`（`next` / v2.3.9）
- 盘点分支：`refactor/native-platform-survey`
- 盘点范围：`packages/trpc/src`（tRPC lambda/mobile/tools/async 认证与中间件）、`apps/server/src/routeHandlers/middleware/auth`、`packages/openapi/src/middleware`（REST/MCP）、`apps/server/src/router-hono/device`（Managed Device）、`apps/server/src/services/bot` + `services/messenger` + `packages/chat-adapter-*` + `services/inboundWebhook`（外部 webhook）、`src/libs/oidc-provider`、`packages/env/src/auth.ts`
- 性质：只读盘点，未改动任何源码
- 对应 spec：`docs/development/native-backend-migration-spec.md` §5.1（五类认证主体与安全边界不变量）
- 说明：`internal/edge/authn` 在 5270b46b30a 尚未存在（Layer 1 目标准备落盘），本文记录的是当前 Node 实现的**入口、校验步骤、失败行为与上下文注入字段**，作为 Go 侧等价实现的基线。

## 1. 认证入口全景（先找入口，再分类）

| 传输面 | 入口函数 | 文件:行 | 支持的认证方式 |
| --- | --- | --- | --- |
| tRPC lambda / mobile / tools（`/trpc/*`） | `createLambdaContext(request)` | `packages/trpc/src/lambda/context.ts:226`；挂载 `apps/server/src/router-hono/trpc/lambda.ts:9`、`mobile.ts:9`、`tools.ts:9` | ① `X-API-Key` → ② OIDC `Oidc-Auth` → ③ Browser Session Cookie（Better Auth `auth.api.getSession`） |
| tRPC procedure 级 | `publicProcedure` / `authedProcedure` / `heteroAuthedProcedure` | `packages/trpc/src/lambda/index.ts:45-60` | `publicOidcAuth` + `apiKeyScopeGuard`；`oidcAuth` + `userAuth` + `apiKeyScopeGuard` + `llmRelayRequest`；`heteroOperationAuth` + `userAuth` |
| Hono `/api/agent/webapi` 等路由包装 | `checkAuth(handler)` | `apps/server/src/routeHandlers/middleware/auth/index.ts:64` | OIDC `Oidc-Auth` 优先，否则 Better Auth Session Cookie（不接受 API Key） |
| OpenAPI REST `/api/v1/*` 与 MCP `/mcp` | `userAuthMiddleware` | `packages/openapi/src/middleware/auth.ts:37`；挂载 `packages/openapi/src/app.ts:55`、路由 `/api/v1` 注册 `app.ts:169-170` | `Authorization: Bearer`，按格式分流：API Key 格式 → API Key；否则 OIDC JWT（含 client_credentials / scoped token 视开关） |
| OpenAPI 路由级 | `requireAuth` | `packages/openapi/src/middleware/auth.ts:214-221` | `userId` 为空 → HTTP 401 |
| 设备端点 `/api/device/managed/*` | 各 handler 解析 `Authorization: Bearer` | `apps/server/src/router-hono/device/index.ts:30-34`；`managedCredentialCommand.ts:14`、`managedInterruptRun.ts:24`、`managedRunCredentials.ts:14`、`managedWorktreeCleanups.ts:24` | Managed Device JWT（`validateManagedDeviceJWT`） |
| 异质 agent / goal / work 等 tRPC 过程 | `heteroOperationAuth` | `packages/trpc/src/lambda/middleware/heteroOperationAuth.ts:25`；`heteroAuthedProcedure` 使用点如 `routers/lambda/aiAgent/procedures.ts:65`、`goal/*`、`topic/operationReads.ts:35`、`vault.ts:61`、`work.ts:225` | `hetero-operation` JWT（或兼容旧 operation token / 用户 OIDC） |
| LLM Relay 回调 | `authorize(c)`（`llmRelayPayload` / `llmRelayChunks`） | `apps/server/src/router-hono/agent/handlers/llmRelay.ts:39-54`；路由 `agent/index.ts:92-95` | `x-llm-relay-lease` HMAC 租约令牌 |
| IM/Chat 平台 webhook | `/api/agent/webhooks/:platform[/:appId]` → `BotMessageRouter.handleWebhook` | `apps/server/src/router-hono/agent/index.ts:164-165`；`apps/server/src/router-hono/agent/handlers/platformWebhook.ts:18`；`services/bot/BotMessageRouter/index.ts:144-166` | 各平台适配器自行验签（见 §4.5） |
| Messenger（共享 bot）webhook | `/api/agent/messenger/webhooks/:platform` | `apps/server/src/router-hono/agent/index.ts:183-184`；`services/messenger/MessengerRouter/index.ts:110-150` | 平台 `webhookGate.preprocess`（见 §4.5） |
| Inbound Webhook（用户自配） | `receiveInboundWebhook` | `apps/server/src/services/inboundWebhook/receiver.ts:58-130`；验签 `verification.ts:5-26` | Standard Webhooks 签名（见 §4.5） |
| 内部 lambda → async tRPC | `createAsyncRouteContext` + `asyncAuth` | `packages/trpc/src/async/context.ts:29-67`；`asyncAuth.ts:12-55` | `Authorization: Bearer <internal JWT>` + `X-lobe-chat-auth`（KeyVaults 加密的 `{userId}`） |
| 设备侧内部队列路由 | `mcpQueueAuth` | `apps/server/src/router-hono/agent/middlewares/mcpQueueAuth.ts:10` | QStash 签名或 `validateInternalJWT` |

> `X-Workspace-Id` 请求头在 tRPC 中读取（`context.ts:258`），由 API Key 分支校验其与 key 绑定的 workspace 一致（`context.ts:296-316`）；OIDC/session 分支透传到 `ctx.workspaceId`，成员/角色权限由下游模型层校验。

---

## 2. 五类认证主体逐项事实

### 2.1 Browser Session Cookie（Web SPA 常规登录态）

**配置与 Cookie 名**

- Better Auth 实例：`src/auth.ts:4-7` → `defineConfig`（`src/libs/better-auth/define-config.ts:178`），`session: sessionOptions`（`define-config.ts:279`）。
- Cookie 前缀：`AUTH_COOKIE_PREFIX` 可选（`src/auth.ts:5`、`define-config.ts:342`）；未配置时使用 Better Auth 默认前缀 `better-auth`；HTTPS 下带 `__Secure-` 前缀。默认 session cookie 名为 `better-auth.session_token`（带前缀时为 `<prefix>.session_token`，安全场景为 `__Secure-<prefix>.session_token`）。
  - 说明：仓库不自行拼接该名称，具体值由 Better Auth 框架决定；`better-auth` 通过 pnpm 依赖安装，本盘点未展开其源码。`AUTH_COOKIE_PREFIX` 仅在 `src/auth.ts:5`、`define-config.ts:342` 与测试 `src/auth.test.ts:32-37` / `define-config.test.ts:418-421` 出现。
- Cookie 属性/会话策略：
  - `sessionOptions`：`cookieCache {enabled: true, maxAge: 120s}`、`deferSessionRefresh: true`、`storeSessionInDatabase: true`（`src/libs/better-auth/session-options.ts:9-33`）。
  - `advanced.crossSubDomainCookies`（配置了 `cookieDomain` 时）与旧 host-only cookie 清理（`define-config.ts:337-341`；`host-only-cookies.ts:45-70`）。
  - 可选 Redis secondary storage：key 前缀 `better-auth:`（`src/libs/better-auth/utils/config.ts:118-135`）。
- 另有一个独立 cookie：`mp_token`（market access token），在 tRPC context 读取（`packages/trpc/src/lambda/context.ts:250-253`）并放入 `marketAccessToken`。

**校验入口与步骤**

1. tRPC fallback 路径：`createLambdaContext` 在 OIDC 未启用或 OIDC 校验失败后调用 `auth.api.getSession({ headers: request.headers })`（`packages/trpc/src/lambda/context.ts:436-449`）；`session?.user?.id` 存在则 `userId = session.user.id`（`:443-445`）。
2. Hono routeHandlers：`checkAuth` 在无 `Oidc-Auth` 时调用 `auth.api.getSession`（`apps/server/src/routeHandlers/middleware/auth/index.ts:116-127`），无 session 时抛 `Unauthorized`（`:122-124`）。
3. OpenAPI 面**不接受** Cookie session，仅认 `Authorization: Bearer`（`packages/openapi/src/middleware/auth.ts:50-178`）。

**失败行为**

- tRPC：`session` 为空 `userId` 为 `undefined`/`null`；`authedProcedure` 的 `userAuth` 抛 `TRPCError UNAUTHORIZED`（`packages/trpc/src/middleware/userAuth.ts:9-11`）；`publicProcedure` 仍可匿名访问。
- RouteHandlers：`createErrorResponse(ChatErrorType.Unauthorized)`（`apps/server/src/routeHandlers/middleware/auth/index.ts:149-154`）。

**写入上下文字段（成功时）**

- `userId`、`clientIp`、`clientGeo`、`clientMetadata`、`clientMetadata.type`、`userAgent`、`workspaceId`（来自 `X-Workspace-Id`）、`marketAccessToken`、`llmRelay`、`workTypeOptIn`、`traceContext`、`resHeaders`（`context.ts:196-216`, `:265-274`）。

---

### 2.2 OIDC Bearer JWT（Desktop / CLI / 浏览器扩展）

**Header 名**

- tRPC / routeHandlers：`Oidc-Auth`（`packages/env/src/auth.ts:369` `LOBE_CHAT_OIDC_AUTH_HEADER = 'Oidc-Auth'`）。
- OpenAPI：`Authorization: Bearer <OIDC JWT>`（`packages/openapi/src/middleware/auth.ts:51-52, 126-138`）。
- 启用开关：`ENABLE_OIDC`，由 `JWKS_KEY` 是否存在推导（`packages/env/src/auth.ts:350`）；tRPC 分支判断 `authEnv.ENABLE_OIDC`（`context.ts:368`）。

**tRPC 校验入口与步骤**

1. `packages/trpc/src/lambda/context.ts:367-434`：
   - 读取 `request.headers.get(LOBE_CHAT_OIDC_AUTH_HEADER)`（`:370`）；缺失则 `authFailure='no_token'`（`:372`），继续走 Better Auth。
   - `validateOIDCJWT(oidcAuthToken)`（`:378`）→ `src/libs/oidc-provider/jwt.ts:196-317`：
     - 从 `JWKS_KEY` 取 RSA 公钥（`jwt.ts:109-141`），`verifyJwt` 只用 `algorithms: ['RS256']`；有 `kid` 走本地 JWK Set，无 `kid` 兼容轮换逐个公钥校验（`jwt.ts:149-171`）。
     - 拒绝 `purpose === 'mcp-device-callback'`（`:211-215`）。
     - `client_credentials` 处理：无 owner 的 client token 拒绝（`:222-229`）；依赖 `allowClientCredentials` 选项（`:230-235`，仅 OpenAPI 传入）。
     - scoped OAuth token 只有在 `allowScopedTokens` 时才接受（`:237-250`，仅 OpenAPI 传入）。
     - `sub` 缺失拒绝（`:252-260`）；acceptance review token 拒绝（`:262-268`）；`aud` 资源检查（`:270-275`）；设备网关 purpose（`device-exec`/`managed-device`/`tunnel-access`/`workspace-device-connect`）拒绝（`jwt.ts:36-42, 277-282`）。
     - 返回 `{ clientId, payload, tokenData, userId }`（`:284-301`）。
   - 若 `purpose === 'hetero-operation'`，额外提取 `capabilities / iss / model / operation_id / provider_id / workspace_id` 到 `oidcAuth`（`context.ts:380-390`）。
   - `assertOIDCUserActive(db, userId)`（`context.ts:398-399` → `src/libs/oidc-provider/access-control.ts:67-77`）：用户不存在或 `banned` 且未过 `banExpires` → 抛 `OIDCUserInactiveError`。
   - 成功立即返回上下文，`userId`、`oidcAuth`、`oidcClientId`（`context.ts:402-413`）。
2. 失败分支：
   - `OIDCUserInactiveError` → 直接返回 `userId: null` + `authFailure: 'user_inactive'`，**不回退** Better Auth（`context.ts:416-425`），响应头 `X-Auth-Failure: user_inactive`（`authFailure.ts:29-31`, `context.ts:191-193`）。
   - 其他 OIDC 失败 → 记录 `authFailure = describeOIDCAuthFailure(error)`（`authFailure.ts:18-27`，映射 `jwt_signature`/`jwt_malformed`/`jwt_claims`/`jwt_expired`/`jwks_error`/`jwt_no_sub`/`jwt_invalid`），**继续尝试 Better Auth session**（`context.ts:427-455`）。
   - 若最终仍无 `userId`，`X-Auth-Failure` 响应头携带失败原因（`context.ts:191-193`）。
3. 过程级中间件 `packages/trpc/src/lambda/middleware/oidcAuth.ts:77-119`：`ctx.oidcAuth` 存在时按 `purpose` 分支；普通用户 OIDC 直接 `next({ctx:{oidcAuth, userId: sub}})`（`:113-115`）；`hetero-operation` 分支见 §2.4。`publicOidcAuth`（`:138-170`）对公开过程做同样的 operation token 隔离。
4. RouteHandlers：`checkAuth` 同样先读 `Oidc-Auth`（`apps/server/src/routeHandlers/middleware/auth/index.ts:91`），`validateOIDCJWT`（`:93`），`assertOIDCUserActive`（`:95`）；若为 `hetero-operation` 且含 `caller:act`，调用 `authorizeHeteroCallerToken` 重新校验 run 仍存活（`:98-115`）。
5. OpenAPI：`userAuthMiddleware` 中非 API Key 格式的 Bearer token 进入 OIDC 分支（`packages/openapi/src/middleware/auth.ts:126-178`）：
   - `validateOIDCJWT(bearerToken, { allowClientCredentials: getOpenPlatformFlags().clientCredentials, allowScopedTokens: true, pathname })`（`:134-138`）。
   - 明确拒绝 `hetero-operation` token（`:139-141`）。
   - `assertOIDCUserActive`（`:142-143`）。
   - `clientCredentials` 令牌重新查 client owner，确认用户/workspace 归属仍有效（`:145-160`）。
   - 产出 `oauthScopes = oauthTokenApiScopes(...)`（`:165-169`），`apiKeyScopes` 在 `:197` 设置（OIDC scoped token 也按 scopes 收窄）。

**失败行为**

- tRPC：`Oidc-Auth` 无效 → 可能回退 session；仍无身份则 `UNAUTHORIZED`（`userAuth.ts:9-11`）；`user_inactive` 明确不回退。
- OpenAPI：OIDC 校验失败仅记录日志，`userId` 保持 `null`（`auth.ts:172-174`），后续 `requireAuth` 401。
- RouteHandlers：401/500 错误响应（`auth/index.ts:147-173`）。

**写入上下文字段**

- `oidcAuth`（包含 `payload`、spread 的 tokenData、`sub`、以及 `hetero-operation` 的 `capabilities/operation_id/workspace_id/model/provider_id/iss`）、`oidcClientId`、`userId`（`context.ts:391-396, 402-413`）；OpenAPI 额外 `authType`（`oidc` / `oauth_client`）、`authData`、`apiKeyScopes`（由 OAuth scope 收窄）。

---

### 2.3 Scoped API Key（`X-API-Key`）

**Header / 格式**

- tRPC：`X-API-Key`（`packages/trpc/src/lambda/context.ts:34` `LOBE_CHAT_API_KEY_HEADER = 'X-API-Key'`；读取 `:276`）。
- OpenAPI：`Authorization: Bearer <key>`，先通过格式判断分流（`packages/openapi/src/middleware/auth.ts:50-73`）。
- 格式：`API_KEY_PREFIX + 小写字母数字后缀`（新 key 后缀长度 ≥32；兼容旧 16 位，`packages/utils/src/apiKey.ts:23-26, 106-114`）；`API_KEY_PREFIX` 来自 business-const 可配置常量（`apiKey.ts:11-12`）。
- 过期：`expiresAt` 为空视为不过期；否则 `new Date() > expiresAt` 即过期（`packages/utils/src/apiKey.ts:82-85`）。

**tRPC 校验入口与步骤**

1. 读取并 `trim()` `X-API-Key`（`context.ts:276`）。
2. `validateApiKey(apiKey)`（`context.ts:42-80`）：
   - 格式校验（`:43`）。
   - DB 按 key 查记录 `ApiKeyModel.findByKey`（`:47`）。
   - 记录不存在 / `enabled=false` / 已过期 → `null`（`:49-51`）。
   - **Agent Inbox 专用 key 在 tRPC 一律拒绝**：`resolveAgentInboxAgentId(apiKeyRecord.scopes)` 非空即 `null`（`:53`；scope 前缀 `agent-inbox:`，`packages/const/src/apiKeyScope.ts:287-296`）。
   - 异步更新 `last_used_at`（`void userApiKeyModel.updateLastUsed(...)`，`:60-63`）。
   - 返回 `{ scopes: scopes ?? null, userId, workspaceId }`（`:69-73`）。
3. workspace 绑定：
   - 个人 key 携带 `X-Workspace-Id` → 拒绝（`context.ts:296-305`）。
   - workspace key 与 `X-Workspace-Id` 不一致 → 拒绝（`:307-316`）。
   - workspace key 额外校验：签发者仍是活跃成员（`hasActiveWorkspaceMembership`，`:322-338`）且 workspace 仍有 API Key 权益（`canUseWorkspaceApiKeys`，`:340-350`）。
4. 成功返回 `apiKeyScopes`、`userId`、`workspaceId`（`:354-360`）。
5. 过程级 scopes 守卫 `apiKeyScopeGuard`（`packages/trpc/src/lambda/middleware/apiKeyScope.ts:29-62`）：
   - `ctx.apiKeyScopes === undefined`（session/OIDC）→ 放行（`:33`）。
   - `isFullAccessApiKey(scopes)`（`NULL` 或包含 `*`）→ 放行（`:33`；`apiKeyScope.ts:322-323`）。
   - 否则 `requiredApiKeyScopeForTrpc(path, type)`（`packages/const/src/apiKeyScope.ts:862-887`）判定：先查 `TRPC_BLOCKED_PATH_PREFIXES`（`:830-860`），再查 `TRPC_NAMESPACE_API_KEY_RULES`（`:416-674`，未知 namespace fail-closed），`TRPC_PROCEDURE_SCOPE_GRANTS`（`:784-828`）与 `TRPC_PROCEDURE_EXTRA_SCOPES`（`:676-782`）叠加所需 scope；`open` 放行，`blocked` 403，缺 scope 403。
   - `hasApiKeyScope` 语义：`x:write` 隐含 `x:read`；显式 scope（`API_KEY_EXPLICIT_SCOPES = ['device:operate']`）只认显式列出，full access 不隐含（`apiKeyScope.ts:258, 326-343`）。
   - 受限 key 永远拿不到 `api_key:*` / `rbac:*` / 记账管理类（`API_KEY_SCOPES` 注释 `apiKeyScope.ts:26-30`）。

**Agent Inbox scope 硬规则（实际实现与 spec 有出入）**

- 规则存在且确实“仅限 inbox”：
  - tRPC：`validateApiKey` 见到 `agent-inbox:*` scope 直接 `null`（`context.ts:53`），即常规 RPC 全部拒绝。
  - OpenAPI：`userAuthMiddleware` 中 `resolveAgentInboxAgentId(scopes)` 非空且路径不在 inbox 允许集合 → 记 `misusedInboxKey`，不认证（`packages/openapi/src/middleware/auth.ts:87-93`）。
- **路径范围**：代码允许的是 `/api/v1/agent/inbox`（`AGENT_INBOX_PATH`，`auth.ts:22`）及其子路径，外加 `/mcp`（`MCP_PATH`，`:24-31`）。**不是 spec §5.1 写的 `/api/v1/inbox/*`**。路由注册在 `packages/openapi/src/routes/index.ts:65`（`'agent/inbox'`，实际 URL 前缀 `/api/v1`）。
- Inbox scope 名称：`agent-inbox:<agentId>`（`packages/const/src/apiKeyScope.ts:287-296`），该 scope 不在 `API_KEY_SCOPES` 中，`isValidApiKeyScope` 拒绝，只能由 `agent.createInboxKey` 铸造（同注释 `:283-286`）。
- 失败行为：tRPC 中 invalid/misused API key → **不回退** OIDC/session，直接返回 `userId: null`（`context.ts:282-289`），随后 401；OpenAPI 中 same → `userId=null`，`requireAuth` 401（`auth.ts:214-221`）。
- `last_used_at`：tRPC `context.ts:60-63`；OpenAPI `auth.ts:112-114`，均异步 fire-and-forget。
- 可见性补充：API Key 认证不会设置 `actingAgentId` 或 `spendOrigin`（`context.ts` API Key 分支只传 `apiKeyScopes/traceContext/userId/workspaceId`，`:354-360`）。

---

### 2.4 内部能力令牌（Internal Tokens）

本类在代码中由**多种不同令牌**组成，不是单一 JWT 类型；spec 把它们合并为一类，实施 Go `internal/edge/authn` 时需分别建校验器。

#### 2.4.1 `hetero-operation` JWT（细粒度 `capabilities` 白名单）

- 签发：`signHeteroOperationJWT`（`packages/trpc/src/utils/internalJwt.ts:218-253`）：
  - 头部 `alg: RS256, kid`；claims：`iss='urn:lobehub:internal'`、`aud='urn:lobehub:hetero-operation'`、`purpose='hetero-operation'`、`sub=userId`、`jti`、`iat`、`exp`（默认 `4h`，可传 `expiresIn`）、`operation_id`、`capabilities[]`，可选 `device_id` / `workspace_id` / `model` / `provider_id`。
  - 签名密钥：`JWKS_KEY` 中第一把 RS256 RSA 私钥（`internalJwt.ts:129-136`）。
- capabilities 取值：`acceptance:evidence | agent:notify | caller:act | channel:message | channel:owner | channel:read | goal:manage | hetero:finish | hetero:ingest | hetero:intervention:read | model:invoke | model:relay | tools:exec | vault:request | work:write`（`internalJwt.ts:45-70`）。
  - 注意：`validateHeteroOperationClaims` 的允许列表（`:278-294`）**遗漏了 `channel:owner`**（类型里有，校验列表没有），这是一个既有实现细节，迁移时需确认是否保留。
- 校验：
  1. tRPC `createLambdaContext` 通过 `validateOIDCJWT` 做 RS256 签名与 `exp` 校验，再按 `purpose` 提取上述 claims（`context.ts:378-390`）。
  2. `validateHeteroOperationClaims` 校验 `iss`、`aud`、`purpose`、`sub/operation_id/jti/iat/exp` 类型与 `capabilities` 合法（`internalJwt.ts:264-305`）。
  3. `oidcAuth` 中间件按 `purpose === 'hetero-operation'` 分流（`oidcAuth.ts:89-111`）：
     - 非 `caller:act` 或命中操作专属路由：`authorizeHeteroOperationEvidence`（`heteroOperationEvidence.ts:95-143`）：
       - 路由必须在 `HETERO_OPERATION_ROUTE_CAPABILITIES`（`:43-59`：`agentNotify.notify`、`file.checkFileHash`、`file.createFile`、`upload.abortS3Upload`、`upload.createS3PreSignedUrl`、`user.getUserState`、`verify.disputeCheck`、`verify.getRun`、`verify.getVerifyState`、`verify.listResults`、`verify.submitCheckEvidence`、`verify.uploadEvidence`）。
       - token 的 `capabilities` 必须包含路由所需能力之一（`:104-106`）。
       - token 绑定的 `workspace_id` 与 `X-Workspace-Id` 不一致 → 拒绝（`:107-110`）。
       - `resolveActiveHeteroOperationPrincipal` 重新确认 run 仍存活、principal 仍被授权（`:124-129`），返回 `heteroOperationCapabilities`、`heteroOperationScope`、`userId`、`workspaceId`（`:130-135`）。
     - `caller:act` 且不留在操作路由：`authorizeHeteroCallerToken` 确认 run 存活，并以 `HETERO_CALLER_SCOPES`（`apiKeyScope.ts:224-240`）限制其能力，作用等同于受限 API Key（`oidcAuth.ts:107-110`）。
     - 其它 operation token 一律拒绝（`heteroOperationEvidence.ts:101-106, 84-85`）。
  4. `publicOidcAuth` 对公开过程做同样隔离；无法留在操作路由且无 `caller:act` 时按未登录处理（`oidcAuth.ts:138-170`）。
  5. `heteroAuthedProcedure`（`heteroOperationAuth.ts:25-55`）接受三类：op-bound token、旧式仅 `purpose/sub` 的 legacy token、普通用户 OIDC token（复用会话的 desktop 远程 run）；校验失败返回 `UNAUTHORIZED`。`heteroAuthKind` 写入 ctx：`operation` | `legacy-operation` | `user`（`:47-54`）。
  6. routeHandlers：`checkAuth` 对含 `caller:act` 的 operation token 额外执行 `authorizeHeteroCallerToken`（`auth/index.ts:98-115`）。
- 失败行为：无/无效/过期 → `UNAUTHORIZED`；能力或 workspace 不匹配 → `UNAUTHORIZED` / `FORBIDDEN` / `CONFLICT`（`heteroOperationEvidence.ts:138-142`）；`caller:act` 校验失败按 401/403 映射（`oidcAuth.ts:39-44`）。
- 注入字段：`heteroOperationCapabilities`、`heteroOperationScope`、`heteroOperation`（claims）、`heteroAuthKind`、`apiKeyScopes`（caller 分支）、`userId`、`workspaceId`。

#### 2.4.2 MCP 回调令牌（`mcp-device-callback`）

- 签发：`signMcpDeviceGrant(grant, deadline)`（`internalJwt.ts:554-568`）：RS256，`iss=urn:lobehub:internal`、`aud=urn:lobehub:mcp-device-callback`、`purpose='mcp-device-callback'`、`sub=grant.userId`、`jti`、`exp=min(deadline, now+15min)`，`grant` 含 `apiName/assistantMessageId/deviceId/identifier/operationId/toolCallId/toolMessageId?/userId/workspaceId`。
- 校验：`validateMcpDeviceGrant(token)`（`internalJwt.ts:570-608`）：校验 RS256 签名、`iss`、`aud`、`purpose`、`grant` 必填字符串字段、`sub === grant.userId`、`deadline` 有限且未过期、可选 `toolMessageId` 类型；返回 `grant`。
- 使用入口：作为 tRPC 输入 `delegation` 传入 MCP elicitation 相关过程；`resolveMcpProducerUser`（`apps/server/src/services/mcp/elicitation/deviceGrant.ts:9-52`）校验：
  - `workspaceId` 必须存在且等于 grant.workspaceId（`:18-20`）；
  - `deadline` 不得大于 grant.deadline（`:21`）；
  - `identity` 的 `operationId/assistantMessageId/toolCallId/toolMessageId/identifier/apiName` 与 grant 逐字段相等（`:22-31`）；
  - 发起人与 grant.userId 仍为 workspace 活跃成员（`:34-38`）；
  - 设备仍归属当前用户/可见（`:39-50`）。
  - 调用点：`apps/server/src/routers/lambda/mcpElicitation.ts:138, 179, 291`。
- 注意：`validateOIDCJWT` 明确拒绝 `purpose='mcp-device-callback'` 作为用户登录（`jwt.ts:211-215`），所以该令牌不会走用户认证面。
- 失败行为：`resolveMcpProducerUser` 抛 `Invalid MCP device callback authorization`（`:33`）或 membership/device 相关错误（`:38, :50`）；tRPC 层过程失败。
- 注入字段：不写 ActorContext（作为过程输入 `delegation` 消费），仅返回 producer `userId` 供调用方使用。

#### 2.4.3 Managed Device 令牌

- 签发：`signManagedDeviceToken({deviceId, expiresIn, sub, workspaceId?})`（`internalJwt.ts:356-379`）：RS256，claims `purpose=MANAGED_DEVICE_JWT_PURPOSE`、`device_id`、可选 `workspace_id`；`sub` 为归属用户或 workspace。**TTL 由调用方给**（`expiresIn`，秒），代码注释要求短时（`:338-344` 提到 4h 对齐）。
- 校验：`validateManagedDeviceJWT(token)`（`internalJwt.ts:423-450`）：RS256 + 必填 `exp/sub/purpose/device_id`；`purpose` 必须为 managed-device；`device_id` 非空 ≤64；`sub` 非空；若带 `workspace_id` 必须等于 `sub`（即 workspace 设备 `sub=workspaceId`）；返回 `{deviceId, expiresAt, sub, workspaceId}`。
- 使用入口：
  - `POST /api/device/managed/token`：设备用 `{deviceId, secret}` 换短时 device-gateway token（`apps/server/src/router-hono/device/handlers/managedDeviceToken.ts:22-51`；`packages/business-server/src/managedDevice.ts:112-115` 的开源默认实现返回 `unavailable`，由部署覆盖）。
  - 其余 handler 以 `Authorization: Bearer` 校验（`managedCredentialCommand.ts:13-15`、`managedInterruptRun.ts:23-25`、`managedRunCredentials.ts:13-15`、`managedWorktreeCleanups.ts:23-25`），失败 401。
  - 设备网关连接鉴权（`apps/server/src/services/deviceGateway`）同样按 `purpose` 区分；`validateOIDCJWT` 拒绝设备 purpose 当作用户登录（`jwt.ts:36-42, 277-282`）。
  - 附加的一次性 credential 票据（Redis，非 JWT）：`managedCredentialCommand` / `managedCredentialRun`，TTL 60s，`SET NX PX` 签发、`GETDEL` 原子消费，并核对 `deviceId/workspaceId/(workspaceId ?? userId)===sub`（`apps/server/src/services/redis/managedDeviceTicket.ts:43-75`）。
- 失败行为：401 `Unauthorized`（handler 层）；票据无效/过期/身份不匹配 → `null` → 403 `Command unavailable`（`managedCredentialCommand.ts:22-25`）。
- 注入字段：设备 handler 内为局部 `principal: ManagedDevicePrincipal`（`deviceId/expiresAt/sub/workspaceId`），不写 tRPC `AuthContext`。

#### 2.4.4 LLM Relay 单次租约令牌

- **不是 JWT**：格式为 `<base64url(JSON claims)>.<base64url(HMAC-SHA256(KEY_VAULTS_SECRET, "llm-relay-lease:" + body))>`。
- claims：`{ callId, exp, userId }`（`apps/server/src/modules/AgentRuntime/llmRelay/protocol.ts:97-105`）。
- 签发：`signLlmRelayLease(claims)`（`:127-130`）；TTL 在 `RelayModelRuntime.start` 中设为 `dispatchedAt + deadlines.totalMs + LLM_RELAY_KEY_GRACE_MS`（`RelayModelRuntime.ts:162, 230-232`）。
- Header：`x-llm-relay-lease`（`packages/agent-gateway-client/src/protocol.ts:31`）。
- 校验：`verifyLlmRelayLease(token, callId, now)`（`protocol.ts:132-152`）：切分 body/signature；用 active `KEY_VAULTS_SECRET` 与可选 `KEY_VAULTS_FALLBACK_SECRET` 做 HMAC 并 `timingSafeEqual`；`claims.callId === callId`、`userId` 字符串、`exp` 未过期。
- Handler 校验：`authorize(c)`（`router-hono/agent/handlers/llmRelay.ts:39-54`）：缺 callId 400；租约无效/过期 401；Redis 不可用 503；`llm_relay:open:{callId}` 不存在 410；owner 与 `claims.userId` 不一致 403。
- 路由：`GET /api/agent/llm-relay/:callId/payload`、`POST /api/agent/llm-relay/:callId/chunks`（`router-hono/agent/index.ts:92-95`）。
- 失败行为：401/403/410/503（见上）。
- 相关请求头（浏览器侧，不是租约）：`x-lobe-llm-relay-channel`、`x-lobe-client-id`（`packages/agent-gateway-client/src/protocol.ts:45, 48`），在 `createLambdaContext` 读入 `llmRelay`（`context.ts:269`），并通过 `isOwnLlmRelayChannelId(request.channel, userId)` 校验归属（`requestScope.ts:90-99`）。

#### 2.4.5 内部 lambda → async JWT（补充）

- `signInternalJWT`（`internalJwt.ts:175-183`）：RS256，`purpose='lobe-internal-call'`，TTL `INTERNAL_JWT_EXPIRATION`（默认配置见 `packages/env/src/auth.ts:250-254`）。
- 校验：`validateInternalJWT`（`internalJwt.ts:500-523`）：RS256 校验后要求 `payload.purpose === 'lobe-internal-call'`。
- 调用链：`apps/server/src/routers/async/caller.ts:19` 把 `X-lobe-chat-auth`（`LOBE_CHAT_AUTH_HEADER='X-lobe-chat-auth'`，`packages/env/src/auth.ts:368`）设为 KeyVaults 加密的 `{userId}`；`createAsyncRouteContext` 要求 `Authorization` 与 `X-lobe-chat-auth` 同时存在，解密后者得 `userId`（`packages/trpc/src/async/context.ts:29-67`）；`asyncAuth` 校验 internal JWT、要求 `userId`、并在 DB 查用户存在（`asyncAuth.ts:12-55`）。
- 失败行为：缺头抛错；JWT 无效 `UNAUTHORIZED`（`:20, :27`）；用户不存在 `UNAUTHORIZED`（`:42`）。

---

### 2.5 外部 Webhook 签名

#### 2.5.1 IM 平台签名

入口统一为 `POST /api/agent/webhooks/:platform[/:appId]`（`apps/server/src/router-hono/agent/index.ts:164-165`）→ `platformWebhook`（`agent/handlers/platformWebhook.ts:18-35`）→ `BotMessageRouter.handleWebhook`（`services/bot/BotMessageRouter/index.ts:144-166`）→ `chatBot.webhooks[platform]`（`:159-162`）；以及共享 Messenger：`POST /api/agent/messenger/webhooks/:platform`（`agent/index.ts:183-184`）→ `MessengerRouter.getWebhookHandler`（`services/messenger/MessengerRouter/index.ts:110-150`），先执行 `definition.webhookGate.preprocess`（`:127-139`）。

| 平台 | 入口/校验实现 | 签名头 / 算法 | 时间窗 | 失败行为 |
| --- | --- | --- | --- | --- |
| Slack（Messenger） | `apps/server/src/services/messenger/platforms/slack/webhook.ts:92-126`；`messenger/oauth/slackOAuth.ts:183-204` | `x-slack-request-timestamp` + `x-slack-signature`；`v0=hex(HMAC-SHA256(signingSecret, "v0:{ts}:{rawBody}"))`，`timingSafeEqual` | 默认 300s（`slackOAuth.ts:12, 189-191`） | 404 未配置；401 `missing signature` / `invalid signature`（`webhook.ts:95-114`） |
| Slack（Bot SDK 路径） | `services/bot/platforms/slack/client.ts:250-254`（webhook 模式）、`:460-464`（socket 模式）把 `signingSecret` 交给 `@chat-adapter/slack` `createSlackAdapter` 校验 | 由 `@chat-adapter/slack` 实现（依赖 `chat ~4.38.0`）；`gateway.ts:303-307` 是出站合成签名 | — | 401（外部适配器） |
| Discord | `services/bot/platforms/discord/client.ts:260-263` 向 `@chat-adapter/discord` 传 `publicKey`；`discord/const.ts:15`（64 hex 公钥格式） | Discord 交互 Ed25519（`X-Signature-Ed25519` / `X-Signature-Timestamp`），由外部适配器校验 | — | 401（外部适配器）；BotMessageRouter 对 401 触发 webhook 重注册冷却（`:163-166`） |
| Feishu / Lark | `packages/chat-adapter-feishu/src/adapter.ts:379-418`；`crypto.ts:7-56`；配置 `webhookToken` 在 `adapter.ts:348` | 可选 AES-256-CBC 解密 `body.encrypt`（`encryptKey`）；随后校验 `body.header?.token ?? body.token` 与 `resolveLarkWebhookToken`（配置的 verificationToken，否则 `HMAC-SHA256(appSecret, "lobehub:feishu-webhook")` hex），`safeEqual` 常量时间 | 无显式时间窗 | 401：`Encrypted event but no encrypt key configured` / `Decryption failed` / `Invalid verification token`（`:391-410`） |
| DingTalk | `packages/chat-adapter-dingtalk/src/adapter.ts:90-101`；`crypto.ts:20-34`；另 `bot/platforms/dingtalk/sessionWebhook.ts:45` | `timestamp` + `sign` 头；`Base64(HMAC-SHA256(clientSecret, timestamp + "\n" + clientSecret))`，`timingSafeEqual` | ±1h（`crypto.ts:4, 27-28`） | 401 `Invalid signature`（`adapter.ts:100`） |
| WeCom | `packages/chat-adapter-wecom/src/adapter.ts:111-123`；`crypto.ts:10-31` | 网关转发帧：`x-lobehub-wecom-signature` + `x-lobehub-wecom-timestamp`；`hex(HMAC-SHA256(secret, "{timestamp}.{body}"))`，`timingSafeEqual` | ±5min（`crypto.ts:12, 26-27`） | 401 `Invalid signature`（`adapter.ts:122`） |
| Telegram | `services/bot/platforms/telegram/client.ts:231-240` 配置 `secretToken`；`helpers.ts:47-74`（缺省时从 botToken 派生 `base64url(HMAC-SHA256(serverKey, botToken))` 并 `setWebhook` 的 `secret_token`）；测试引用头 `x-telegram-bot-api-secret-token`（`BotMessageRouter/index.test.ts:300`） | Telegram 标准 `X-Telegram-Bot-Api-Secret-Token`；验证由 `@chat-adapter/telegram`（`chat-adapter-telegram`）执行，本平台强制开启不接受未验签 | — | 401；并触发 `reconcileWebhook` 重新注册（`BotMessageRouter/index.ts:163-202`） |
| LINE | `packages/chat-adapter-line/src/adapter.ts:228-241`；`api.ts:125-150` | `X-Line-Signature` = base64(HMAC-SHA256(channelSecret, rawBody))，`timingSafeEqual` | 无显式时间窗 | 401 `Invalid signature`（`adapter.ts:237`） |
| QQ | `packages/chat-adapter-qq/src/adapter.ts:158-160`；`crypto.ts:24-36` | `X-Signature-Timestamp` + `X-Signature-Ed25519`（128 hex）；Ed25519 校验 `timestamp + body` | 无显式时间窗 | 401 `Invalid signature`（`adapter.ts:159`） |
| 自定义 Webhook Bot | `services/bot/platforms/webhook/adapter.ts:156-169`；`signature.ts:20-48`；`protocol.ts:22-27` | `X-LobeHub-Signature: v1=hex(HMAC-SHA256(secret, "{timestamp}.{rawBody}"))`（头名 `X-LobeHub-Signature`），`X-LobeHub-Timestamp`；支持空格/逗号分隔多签名轮换，常量时间 | `BOT_WEBHOOK_TOLERANCE_SECONDS`（`protocol.ts`） | 401 `missing_signature` / `stale_timestamp` / `invalid_signature`（`adapter.ts:165-171`） |
| WeChat（Messenger，网关转发） | `services/messenger/platforms/wechat/webhook.ts:14-28` | `Authorization: Bearer <MESSAGE_GATEWAY_SERVICE_TOKEN>` 字符串精确比较（`gatewayEnv`） | — | 503 未配置；401 `unauthorized`（`:17-25`） |
| Linq | `services/messenger/platforms/linq/webhook.ts:50-69`；`@lobechat/agent-address-linq` `verifyLinqWebhookRequest` + `LinqWebhookDeduplicator` | Standard Webhooks（账户级 webhook secret）+ Redis `SET NX EX` 重放去重（`:25-43`） | Standard Webhooks 自带时间窗 | 未配置 503；`verified.response`（验签/重放失败） |

> Slack/Discord/Telegram 的 Bot SDK 适配器来自外部 npm 包（`@chat-adapter/slack`、`@chat-adapter/discord`、`@chat-adapter/telegram`，`package.json:391` 及 platforms 包依赖 `chat ~4.38.0`），仓库内只配置凭据并暴露 webhook 路由；本盘点未展开 `node_modules` 源码（工作树未安装依赖），表中已标注本地配置/路由行号与验证归属。

#### 2.5.2 Inbound Webhook HMAC

- 入口：`receiveInboundWebhook`（`apps/server/src/services/inboundWebhook/receiver.ts:58-130`）。
- 校验顺序：
  1. `id` 必须为 UUID，否则 410（`:69-70`）。
  2. body 超过 256 KiB → 413（`:71-72`, `INBOUND_WEBHOOK_MAX_BODY_BYTES` `:16`）。
  3. 查 webhook 行并解密 secret（`InboundWebhookModel.findForDelivery`，`:76-79`）；不存在/kind 不存在 → 410（`:80-81`）。
  4. `kind.verify({request, row, secret})`（`:83`）：
     - 通用实现 `services/inboundWebhook/verification.ts:5-26`：仅接受 `verification.scheme === 'standard_webhooks'` 且有 secret；使用 `standardwebhooks` `Webhook(secret).verify(body, {'webhook-id','webhook-signature','webhook-timestamp'}, {jsonParse:false})`，对**原始字节**校验，框架自带时间窗；失败返回 `false`。
     - 失败 → 401 `{error:'Invalid signature'}`（`receiver.ts:77`）。
  5. 验签通过后才计投递限流（Redis `inboundWebhook.countDelivery`，`:80-86`，429 带 `Retry-After: 60`）。
  6. 去重幂等：信号表 `(source, external_id)` 唯一约束仲裁；`existing` 存在则直接确认（`:92-96`），注释明确“Redis claim 不是持久化证据，不能据此 ACK”（`:97-98`）。`externalId = ${row.id}:${event.eventId}`（`:90`）。
  7. 持久化/调度失败 → 503 `Delivery temporarily unavailable`（`:127-129`）。
- 失败行为：如上 401/410/413/429/503。

---

## 3. ActorContext 注入字段总表

> 当前代码类型名为 `AuthContext`（`packages/trpc/src/lambda/context.ts:82-151`），Go 侧对应 `ActorContext`。下表按“字段 → 由谁注入 → 来源”列出。

| 字段 | 注入位置 | 来源（服务端证据） | 客户端可直接控制？ |
| --- | --- | --- | --- |
| `userId` | `createContextInner`（`context.ts:209`）；各认证分支 | API Key DB 行 / OIDC `sub` / Better Auth `session.user.id`；开发模式 `MOCK_DEV_USER_ID`（仅 `NODE_ENV=development` 且 debug header 或 env，`:232-241`） | 否（需持有有效凭据） |
| `workspaceId` | `context.ts:216` | `X-Workspace-Id` 头（`:258`）经 `normalizeWorkspaceId`；API Key 分支额外限制见 §2.3；OIDC API Key 之外透传 | 请求头可控，但受限 key 被绑定校验；其余由下游 membership 校验 |
| `apiKeyScopes` | `context.ts:197, 356`；`oidcAuth.ts:109, 161` | API Key DB 的 `scopes ?? null`；或 `HETERO_CALLER_SCOPES`（caller:act） | 否 |
| `oidcAuth` | `context.ts:203, 391-396`；`oidcAuth.ts:104, 114` | 仅 `validateOIDCJWT` 成功后由 tokenData 构造 | 否（签名 JWT） |
| `oidcClientId` | `context.ts:204, 402-410` | `tokenInfo.clientId` | 否 |
| `heteroOperationCapabilities` | `heteroOperationEvidence.ts:130-131`（经 `oidcAuth.ts:104` / `publicOidcAuth:154` 注入） | `validateHeteroOperationClaims(oidcAuth)` 的 `claims.capabilities`（RS256 JWT 已验证） | 否 |
| `heteroOperationScope` | `heteroOperationEvidence.ts:132` | `resolveActiveHeteroOperationPrincipal` 返回的 `operationId`（并重新校验 run 存活） | 否 |
| `heteroAuthKind` / `heteroOperation` | `heteroOperationAuth.ts:47-54` | 由 token claims 推导 | 否 |
| `actingAgentId` | `context.ts:196`（仅 `createContextInner` 参数） | **仅服务端 `createCaller` 注入**：`services/toolExecution/serverRuntimes/task.ts:1059, 1078` 传 `actingAgentId: agentId`；HTTP `createLambdaContext` 从不设置它 | 否 |
| `spendOrigin` | `context.ts:206`（仅 `createContextInner` 参数） | **仅服务端**：OpenAPI `generation.service.ts:106` 设 `{trigger:'api'}`；工具运行时 `buildToolSpendOrigin`（`imageGeneration.ts:35`）等；HTTP `createLambdaContext` 不设置 | 否（见 §4 注意事项） |
| `clientIp` | `context.ts:200, 247, 268` | `getRequestClientIP(request.headers)`：`x-forwarded-for` 首项 → `x-real-ip`（`packages/utils/src/requestClientIP.ts:11-16`） | 非请求 body 参数；但依赖反代覆写这些头（源码注释 `:4-6`） |
| `clientGeo` | `context.ts:198, 248, 266` | `getRequestClientGeo(request.headers)`，默认实现**恒返回 `undefined`**（`packages/utils/src/requestClientGeo.ts:38`）；部署可覆写模块从可信边缘注入 | 否（默认恒空；且源码明确不读客户端可设头） |
| `clientMetadata` | `context.ts:199` | `parseClientMetadata(request.headers)` | 请求头（客户端类型信息，不用于身份） |
| `userAgent` | `context.ts:208, 246` | `user-agent` 头 | 请求头 |
| `marketAccessToken` | `context.ts:202, 253` | `mp_token` cookie | cookie（市场访问 token，不是本系统身份） |
| `llmRelay` | `context.ts:201, 269` | `x-lobe-llm-relay-channel` + `x-lobe-client-id`；归属校验 `isOwnLlmRelayChannelId(channel, userId)`（`requestScope.ts:90-99`） | 请求头，但必须匹配当前 userId 的 channel |
| `workTypeOptIn` | `context.ts:210, 228` | `WORK_TYPES_HEADER` 头解析（不影响鉴权） | 请求头 |
| `traceContext` | `context.ts:207, 255` | `traceparent` 等 observability 头 | 请求头（仅链路追踪） |
| `resHeaders` / `X-Auth-Failure` | `context.ts:191-193, 205` | 服务端设置 | 否 |

---

## 4. spec §5.1 安全红线核对

> 红线原文：`ActorContext` 中的 `actingAgentId`、`spendOrigin`、`heteroOperationCapabilities`、`clientIp`、`clientGeo` **绝对禁止从客户端请求参数读取**，只能由服务端已验证的上下文/令牌签发链路注入。

核对方法与结果：

| 字段 | 核对命令/证据 | 结论 |
| --- | --- | --- |
| `actingAgentId` | `grep -rn "actingAgentId" apps packages src --include=*.ts`：只有 `createContextInner` 参数（`context.ts:170-171, 196`）、服务端 `createCaller` 调用（`toolExecution/serverRuntimes/task.ts:1059, 1078`）与消费者（`task/batch.ts:111,127,137`、`task/update.ts:85`）；`createLambdaContext` 无任何赋值。输入 schema 中无匹配。 | **成立**。HTTP 请求无法注入；仅服务端 caller 设置。 |
| `spendOrigin` | `createLambdaContext` 不设置；仅 `createContextInner` 参数（`context.ts:181-182, 206`）与服务端调用方（`packages/openapi/src/services/generation.service.ts:106`、`toolExecution` 的 `buildToolSpendOrigin`）。`grep` 在所有 lambda/openapi 过程输入 schema 中未发现 `spendOrigin` 字段。**注意**：`apps/server/src/routers/async/music.ts:57` 与 `video.ts:57` 的输入 schema 含 `spendOrigin: z.custom<SpendOrigin>().optional()`；但 async 路由仅服务端内部可达（`asyncAuth.ts:24` 校验 internal JWT，`async/context.ts:35-58` 解密 `X-lobe-chat-auth` 得 `userId`），`spendOrigin` 来自上游服务端任务元数据，不是公开客户端请求参数。 | **成立（公开面）**；需记录 async 内部 schema 携带该字段，Go 侧不得把 async 面暴露为公开接口，也不得把其 `spendOrigin` 当作未验证输入。 |
| `heteroOperationCapabilities` | 只在 `authorizeHeteroOperationEvidence` 中由 `validateHeteroOperationClaims(oidcAuth)` 得到并写入（`heteroOperationEvidence.ts:104-106, 130-131`），前置为 RS256 `validateOIDCJWT`（`context.ts:378`）。无输入 schema 字段。 | **成立**。 |
| `clientIp` | `createLambdaContext` 读取 `getRequestClientIP(request.headers)`（`context.ts:247`），实现只读 `x-forwarded-for`/`x-real-ip`（`requestClientIP.ts:11-16`）；不读 body/query 参数；所有 lambda/openapi schema 无 `clientIp` 输入字段。 | **成立**（按“请求参数”语义）；但 `x-forwarded-for`/`x-real-ip` 本身在无可信反代时可由客户端伪造，源码注释（`:4-6`）依赖反代设置/覆写。Go 侧需保持同等部署假设或只信任明确代理头。 |
| `clientGeo` | `getRequestClientGeo` 默认实现直接 `return undefined`，不读任何头（`requestClientGeo.ts:30-38`）；`context.ts:248` 只调用该函数；无输入 schema 字段。 | **成立**。 |

附加发现：

1. `packages/trpc/src/lambda/context.ts:253` 读取 `mp_token` cookie 为 `marketAccessToken`，它是市场 token，不是 `ActorContext` 红线字段。
2. `X-Workspace-Id` 是客户端头，会写入 `workspaceId`；它不是红线列表字段，但 API Key 分支做了绑定校验（`context.ts:296-316`），OIDC/session 分支依赖下游成员资格校验（迁移时不能遗漏）。
3. `dev` 旁路：`NODE_ENV === 'development'` 且 `lobe-auth-dev-backend-api: 1` 或 `ENABLE_MOCK_DEV_USER=1` 时直接注入 `MOCK_DEV_USER_ID`（`context.ts:232-241`；`routeHandlers/middleware/auth/index.ts:75-85`；`packages/openapi/src/middleware/auth.ts:39-46`）。Go 侧必须确保生产关闭，或通过构建标签彻底移除。
4. `heteroOperationEvidence` 的 `workspaceId` 校验只在 `workspaceId` 非空时触发（`heteroOperationEvidence.ts:108-110`）；token 自带 `workspace_id` 的情况下，`X-Workspace-Id` 为空不会拒绝——Go 侧需确认这一行为是否要保持。
5. `validateHeteroOperationClaims` 的类型（`internalJwt.ts:45-70`）包含 `channel:owner`，但校验允许列表（`:278-294`）没有它；含 `channel:owner` 的 token 会被判无效。属于既有实现偏差，非红线问题，但迁移前应向主管确认。
6. `validateOIDCJWT` 对 `purpose` 为 `mcp-device-callback` 与设备网关 purpose 的拒绝（`jwt.ts:211-215, 277-282`）依赖 `MANAGED_DEVICE_JWT_PURPOSE` 等常量来自 `@lobechat/types`；Go 侧需要同一组 purpose 常量表，否则会互相串用。

---

## 5. 与 spec §5.1 的出入汇总

1. **Inbox 路径**：spec 写“仅限 `/api/v1/inbox/*`”；实际允许 `/api/v1/agent/inbox`（含子路径）与 `/mcp`（`packages/openapi/src/middleware/auth.ts:22-31`）。Go 侧按实际路径实现，或先向主管确认契约以哪个为准。
2. **API Key 的 Header 因传输面不同**：tRPC 用 `X-API-Key`；OpenAPI REST/MCP 用 `Authorization: Bearer <key>`（`packages/openapi/src/middleware/auth.ts:50-73`）。“统一 `X-API-Key`” 只在 tRPC 面成立。
3. **内部能力令牌不是一种 JWT**：
   - `hetero-operation`：RS256 JWT（JWKS）。
   - `mcp-device-callback`：RS256 JWT，作为过程输入 `delegation`，不是 HTTP Bearer。
   - Managed Device：RS256 JWT（`Authorization: Bearer`）；此外 credential 委托还有 60s Redis 一次性票据。
   - LLM Relay 租约：**HMAC-SHA256 + base64url JSON**，用 `KEY_VAULTS_SECRET`，非 JWT、非 JWKS。
   - `lobe-internal-call`：RS256 JWT（lambda → async），配合 KeyVaults 加密的 `X-lobe-chat-auth`。
4. **Browser Session Cookie 名**未在仓库硬编码，依赖 Better Auth 默认（`better-auth.session_token`，可被 `AUTH_COOKIE_PREFIX` 覆盖；HTTPS 加 `__Secure-`）；Go 侧需与部署的 Better Auth 配置对齐，不能仅凭 spec 写死名称。
5. **`Oidc-Auth` 与 `Authorization`**：tRPC/routeHandlers 只认 `Oidc-Auth`；OpenAPI 只认 `Authorization: Bearer` 并在此处额外允许 `client_credentials` 与 scoped OAuth token（`allowScopedTokens: true`），tRPC 默认拒绝 scoped token（`jwt.ts:237-250` 的选项差异）。这是两面安全边界不一致的既有事实。
6. **五类之外还存在**：
   - OAuth `client_credentials` 机器令牌（OpenAPI，经 owner claim 与 client 归属复核，`openapi/src/middleware/auth.ts:145-160`）。
   - QStash 签名（`router-hono/agent/middlewares/qstashAuth.ts`、`qstashOrApiKeyAuth.ts`），用于异步回调，本质也是外部 HMAC 签名。
   - 市场 `mp_token` cookie、`lobe-auth-dev-backend-api` 开发旁路。
7. **`internal/edge/authn` 尚不存在**：当前所有认证逻辑分散在 `packages/trpc/src/lambda/context.ts`、`routeHandlers/middleware/auth`、`packages/openapi/src/middleware/auth.ts`、各设备 handler 与平台适配器中；Layer 1 汇总时须按本表保留各传输面的差异，而不是合并成一个通用中间件。

## 6. 复核命令（只读）

```bash
# 认证入口与关键行
grep -n "export const createLambdaContext\|const validateApiKey\|LOBE_CHAT_API_KEY_HEADER\|await auth.api.getSession" packages/trpc/src/lambda/context.ts
grep -n "export const userAuthMiddleware\|AGENT_INBOX_PATH\|MCP_PATH\|resolveAgentInboxAgentId\|updateLastUsed" packages/openapi/src/middleware/auth.ts
grep -n "export const verifyInboundWebhook\|standard_webhooks" apps/server/src/services/inboundWebhook/verification.ts
grep -rn "LOBE_CHAT_OIDC_AUTH_HEADER\s*=" packages/env/src/auth.ts
grep -rn "getRequestClientIP\|getRequestClientGeo" packages/utils/src/requestClientIP.ts packages/utils/src/requestClientGeo.ts

# 红线字段是否进入输入 schema
grep -rn "actingAgentId\|spendOrigin\|heteroOperationCapabilities\|clientIp\|clientGeo" \
  packages/trpc/src apps/server/src/routers/lambda --include=*.ts | grep -iE "z\.|input|schema"
```

实测：最后一条命令在所有 tRPC lambda 路由与中间件中没有命中任何 `z.*`/schema 输入定义；`spendOrigin` 作为输入字段仅存在于 `apps/server/src/routers/async/music.ts:57` 与 `video.ts:57`（内部 async 面）。
