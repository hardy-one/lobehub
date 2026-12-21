# edge/middleware — 边缘 HTTP 中间件链

本包提供 `internal/edge/server` 使用的 HTTP 中间件构建块：请求 ID / W3C
traceparent 传播、结构化访问日志与 Observer 回调、panic 恢复、进程内令牌桶限流
以及 API key 逐路径 scope 授权。

本包不打开数据库/Redis/网络连接，不读取请求体，也不依赖真实时钟；时间与日志输出
均可注入，用于确定性测试。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `doc.go` | 包说明 |
| `requestmeta.go` | `X-Request-Id`、`traceparent` / `tracestate` 的透传或生成，写入 context 与响应头 |
| `accesslog.go` | 结构化访问日志（method/path/status/duration/request id）与 `Observer` 回调 |
| `recover.go` | 捕获 handler panic，记录结构化日志并返回 500 / Connect `Internal` |
| `ratelimit.go` | 可注入时钟的内存令牌桶限流、`Retry-After` 换算、默认限流 key |
| `scope.go` | ConnectRPC 服务/方法路径 → 所需 API key scope 的默认映射与授权判定 |
| `response.go` | 状态码/字节数记录包装器，保留 `http.Flusher` / `Hijacker` / `Pusher` / `io.ReaderFrom` / `Unwrap` |
| `*_test.go` | 离线单元测试（无 sleep、无 DB、无 skip） |

## 2. 中间件语义

### 2.1 RequestMeta

- 入站 `X-Request-Id`：仅接受 `[A-Za-z0-9._:-]` 且长度 ≤ 128 的值，原样透传；
  缺失或非法时用 UUID v4 生成。写入请求 context 与响应头 `X-Request-Id`。
- 入站 `traceparent`：按 W3C Trace Context 校验（`00-<32hex>-<16hex>-<2hex>`、
  非全零 trace/span、版本非 `ff`）；合法则透传，否则以 `crypto/rand` 生成
  `00-<trace_id>-<span_id>-01`。同时透传合法 `tracestate`。
- 写入 context：`RequestInfo`（`RequestMetaFromContext`）、`RequestIDFromContext`、
  `TraceparentFromContext`、`TraceIDFromContext`，并以 remote `trace.SpanContext`
  注入 `go.opentelemetry.io/otel/trace` 的 context，供后续 span/exporter 使用。
- 不修改请求体、query 或 header。

### 2.2 AccessLog

- 每个完成请求输出一条结构化日志（`msg="edge request"`），字段包含
  `request_id`、`trace_id`、`method`、`path`、`status`、`duration`、
  `duration_ms`、`bytes`。
- 可选 `Observer` 回调收到同形 `AccessRecord`（含 `traceparent` 与 `remote_addr`），
  供指标/审计管线使用；`Observer` 在请求路径同步调用，应保持非阻塞。
- `Clock` 可注入；向后跳变时 duration 归零。
- 日志只包含请求元数据，不包含请求体、header、API key、token 或 Actor 身份。

### 2.3 Recover

- 捕获 handler panic，记录结构化日志 `edge panic recovered`（含 panic 值、stack、
  request id、trace id、method、path），并返回 HTTP 500。
- 默认写纯文本 `internal error`；`RecoverConfig.WriteError` 可替换响应
  （edge server 用它为 Connect/gRPC 请求写 Connect `Internal` 安全错误）。
- 响应头已写出后不再改写状态，只记录日志；正常响应原样透传。
- 日志只在服务端记录 panic 细节，客户端响应不包含 panic 值或 stack。

### 2.4 RateLimiter

- 进程内按 key 隔离的令牌桶：容量 `Burst`，持续补充速率 `RatePerSecond`；
  首次创建桶为满桶。
- `Allow(key)` 返回 `(allowed, retryAfter)`；被拒时 `retryAfter` 精确到毫秒向上取整，
  `RetryAfterSeconds` 再向上取整为 ≥1 的整数秒，用于 `Retry-After` 响应头。
- `Clock` 可注入；时钟回拨只重置桶时间戳，不补发令牌。
- 桶数量上限 4096：优先清理长时间空闲且已满的桶；仍超限时按最久未使用淘汰一半，
  防止任意 key 导致内存无限增长。
- `DefaultRateLimitConfig()` 为启用状态、`50 req/s`、`Burst 100`；`Enabled=false`
  或 nil limiter 恒放行。
- `DefaultRateLimitKey` 选择顺序：已认证 API key id → 用户 id → 受信边缘
  `ClientIP` → TCP peer host → `client:unknown`。不直接信任客户端转发头。

### 2.5 ScopeRules

- 复用 `internal/edge/authn` 的 `APIKeyResult.RequireScopes` /
  `AuthOutcome.RequireAPIKeyScopes` 语义：
  - `x:write` 隐含 `x:read`；
  - full access（scopes 为 `nil` 或包含 `"*"`）满足普通 scope；
  - 显式 scope（如 `device:operate`）必须被点名，full access 也不隐含；
  - 非 API key 认证（浏览器会话、OIDC、内部主体）与未认证请求完全不受影响。
- 规则类型：
  - `Open`：任意 API key 放行；
  - `Blocked`：仅 full access key 放行，受限 key 拒绝；
  - `ReadScopes` / `WriteScopes`：按 RPC 名是否读操作（`Get*`/`List*`/
    `Query*`/`Search*`/…）选择；写侧为空则写 RPC 拒绝；
  - `Scopes`：对匹配路径恒要求全部列出 scope。
- 解析顺序：精确 procedure → service → `Default`。未知 service/路径默认
  `Blocked`（fail closed）；空 requirement 也 fail closed。
- 授权失败返回 `authn.ErrForbidden`，edge server 映射为 Connect
  `PermissionDenied`（HTTP 403，消息固定 `"API key is missing required scope"`）。
- `DefaultScopeRules()` 按 `packages/const/src/apiKeyScope.ts` 的
  `TRPC_NAMESPACE_API_KEY_RULES` 映射 ConnectRPC service，其中与基线一致的
  blocked 面包括：权限管理、API key、OAuth、connector、bot/inbox/webhook、
  push token、trash、emoji pack、generation trace（`LLMGenerationTracingService`）
  等；`AgentQuotaService` 与 `WorkspaceAuditService` 为只读（写侧拒绝）；
  `OauthHandoffService` 为有意公开的 handoff 合约，规则为 `Open`。
- 读写推断在 `Get*/List*/Query*/Search*/...` 基础上包含 `Has*`、`Rank*`、
  `Recent*`、`Summary`、`Rule*` 等查询型 RPC（例如 `HasTopics`、`RankTopics`、
  `RecentTopics`、`DocumentCommentService/Summary`、`ExpertiseService/RuleSources`）。
- 程序级覆盖（`Procedures`）：
  - `AgentService/TransferAgent(s)` 额外要求 `agent:transfer`；
  - `AgentService/SetAgentAccountCredential` 要求 `agent:write` +
    `agent:credential:write`；
  - `UserMemoryService/RequestMemoryFromChatTopic` 要求 `user:write` + `model:invoke`；
  - `DeviceService/ListDevices` 允许 `device:read`（基线唯一授予受限 key 的 device
    procedure），其余 device 面继续 blocked；
  - `ConnectorToolService/CallConnectorTool` 按基线 `mcp.callTool` 要求
    `model:invoke` + `agent:write`，connector 工具目录管理面继续 blocked；
  - `GoalService` 的 share RPC（含 `GetSharedGoal`）按基线 `goalShare` 对受限 key
    blocked；`GoalService` 其余 RPC 为 `agent:read`/`agent:write`；
  - `WorkspaceService` 的 member 写操作、邀请写操作与 workspaceTeam 面按基线
    `workspaceMember`/`workspaceTeam` blocked；`UpdateWorkspaceMemberProfile` 保留
    `workspace:write` 授权，member/invitation 读走 `workspace:read`，user settings
    走 `workspace:read`/`workspace:write`；
  - `AuthService` 仅 `GetUserProfile`（`user:read`）与
    `EnsureUserProfile`/`CreateUserProfile`/`UpdateUserProfile`（`user:write`）继承基线
    `user` 命名空间；Better Auth account/session/verification/passkey/2FA 与
    `DeleteUserProfile` 继续 blocked；
  - `DocumentShareService` 对齐基线 `pageShare` 为 `chat:read`/`chat:write`；
  - `AgentMailService` 对齐基线 `agentAccount.email` 为
    `agent:read`/`agent:write`。
- `ScopeRules.Clone()` 深拷贝规则，`Options.ScopeRules` 传入后调用方无法再修改
  运行中的规则。

## 3. 默认配置

| 项 | 默认 | 说明 |
| --- | --- | --- |
| 请求 ID 生成 | UUID v4 | `RequestMetaConfig.RequestIDGenerator` 可覆盖，非法结果回退 UUID |
| traceparent 生成 | `crypto/rand` + flags `01` | `RequestMetaConfig.TraceparentGenerator` 可覆盖，非法结果回退 |
| 限流开关 | 启用 | `RateLimitConfig.Enabled` |
| 限流速率 | `50 req/s` | `DefaultRateLimitPerSecond` |
| 限流突发 | `100` | `DefaultRateLimitBurst` |
| 限流时钟 | `time.Now` | `RateLimitConfig.Clock` 可注入 |
| 最大跟踪 key 数 | `4096` | 超限清理/淘汰，进程内内存有界 |
| scope 默认 | 未知路径 `Blocked` | `DefaultScopeRules()` / `ScopeRules.Default` |

## 4. 测试

```bash
go test -count=1 -race ./internal/edge/middleware
```

覆盖：

- 请求 ID / traceparent 透传、生成、非法替换、tracestate、context accessor、
  `trace.SpanContext` 注入；
- 结构化访问日志字段、Observer 回调、隐式 200、空响应、`Flush` 透传；
- panic 恢复（500 + 结构化日志）、自定义 `WriteError`、响应已写出后不改写、
  正常响应不记录、nil handler；
- 令牌桶突发/补充/上限/独立 key/禁用/nil/负值校验、`Retry-After` 取整、
  `DefaultRateLimitKey` 选择、4096 key 淘汰；
- 默认 scope 映射（blocked/只读/读写/程序级覆盖/未知路径 fail closed、查询型 RPC
  读推断、基线 scope 语义修复）、`Clone` 隔离、full access 与显式 scope、write 隐含
  read、会话主体不受影响。

## 5. 明确未做

- 不实现外部 OTel exporter / OTLP 上报、Prometheus 指标服务或日志 sink；
  仅通过 `slog.Logger` 与 `Observer` 接口暴露。
- 不做分布式限流（Redis 等跨进程共享 bucket）或配额计费；当前为单进程内存桶。
- 不解析/校验业务请求体，不实现认证本身（认证由 `internal/edge/authn` 完成）。
- 不实现 TLS、路由、CORS、SPA/OIDC 路由或 gateway 转发。
