> **历史快照**：本文记录 LOBE-811 交付当时的装配状态；当前 `InboundWebhookService` 已由 `internal/edge/assembly/runtime.go` 挂载（HTTP receiver/gateway/worker 仍属 L4+）。当前状态请以 `internal/domain/integration/api/README.md` 为准；历史门禁证据与数字保持原样。

# LOBE-811（L3 integration）交付报告：inbound webhook 运行期规则补齐

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-webhook-rules-w`
- 分支：`refactor/native-layer3-integration-webhook-rules-w`（未 push）
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （`refactor/native-backend`），基线 SHA
  `c00222018c004d63433e8b76f6635ab235ab3723`
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）
- 本次交付实现 commit：
  `f9a3464eee838c48dbc9e2d6ff55220a1171bab6`
  `✨ feat(integration): enforce inbound webhook runtime rules (LOBE-811)`
- 本交付报告（及 README 测试矩阵补充）随后以 docs commit 落在同一分支；分支 HEAD
  以 `git log -1` 为准。
- 范围：
  - 在既有 `InboundWebhookService` 上补齐持久化/运行期规则：per-kind
    config/state/verification schema 校验、generic/mcp payload 纯解析校验、generic
    identifier 生成/唯一化/长度约束、channel delivery/route 作用域与权限校验、
    create limit（creator/topic/workspace）、wake 配额原子预留/释放、state merge
    与 CAS。
  - 扩展 `proto/lobehub/v1/integration/inbound_webhook.proto`：新增 3 个向后兼容
    RPC（`MergeInboundWebhookState`、`ReserveInboundWebhookWake`、
    `ReleaseInboundWebhookWake`）与 `InboundWebhook.identifier` 字段，使用
    `make gen` 重新生成 Go/Rust/TS 生成物。
  - 不新增表/迁移，仅使用冻结 schema 的 `inbound_webhooks`、`channels`、
    `channel_members`、`channel_threads`、`channel_messages`、`users`、
    `workspaces`、`workspace_members`、`topics`、`agents`、`user_connectors`。
  - 不实现 inbound webhook HTTP receiver、gateway 投递/重试、测试调用、维护调度、
    投递日志清理任务与真实外部平台调用。

## 2. 新增/修改文件

- Proto 与生成物：
  - `proto/lobehub/v1/integration/inbound_webhook.proto`
  - `gen/go/lobehub/v1/integration/inbound_webhook{,_grpc}.pb.go`
  - `gen/go/lobehub/v1/integration/integrationv1connect/inbound_webhook.connect.go`
  - `gen/ts/lobehub/v1/integration/inbound_webhook_{connect,pb}.ts`
  - `gen/rust/lobehub/v1/integration/lobehub.v1.integration{,.tonic}.rs`
- Core：
  - `core/inbound_webhook_rules.go`（per-kind config/state/verification schema、
    identifier 生成/唯一化/长度、state 字段解析、kind-aware parse）
  - `core/inbound_webhook_payload.go`（generic payload 解析与 mcp_events envelope/
    control/occurrence/verification 纯规则）
  - `core/inbound_webhook_rules_test.go`、`core/inbound_webhook_payload_test.go`
- Store：
  - `store/inbound_webhook_rules_store.go`（`CreateWithLimits` 父行锁配额与
    identifier 事务内唯一化、`MergeState/MergeStateIf` JSONB `||` + CAS、
    `ReserveWake/ReleaseWake` 原子计数、`ValidateChannelDelivery`、
    `ValidateTopicReference`）
  - `store/inbound_webhook_store.go`（Create/Update 接入 per-kind 校验与 kind
    containment）
  - `store/errors.go`（limit/channel 错误 sentinel）
  - `store/inbound_webhook_rules_store_test.go`、`store/inbound_webhook_store_test.go`、
    `store/fixtures_test.go`
- App：
  - `app/inbound_webhook_service.go`（默认值/校验、identifier、pinned topic、
    channel targets、MCP 仅改名、create limit、state merge CAS、wake reserve/release）
  - `app/errors.go`（`RATE_LIMITED`、limit/channel 映射）
  - `app/app_test.go`
- API：
  - `api/inbound_webhook_handler.go`（3 个新 RPC、patch/expectation 映射）
  - `api/mapping.go`（`InboundWebhook.identifier`）、`api/errors.go`（RateLimited →
    `ResourceExhausted`）
  - `api/inbound_webhook_rules_handler_test.go`、`api/inbound_webhook_handler_test.go`、
    `api/fixtures_test.go`
- 文档：`internal/domain/integration/README.md`、本报告。
- 依赖：`go.mod` 将已存在的 `golang.org/x/text v0.44.0` 标记为直接依赖（NFKD 归一化）。

## 3. 基线规则 → 实现/延后映射

基线来源：`apps/server/src/services/inboundWebhook/**`、`kinds/**`、
`packages/types/src/inboundWebhook.ts`、`packages/database/src/models/inboundWebhook.ts`、
`packages/database/src/schemas/inboundWebhook.ts`、
`apps/server/src/routers/lambda/inboundWebhook.ts`、`db/schema.sql`
（`inbound_webhooks` / `channels` / `channel_members` / `channel_threads` /
`channel_messages`）。

| 基线规则（基线位置） | 本次状态 | 实现/延后原因与验证 |
| --- | --- | --- |
| `GenericWebhookConfigSchema` / `GenericWebhookStateSchema` / `GenericWebhookVerificationSchema`（`packages/types/src/inboundWebhook.ts`） | 已实现 | `core.NormalizeWebhookData` / `NormalizeGenericWebhookConfig` / `NormalizeGenericWebhookState`；strict 未知字段拒绝、`autoApprove`/`topicMode` 必填与类型、delivery strict、routes ≤20/id ≤64/instructions ≤4000 及 route id/target 去重、identifier pattern、topicId；Create 默认 `autoApprove=false`/`topicMode=new`/`bearer_token`，Update 替换完整 config；core/store/API 测试覆盖成功/失败。 |
| `McpEventsWebhookConfigSchema` / `McpEventsWebhookStateSchema` / `McpEventsWebhookVerificationSchema`（`packages/types/src/inboundWebhook.ts`） | 已实现 | `core.NormalizeMCPEventsWebhookConfig` / `NormalizeMCPEventsWebhookState`；`arguments` 对象/`eventName` 必填、optional delivery/linkId strict；state 顶层 strict、`deliveryStatus` 未知字段剥离、`refreshBefore` ISO offset 校验、`standard_webhooks`；Create 默认 `arguments={}`；Update 仅允许改名（清空回落 `eventName`），API 测试覆盖。 |
| `InboundWebhookDataSchema` / `parseForKinds` 的 kind containment（`packages/database/src/models/inboundWebhook.ts`） | 已实现 | Store `Create/Update/MergeState` 校验并用 `kind IN (...)` 限定配置/状态补丁；generic 行不接收 mcp state patch、跨 kind config update 返回 NotFound / API InvalidArgument。 |
| 模型 insert/update 的 Zod error semantics（`InboundWebhookModel.prepare/update/mergeState`） | 已实现 | App/API 将 `ValidationError` 映射 `InvalidArgument`，store 直接调用返回 `ErrInvalidInput`；错误消息不含 SQL/约束/绑定值；测试断言无 `SQL`/`inbound_webhooks` 泄漏与 invalid create 不落库。 |
| `genericWebhookIdentifierFromName` / `GENERIC_WEBHOOK_IDENTIFIER_PATTERN` / `uniqueGenericWebhookIdentifier` / `genericWebhookIdentifierOf`（`packages/types/src/inboundWebhook.ts`） | 已实现 | `core.GenericWebhookIdentifierFromName`（NFKD/去 combining/小写/非字母数字转 dash/≤48/CJK 回落 `webhook`）、`ValidateWebhookIdentifier`、`UniqueGenericWebhookIdentifier`（`-2`… 总长 ≤48）、`GenericWebhookIdentifierOf`（legacy 回落 `webhook-<id 前 8 位>`）；`CreateWithLimits` 在事务父行锁下查询同 agent generic 行并唯一化（显式 identifier 冲突同样加后缀）；Update 保留原 identifier；proto 暴露只读 `identifier`。core/store/API/并发测试覆盖。 |
| `InboundWebhookModel.update` config conflict CAS（stale edit → `CONFLICT`） | **延后** | 本次通过 `MergeInboundWebhookState` 的 `expect` 条件提供状态 CAS；config 全量替换的 stale-edit 冲突重试未扩展（不新增 proto 三态 expected_config，避免改动既有 Update 语义）；现有 API 以完整 config 替换，不静默合并旧配置。 |
| `pinnedTopic`（generic `topicMode=reuse` 的 topicId 必须属于创建者与 agent；非 reuse 丢弃）（`kinds/generic/service.ts`） | 已实现 | `app.validatePinnedTopic` + `store.ValidateTopicReference`；Create/Update 校验，非法返回 InvalidArgument，`topicMode != reuse` 删除 `topicId`；API 测试覆盖 workspace 跨作用域/跨 agent。 |
| `assertChannelDelivery` 语义：创建者 channel active member、agent active/unmuted member（或 direct channel 绑定）、channel/thread active 且未删、同 scope（`packages/business-server/src/channel/runDelivery.ts`、`apps/server/src/services/task/channelDelivery.ts` 注释） | 已实现（校验侧） | `store.ValidateChannelDelivery` 校验 frozen `channels`/`channel_members`/`channel_threads` 表；App Create/Update 对 `delivery` 和每条 `routes` 目标调用；失败统一 `InvalidArgument("channel delivery target is unavailable")`；真正投递/贴 Channel 与 gateway 留待后续。 |
| 路由数量/形状/去重与 `upsertRoute/removeRoute` 运行期（`kinds/generic/service.ts`、`routers/lambda/inboundWebhook.ts`） | 部分实现 | 路由数量 ≤20、id/instructions/channelId/threadId strict、route id 与 target 去重、channel 目标校验已实现（通过 Create/Update config）；独立 `UpsertRoute/RemoveRoute` RPC 未新增（本次以 config 整体替换持久化 routes，避免引入未要求的 route 管理 API）。 |
| `createWithLimits`（user 50 / topic 10 / workspace perMember 50 × active members，父行 `FOR UPDATE`，所有 kind/status 计数；`InboundWebhookLimitError` → rate_limited）（`models/inboundWebhook.ts`、`limits.ts`） | 已实现 | `store.CreateWithLimits` 在事务内锁 users/workspaces/topics 父行、统计全量行与活跃 workspace member、默认 50/10/50；App Create 走该路径；store sentinel 映射 App `RateLimited` → Connect `ResourceExhausted`；store 并发/边界与 API 49→50、9→10、99→100 边界测试覆盖。 |
| `reserveWake` / `releaseWake`（30 次 / 10 分钟窗口，过期重置，窗口 fence 释放、`GREATEST(0, count-1)`、不改 `updated_at`；`models/inboundWebhook.ts`） | 已实现 | `store.ReserveWake` 单条原子 UPDATE CASE + RETURNING；`store.ReleaseWake` 按 `wake_window_started_at` fence 扣减；App + 新 RPC `ReserveInboundWebhookWake` / `ReleaseInboundWebhookWake`（默认 30/600000ms、可选 limit/window_ms、clock 注入）；store/API 覆盖并发 2/3 成功、窗口过期重置、错误窗口/跨用户不生效、参数校验。 |
| `mergeState` / `mergeStateIf`（JSONB `||` 只合并提交键，kind 限制，nested deliveryStatus 未知字段剥离，CAS 区分缺失 vs 显式 null）（`models/inboundWebhook.ts`、`models/__tests__/inboundWebhook.test.ts`） | 已实现 | `store.MergeState/MergeStateIf` + `core` 解析；API `MergeInboundWebhookState`（`Expect` 用 `expect_absent` 比较 SQL NULL，`expected=NullValue` 比较 `jsonb 'null'`；`updated=false` 表示条件不成立）；store/API 覆盖并发无丢失、双写 CAS 仅一胜、缺失 vs null 三态、invalid patch 不落库。 |
| `updateIfStatus`、`recordDelivery`、`recordRunStarted`（status-guarded 运维状态写入）（`models/inboundWebhook.ts`） | **延后** | 属于维护/投递运行期状态机，依赖 receiver/sweep/waker；本次未新增对应 RPC，避免把未实现的后台流程暴露成半成品；`state` 合并已提供通用能力。 |
| `recordDelivery` 的 delivery 错误恢复集合、`wake_cap`/`insufficient_budget` 清理 | **延后** | 同上，投递与 wake 执行器未实现；配额计数与拒绝本身已可持久化验证，wake_cap 写入等随 waker 交付。 |
| `verifyInboundWebhook` / bearer token 常量时间比较 / `?key=`/Bearer 提取（`verification.ts`、`kinds/generic/token.ts`） | **延后** | 属于 HTTP receiver 鉴权入口；本次明确不实现 HTTP receiver，且 receiver 需要真实网络/网关装配。 |
| generic `parseBody`/`parseGenericDelivery`/`pickHeaders`/eventId 截断（`kinds/generic/delivery.ts`） | 已实现（纯规则） | `core.ParseGenericWebhookPayload` 覆盖 JSON/form/text/multipart 415、`?thread`/`X-Thread-Key` ≤200、敏感/infra header 过滤与 500 截断、query 剔除 `thread`/`key`、idempotency header 或 `sha256:`；不接 HTTP，仅纯解析与错误状态语义。 |
| `handleMcpEventDelivery` / `isVerificationEnvelope`（`kinds/mcpEvents/delivery.ts`） | 已实现（纯规则） | `core.ParseMCPEventEnvelope` 覆盖 verification challenge、pending 503、terminated 410、未知 control 200 ignore、特化 control `gap`/`terminated`、occurrence 校验、eventName 不匹配 410、invalid JSON/control/event；不接 HTTP receiver。 |
| `McpEventsWebhookState` onPersisted 副作用（cursor/truncated/remoteSubscriptionId state 合并） | 已实现能力，未接 receiver | `MergeInboundWebhookState` + nested 剥离/并发合并可承载；`onPersisted` HTTP 流程随 receiver 延后。 |
| `sendGenericWebhookTest` / `sendTest`、`listDeliveries`、`deliveries.ts`、payload retention/purge | **延后** | 任务明确排除测试调用、投递日志清理任务；`signals`/delivery log 查询与清理未实现。 |
| `lifecycle.removeInboundWebhook` / `scheduleRefreshByConnector` / `refreshByConnector` / `removeByConnector|Agent|Topics`、MCP teardown/refresh、maintenance backoff（`lifecycle.ts`、`maintenance.ts`、`kinds/mcpEvents/subscription.ts`） | **延后** | 维护调度/Sweep 与真实 MCP Events 握手/远端调用不在本次范围；删除保持既有硬删语义。 |
| `wakeClaim`（signal 行锁/lease/fencing/settle/decision）与 `waker` 运行编排（`wakeClaim.ts`、`waker.ts`） | **延后** | 依赖 `signals` ticketing、AgentRuntime/execAgent 与调度器；本次只持久化 webhook 自身的 wake 配额计数（`wake_count`/`wake_window_started_at`）。 |
| `items.inboundWebhookItems`（agent/topic/connector/channel/title 投影、canManage/canConfigure、routes/channel 可见性脱敏） | **部分延后 / 既有实现保留** | 既有 `List/Get` 返回 pub 安全列与 `identifier`；channel/agent/topic 标题联表投影与 route 私密性裁剪未扩展（本次无 channel/title 读取 RPC），已有 secret 不泄露契约保持。 |
| `manage.ts` 权限矩阵：creator 配置/轮换/测试；workspace owner/admin 暂停/删除/check；viewer 写拒绝；agent edit/use 权限 | 已实现（不含 check/test） | 既有 Create/Update/Delete/Rotate + 新 Merge/Reserve/Release 均经 `contextScope(requireWrite=true)`，viewer 拒绝；配置/轮换仅 creator；owner/admin 管理状态/删除（既有测试）；新增 RPC 的 viewer/非成员/跨 workspace 拒绝在 API 测试覆盖。 |
| `manage.ts` `deliveryTargets`（列出可投递 channel/thread） | **延后** | 未新增 `ListInboundWebhookDeliveryTargets` RPC；目标校验已覆盖，列表投影留待 UI/edge 批次。 |
| `workspaceAuditLog` 写入（`manage.ts` / `mcpEvents/service.ts`） | **延后** | workspace audit log 装配不在本次运行期规则范围；README 缺口保留。 |
| Redis `claimCheck` 30 秒 check cooldown、`claimWakeWindow` 调度防抖 | **延后** | 依赖 Redis 领域与 check/scheduler 入口；本次不新增 check RPC，避免半接 Redis 状态。 |
| `genericWebhookEndpoint`（APP_URL 拼接调用 URL）、`GenericWebhookSource`/`routeGrant`/`webhookRouteDigest`/`wakePrompt`/`buildWebhookRoutesInstruction` | **延后** | 属于 receiver/gateway/AgentRuntime prompt 构造；本次只持久化 config/state/identifier，不生成实际调用 URL（无对外路由）。 |
| `McpEventsService` 完整订阅流程（listEventTypes/subscribeEvent/listSubscriptions、AJV arguments 校验、connector 账号/能力/事件列表、远端 subscribe/teardown、dedupeKey identity、limit_reached 映射、channel origin） | **延后** | 真实外部 MCP 调用与 HTTP 回调不在本次范围；冻结 schema 仅持久化校验后的 config/state/verification 与配额。 |
| `featureGate.isWebhookEnabled` / `scheduleInboundWebhookSweep` / `sweep.ts` | **延后** | 运行期 feature flag 与 sweep/维护调度不属于持久化规则；无外部网络/调度器。 |
| `device fixed-agent binding`（`agents.agency_config` 阻断删除/降级 private） | **延后（既有缺口）** | 与 inbound webhook 运行期规则无关，仍记录在 README 缺口。 |

## 4. 验收命令原始输出

以下在实现 commit `f9a3464eee838c48dbc9e2d6ff55220a1171bab6` 上执行（证据原文件位于
`/home/hardy/Workspace/LobeHub/LOBE-811-evidence/`）。

### 4.1 `go test -p 1 -count=1 ./internal/domain/integration/...`（exit 0）

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/integration	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/api	21.179s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/integration/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp	0.091s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/store	27.897s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools	0.050s
ok  	github.com/hardy-one/lobehub-native/internal/domain/integration/tools/wiring	17.326s
TEST_EXIT=0
```

### 4.2 `go vet ./internal/domain/integration/...`（exit 0）

```text
command: go vet ./internal/domain/integration/...
output: (empty)
VET_EXIT=0
```

### 4.3 `golangci-lint run ./internal/domain/integration/...`（exit 0）

```text
0 issues.
LINT_EXIT=0
```

### 4.4 双构建（exit 0）

```text
command: go build ./...
output: (empty)
BUILD_EXIT=0

command: CGO_ENABLED=0 go build ./...
output: (empty)
BUILD_CGO0_EXIT=0
```

### 4.5 `make gen-check`（exit 0）

```text
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

（`gen/go`、`gen/ts`、`gen/rust` 与本 proto 一致，无未提交生成物差异；临时 PG 库由
`pgtest` 在测试结束 DROP 并检查残留，未触碰 `lobechat_test_hl`。）

## 5. 测试覆盖摘要

- `core/inbound_webhook_rules_test.go`：identifier 名称生成（ASCII/符号/重音/CJK/截断）、
  pattern/长度、冲突后缀与 48 上限、legacy fallback；generic/mcp config strict 成功失败、
  delivery/routes 限制与去重、state strict 与 nested 剥离/ISO、verification scheme、kind
  解析与 state field/expectation 辅助。
- `core/inbound_webhook_payload_test.go`：generic JSON/form/text/multipart、header
  敏感/infra 过滤与截断、query 保留/剔除、thread key 200、idempotency/sha256 eventId；
  mcp verification/pending/terminated/unknown control/gap/terminated/occurrence 校验与
  eventName mismatch/错误状态语义。
- `store/inbound_webhook_rules_store_test.go`：per-kind insert/update 校验与 cross-kind
  config 拒绝；identifier 事务内唯一化与并发；user/topic/workspace 配额边界、deleting
  计数、active member 变化、并发 create 配额与唯一 identifier；wake reserve/release/
  window 过期/并发/跨用户/错误窗口/不低于 0；state 并发 merge、nested 剥离、invalid
  patch、CAS 缺失/null、generic state 限制；channel/thread/agent/muted/archived/deleted/
  cross-scope/direct channel 校验。
- `api/inbound_webhook_rules_handler_test.go`：9 个 RPC 未认证/anonymous/nil DB 统一
  错误；per-kind 默认值与无效 config/verification/identifier/pinned topic 拒绝且不落库；
  MCP 仅改名/清空名回 eventName/拒绝其他更新/rotate 拒绝；identifier 唯一化与 rename/
  update 保持；channel delivery/routes 成功与各类失败（含错误脱敏）；create limit
  user/topic/workspace 100 边界与 `ResourceExhausted` 文案；state merge 成功/非法/
  权限/并发/CAS 缺失 vs null/secret 不泄露；wake 配额/释放/过期/并发/参数校验；
  workspace viewer/非成员/跨 workspace 权限与作用域。
- 既有 `inbound_webhook_handler_test.go` 与 `inbound_webhook_store_test.go` 保留并更新
  valid per-kind payload，覆盖 secret 只在 Create/Rotate 返回、密文落库与既有生命周期。

## 6. 未实现项（明确延后及原因）

- HTTP receiver 路由与鉴权（Bearer/`?key=`、standard webhooks 验签、HTTP ack 响应、
  receiver 错误映射）；按任务明确排除，本次仅交付纯 payload 解析/core 规则与持久化规则。
- gateway 投递/重试、测试调用 `sendTest`、维护调度/sweep/stale pending、投递日志
  `listDeliveries` 与 payload retention/清理任务、真实外部平台/MCP Events 远端
  subscribe/unsubscribe/refresh 与真实 channel 消息投递。
- Redis check cooldown/调度防抖、`updateIfStatus`/`recordDelivery`/`recordRunStarted`
  等维护/投递状态写入、workspace audit log 写入、`deliveryTargets`/`upsertRoute`/
  `removeRoute` 独立 RPC、config 全量替换的 stale-edit `expectedConfig` 冲突检测。
- 不新增表或迁移；不修改既有 Node 源码与 `packages/**`；未接 edge/cmd 装配。
