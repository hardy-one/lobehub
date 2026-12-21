> **当前状态注记**：本文 §3.1 的 68 个已挂载服务 / 883 个 RPC / 70 条 service 规则 / 39 条 procedure override 是 LOBE-812 交付时的历史审计口径，保持原样。当前 `internal/edge/assembly/runtime.go` 已挂载 **71** 个服务 / **1050** 个 RPC（另含空占位 `integration.IntegrationService` 不挂载），`internal/edge/middleware/scope.go` 提供 **72** 条 service 规则与 **41** 条 procedure override；最新计数见 `internal/edge/assembly/README.md` §4.1 与 `internal/edge/assembly/edge_traffic_matrix_pg_test.go`。

# L3 edge 中间件真实流量矩阵与 API key scope 覆盖审计报告（LOBE-812）

## 1. 基线与隔离

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`c00222018c004d63433e8b76f6635ab235ab3723`
  （`📝 docs(integration): record Layer 3 batch 13 integration and gates (LOBE-807)`）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-edge-traffic-matrix-x`
- 本任务分支：`refactor/native-layer3-edge-traffic-matrix-x`
- 实现提交 SHA：`3b690212c24d423e15b0e01dc76135919dc6cab6`
  （`🔒️ fix(edge): align API key scope rules and add real traffic matrix (LOBE-812)`）
- 交付报告提交：本文件所在提交（`📝 docs(edge): add LOBE-812 traffic matrix and scope audit report`），
  位于实现提交之上；最终 HEAD 即该报告提交。
- 未 push；未修改主线 worktree；未改任何业务 RPC 语义、proto 或生成物。

## 2. 交付文件

| 文件 | 说明 |
| --- | --- |
| `internal/edge/middleware/scope.go` | 补齐/修正 `DefaultScopeRules()` 的 service 与 procedure 规则；扩展查询型 RPC 读推断；未知路径继续 fail closed |
| `internal/edge/middleware/scope_test.go` | 新增 39 条 procedure override 与基线语义回归断言、查询型 RPC 读推断断言 |
| `internal/edge/server/server.go` | 新增 `(*Server).ServicePaths()`（排序副本），供 scope 覆盖审计与装配自检 |
| `internal/edge/server/server_test.go` | 新增 `ServicePaths()` 排序、副本隔离与 nil receiver 测试 |
| `internal/edge/server/README.md` | 补充 `ServicePaths()` 与 scope 修复摘要 |
| `internal/edge/assembly/runtime.go` | 新增 `WithAuthenticator` / `WithObserver` / `WithRateLimit` / `WithServices` 与 `Runtime.ServicePaths()`；把 logger/observer/rate limit 透传到 edge server |
| `internal/edge/assembly/edge_traffic_matrix_pg_test.go` | 真实 PG 临时库 + `assembly.New` + `httptest` 流量矩阵（scope、session 旁路、429、trace/日志、panic、覆盖审计） |
| `internal/edge/assembly/README.md` | 记录 scope 覆盖审计结果、新增装配扩展点与流量矩阵测试 |
| `internal/edge/middleware/README.md` | 记录读推断、默认映射修复与测试覆盖 |
| `docs/development/native-layer3-edge-traffic-matrix-report.md` | 本报告 |

## 3. API key scope 覆盖审计

### 3.1 盘点口径

- 已挂载 ConnectRPC 服务：**68** 个（`internal/edge/assembly/runtime.go`）。
- 已挂载 RPC procedure：**883** 个（按 `proto/lobehub/v1/**/*.proto` 统计）。
- `DefaultScopeRules().Services`：**70** 条，其中 **68** 条对应已挂载服务；
  另 2 条为未挂载占位服务 `integration.IntegrationService` / `model.ModelService`。
- `DefaultScopeRules().Procedures`：**39** 条 procedure 级覆盖，全部指向真实已挂载 RPC。
- 已挂载服务漏项：**0**。每个已挂载服务都有明确的 `Open` / `Blocked` / `Scopes` /
  `ReadScopes` / `WriteScopes` 规则；未知 service 或路径继续解析为 `Blocked`
  （fail closed）。
- 覆盖审计由 `TestEdgeTrafficMatrixScopeCoverageAudit` 固化：从
  `Runtime.ServicePaths()` 枚举已挂载服务，逐个断言存在显式规则；遍历
  `rules.Procedures` 断言目标服务已挂载且方法存在；验证未知路径 fail closed。

### 3.2 修复的基线语义不一致

对照冻结基线 `packages/const/src/apiKeyScope.ts` 的
`TRPC_NAMESPACE_API_KEY_RULES` / `TRPC_PROCEDURE_EXTRA_SCOPES` /
`TRPC_PROCEDURE_SCOPE_GRANTS`，修复如下：

| 服务 / procedure | 修复前 | 修复后 | 基线依据 |
| --- | --- | --- | --- |
| `integration.AgentMailService` | `blocked` | `agent:read` / `agent:write` | `agentAccount.email` / `agentAccount.inbox` 嵌套在 `agentAccount` 下，基线 `agentAccount: rw(agent:read, agent:write)` |
| `identity.AuthService/GetUserProfile` | `blocked` | `user:read` | 基线 `user` 命名空间 `rw(user:read, user:write)` |
| `identity.AuthService/EnsureUserProfile`、`CreateUserProfile`、`UpdateUserProfile` | `blocked` | `user:write` | 同上；其余 account/session/verification/passkey/2FA 与 `DeleteUserProfile` 继续 blocked |
| `knowledge.DocumentShareService` | `knowledge:*` | `chat:*` | 基线 `pageShare: rw(chat:read, chat:write)`（文档分享路由器） |
| `agent.AgentService/SetAgentAccountCredential` | `agent:write` | `agent:write` + `agent:credential:write` | `TRPC_PROCEDURE_EXTRA_SCOPES['agentAccount.setCredential']` |
| `knowledge.UserMemoryService/RequestMemoryFromChatTopic` | `user:write` | `user:write` + `model:invoke` | `TRPC_PROCEDURE_EXTRA_SCOPES['userMemory.requestMemoryFromChatTopic']` |
| `integration.DeviceService/ListDevices` | `blocked` | `device:read`（其余 device 面 blocked） | `TRPC_PROCEDURE_SCOPE_GRANTS['device.listDevices'] = 'device:read'`；`device:read` 可签发 |
| `integration.ConnectorToolService/CallConnectorTool` | `blocked` | `model:invoke` + `agent:write`（工具目录管理面继续 blocked） | 基线 `mcp: { any: 'model:invoke' }` + `mcp.callTool` extra `agent:write` |
| `workspace.GoalService` share RPC（`CreateGoalShare` / `GetGoalShare` / `UpdateGoalShareVisibility` / `DeleteGoalShare` / `GetSharedGoal`） | `agent:*` | `blocked` | 基线 `goalShare: 'blocked'`；`publicProcedure` 仍执行 `apiKeyScopeGuard`，仅匿名/会话主体不受影响 |
| `workspace.WorkspaceService` member 写 / 邀请写 / workspaceTeam 面 | `workspace:*` | `blocked`（`UpdateWorkspaceMemberProfile` 保留 `workspace:write`，member/invitation 读为 `workspace:read`） | 基线 `workspaceMember: rw(workspace:read, null)` + `updateProfile` grant；`workspaceTeam` 未登记 → fail closed |
| `identity.OauthHandoffService` | `blocked` | `Open` | 有意公开的 handoff 合约（无凭证可调用；`OauthHandoffService` 无受限 key 可用的敏感管理面） |
| 查询型 RPC 读推断 | 仅 `Get*/List*/...` | 追加 `Has*` / `Rank*` / `Recent*` / `Summary` / `Rule*` | 修正 `ConversationService/HasTopics`、`HasTopicFiles`、`RankTopics`、`RecentTopics`、`IdentityService/HasMoreThanNSessions`、`DocumentCommentService/Summary`、`DocumentLikeService/Summary`、`ExpertiseService/RuleSources`、`RuleRevisions` 被误判为写 |

### 3.3 保守映射与剩余缺口

- `identity.AuthService` 的 account / auth session / verification / passkey / 2FA /
  `DeleteUserProfile` 继续 blocked：这些是 Better Auth 账户安全面，没有受限 key 可用的
  基线对应面；仅 `public.users` profile RPC 继承基线 `user` 命名空间。
- `agent.AgentCronJobService` / `AgentHistoryJobService` / `OperationService` /
  `InterventionService` 与 `workspace.TaskCommentService` / `TaskActivityService`
  没有独立基线命名空间，按父域 `agent:read` / `agent:write` 映射（`InterventionService`
  按 proto 说明仅持久化，不执行工具/续跑）；已在测试矩阵中验证。
- `workspace.ProjectSiteService` 无基线对应面，按发布面保守 blocked；
  `agent.AgentEvalService`、`agent.AgentShareService`、`integration.Connector*` 管理面、
  `integration.DeviceService`（除 `ListDevices`）、`conversation.Contact*`、
  `conversation.Channel*`、`conversation.TrashService`、`conversation.EmojiPackService`、
  `model.LLMGenerationTracingService` 等继续 blocked。
- 限流仍是单进程内存令牌桶（无 Redis/分布式共享桶）；本任务不实现真实 OTel exporter /
  Prometheus / TLS / SPA / gateway。
- 本次审计为 service 级显式规则 + procedure 级覆盖；服务内 RPC 默认继承该服务规则，
  未知 service/路径 fail closed。若后续新增 RPC 且需要与父服务不同的 scope，需在
  `defaultProcedureScopeRules()` 增加覆盖并同步测试。

## 4. 真实流量矩阵测试

新增 `internal/edge/assembly/edge_traffic_matrix_pg_test.go`，复用包内 `TestMain`
创建的真实 PostgreSQL 17 临时库 `lobe_native_edge_assembly_<pid>_<token>_main`
（Goose 全量迁移，结束 `DROP DATABASE ... WITH (FORCE)`），通过
`assembly.New` / `Runtime.Handler()` + `httptest.NewServer` 发送真实 HTTP Connect 请求：

1. `TestEdgeTrafficMatrixScopeRules`：创建 full access（`NULL` 与 `["*"]`）、
   `restricted_all`（全部可签发 scope，但不含 `*`）、单 scope、组合 scope 与错误 scope
   API key；逐路径验证正确 scope 通过、缺失/错误 scope 返回 HTTP 403
   `permission_denied` / `"API key is missing required scope"`、full access 通过。
   覆盖 identity / knowledge / conversation / workspace / integration / agent / model
   代表服务，以及本批新增的 ConnectorTool MCP（`CallConnectorTool`）、Topic 新增 RPC、
   Meeting、Contact、AgentMail、TaskComment、Goal share、Workspace member/team 等。
   账户删除使用独立一次性 full-access key 验证，避免删除共享 fixture。
2. `TestEdgeTrafficMatrixSessionUserBypassesScopes`：注入真实
   `authn.Authenticator`（真实 API key store + 测试 session store），验证 session cookie
   用户不受 scope 规则限制；同时验证 API key 存在时优先于 session cookie，以及匿名
   请求 `GetSharedGoal` / `OauthHandoffExists` 不返回 401/403。
3. `TestEdgeTrafficMatrixRateLimit429`：`WithRateLimit` 注入时钟、`RatePerSecond=1`、
   `Burst=1`；真实请求第 1 次通过、第 2 次 HTTP 429 + `Retry-After: 1` +
   `resource_exhausted`，不同 API key 独立桶，时钟前进 1.1s 后恢复。
4. `TestEdgeTrafficMatrixRequestIDTraceAndAccessLog`：注入 JSON logger + Observer；
   验证 `X-Request-Id` / `traceparent` / `tracestate` 响应头透传、缺失时生成 UUID v4 /
   W3C traceparent；验证 Observer 收到 request id / trace id / method / path / status /
   bytes（含 403 拒绝请求）；验证 `edge request` JSON 日志字段且不含 API key / secret。
5. `TestEdgeTrafficMatrixPanicRecover`：通过 `WithServices` 挂载测试专用 panic service
   （不触碰真实业务），验证 HTTP 500 + Connect `internal` / `"internal error"`、
   panic 值与 stack 不泄漏到响应、`X-Request-Id` / `traceparent` 保留、服务端
   `edge panic recovered` 日志、Observer 记录 500、panic 后真实服务继续可用。
6. `TestEdgeTrafficMatrixScopeCoverageAudit`：通过 `Runtime.ServicePaths()` 枚举 68 个
   已挂载服务，验证每个服务有显式规则、39 条 procedure override 全部有效、未知路径
   fail closed。

## 5. 门禁与原始输出

执行前 PATH：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

原始输出（实现提交 `3b690212c24d423e15b0e01dc76135919dc6cab6`）：

```text
=== go test -p 1 -count=1 ./internal/edge/... ./internal/domain/identity/... ===
ok  	github.com/hardy-one/lobehub-native/internal/edge/app	0.149s
ok  	github.com/hardy-one/lobehub-native/internal/edge/assembly	11.767s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn	2.390s
ok  	github.com/hardy-one/lobehub-native/internal/edge/authn/store	24.751s
ok  	github.com/hardy-one/lobehub-native/internal/edge/middleware	0.016s
ok  	github.com/hardy-one/lobehub-native/internal/edge/server	0.085s
ok  	github.com/hardy-one/lobehub-native/internal/edge/webapi/createimagecomfyui	0.328s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/api	18.544s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/app	10.921s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/core	0.007s
ok  	github.com/hardy-one/lobehub-native/internal/domain/identity/store	25.367s
EXIT=0
=== go vet ./... ===
EXIT=0
=== golangci-lint run ./internal/edge/... ===
0 issues.
EXIT=0
=== go build ./... ===
EXIT=0
=== CGO_ENABLED=0 go build ./... ===
EXIT=0
=== make gen-check ===
cd proto && buf generate
sqlc generate
EXIT=0
```

## 6. 临时库清理与工作区状态

- `internal/edge/assembly` 的 `TestMain` 只创建并清理本次 run 前缀
  `lobe_native_edge_assembly_<pid>_<token>_main`；失败路径同样在 defer 中
  `DROP DATABASE ... WITH (FORCE)` 并检查本次前缀残留；从不触碰 `lobechat_test_hl`。
- 结束时检查 `pg_database`：无本次 run 前缀的 `lobe_native_*` 残留；其他并发任务的
  活跃 `lobe_native_*` 库未删除，两个已无进程的陈旧库已清理。
- 结束时 worktree 干净（仅本报告提交），未 push。

## 7. 明确未做

- 不实现真实 OTel exporter / OTLP 上报、Prometheus 指标服务、TLS、SPA 或 gateway。
- 不改业务 RPC 语义、proto/gen、sqlc 生成物或既有数据库迁移。
- 不实现跨进程/分布式限流；当前限流仍是单进程内存令牌桶。
