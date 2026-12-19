# L3 agent 域 A 交付报告（LOBE-738，粗粒度）

## 1. 基线与范围

- 行为基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准
  `5270b46b30a`，Node/TS 语义参照）。
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`6fca2da28edb95bc89bcf98ca4ced27b75566607`
  （`git rev-parse HEAD` 已确认并记录）
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-agent-core`
- 本任务分支：`refactor/native-layer3-agent-core`
- 功能交付提交 SHA：`f60dd46b1dbec97fb65ecadaefab15c50fdf9056`
  （`✨ feat(agent): add Agent and AgentAccount PostgreSQL stores and ConnectRPC API (LOBE-738)`，
  gitmoji，未 push；本报告由后续 docs 提交补充验证原始输出）。

本任务交付 agent 限界上下文第一批真实能力：`public.agents` 与
`public.agent_accounts` 的 PostgreSQL store、纯规则 core、app 编排、AgentService
ConnectRPC API 与真实 PG 测试。不修改其他域既有行为、Node 源码、`packages/**` 或
数据库迁移。

## 2. 交付文件

- `proto/lobehub/v1/agent/agent.proto`：`AgentService` 16 个 unary RPC（10 Agent +
  6 AgentAccount），tri-state `NullableString` / `NullableBool` /
  `NullableStringList` / `NullableValue`，`Agent` / `AgentAccount` /
  `AgentAccountCapabilities` / `AgentAccountCredentialHint` 消息与 5 个枚举。
- 生成物：`gen/go/lobehub/v1/agent/{agent.pb.go,agent_grpc.pb.go}`、
  `gen/go/lobehub/v1/agent/agentv1connect/agent.connect.go`、
  `gen/rust/lobehub/v1/agent/{lobehub.v1.agent.rs,lobehub.v1.agent.tonic.rs}`、
  `gen/ts/lobehub/v1/agent/{agent_pb.ts,agent_connect.ts}`。
- `internal/domain/agent/core/{rules.go,account.go,rules_test.go,README.md}`。
- `internal/domain/agent/store/{db.go,errors.go,records.go,agent_store.go,agent_account_store.go,agent_store_test.go,agent_account_store_test.go,fixtures_test.go,main_test.go,README.md}`。
- `internal/domain/agent/app/{actor.go,errors.go,ids.go,keyvault_cipher.go,agent_service.go,account_service.go,app_test.go,README.md}`。
- `internal/domain/agent/api/{support.go,errors.go,enums.go,mapping.go,agent_handler.go,account_handler.go,agent_handler_test.go,account_handler_test.go,support_test.go,fixtures_test.go,main_test.go,README.md}`。
- `internal/domain/agent/{ports.go,README.md}`、`internal/domain/agent/internal/pgtest/pgtest.go`。
- 本报告：`docs/development/native-layer3-agent-core-report.md`。

## 3. 基线 file:line 映射

| 基线路径 | 语义 | 本层实现 |
| --- | --- | --- |
| `packages/database/src/models/agent/create.ts:21-68` | `stripReservedSlug` / `create`（slug 保留、默认布局、workspace payload） | `app/agent_service.go` CreateAgent + `store/agent_store.go` Create |
| `packages/database/src/models/agent/update.ts:82-135` | `IMMUTABLE_AGENT_FIELDS`、`stripImmutableFields`、`AGENT_SLUG_PATTERN` | `core/rules.go` slug/长度规则 + `app/agent_service.go` UpdateAgent（不可变列不在 patch 中） |
| `packages/database/src/models/agent/update.ts:136-153` | `update` | `app/agent_service.go` UpdateAgent + `store/agent_store.go` Update（三态粗粒度替换） |
| `packages/database/src/models/agent/update.ts:244-292` | `setVisibility`（ownership 作用域写、清 group） | `app/agent_service.go` SetAgentVisibility（创建者/workspace/内置校验）+ `store/agent_store.go` SetVisibility |
| `packages/database/src/models/agent/update.ts:294-570` | `updateConfig` 深度 merge/params/设备与执行目标/pin 并发保护 | 仅实现粗粒度 JSON 替换子集（见 §4） |
| `packages/database/src/models/agent/update.ts:582-616` | `updateSlug`（invalid/builtin/reserved/taken） | `app/agent_service.go` UpdateAgentSlug + `store/agent_store.go` RenameSlug + `api/agent_handler.go` |
| `packages/database/src/models/agent/list.ts:159-300` | `buildQueryAgentsWhere` / `queryAgents` / `countAgents` | `store/agent_store.go` buildListWhere/List/Count + `app/agent_service.go` ListAgents/CountAgents |
| `packages/database/src/models/agent/index.ts:166-186` | `getAgentConfigById` / `getAgentConfig`（id 或 slug） | `app/agent_service.go` GetAgent + ResolveAgentIdBySlug；`store/agent_store.go` GetByID/ResolveIDBySlug |
| `packages/database/src/models/agent/find.ts:318-330` | `resolveIdBySlug`（trim/空返回 null） | `store/agent_store.go` ResolveIDBySlug + `api` response `found=false` |
| `packages/database/src/models/agent/trash.ts:19-61,64-100` | `softDelete` / `restore` / `findTrashedByIds` / `lockTrashedForPurge` / `purge` | `store/agent_store.go` SoftDelete/GetTrashedByID/Restore；`app` DeleteAgent/RestoreAgent；未实现 purge/lock |
| `packages/database/src/models/agent/context.ts:83-106`（ownership/trashScope） | 作用域谓词 | `store/agent_store.go` scopeConditions + `store/agent_account_store.go` accountScopeConditions |
| `packages/database/src/utils/workspace.ts:88-206` | `buildWorkspaceWhere` / `normalizeWorkspaceId` / `buildWorkspacePayload` | `store/db.go` normalizeWorkspaceID + `store/agent_store.go` scopeConditions + `store/agent_account_store.go` |
| `packages/database/src/utils/agent-access.ts:15-70` | `agentUsableBy` / `assertAgentUsableBy` | `store/agent_account_store.go` accountScopeConditions 的 EXISTS agents 谓词（可见性 + 未软删） |
| `packages/database/src/schemas/agent.ts:37-136` + `_helpers.ts:36-56` | `agents` 列定义、softDeleteColumns、timestamps | `store/agent_store.go` agentColumns/scanAgent/Create（对齐 `db/schema.sql:1278-1321`） |
| `packages/database/src/models/agentAccount.ts:128-267` | `AgentAccountModel.create` / `update` / `setCredential` / `revoke` | `store/agent_account_store.go` CreateAccount/UpdateAccount/SetCredential/RevokeAccount + `app/account_service.go` + `api/account_handler.go` |
| `packages/database/src/models/agentAccount.ts:269-315` | `query`（agentId/kind/provider/liveOnly）与 `findById` | `store/agent_account_store.go` ListAccounts/GetAccount + `app/account_service.go` |
| `packages/database/src/models/agentAccount.ts:317-340` | `getCredential`（唯一解密读取） | `store/agent_account_store.go` GetCredentialCiphertext（仅密文 scoped 内部读取；无 API 解密 RPC） |
| `packages/database/src/models/agentAccount.ts:345-451` | `findByRoutingKey` / `isRoutingKeyHeld` / `findByIdUnscoped` / `findForInboundVerification` | 未实现（inbound 无作用域路由不在范围）；routing key 唯一冲突由 partial unique index 覆盖 |
| `packages/database/src/schemas/agentAccount.ts:37-114` + `migrations/0173`, `0177` | `agent_accounts` 列、FK cascade、partial unique indexes | `store/agent_account_store.go` agentAccountColumns/scan（对齐 `db/schema.sql:354-373`；scope 过滤软删 agent 等价于 cascade 不可见） |
| `apps/server/src/routers/lambda/agent/{lifecycle,config,visibility,routing}.ts` | `createAgent:126`、`queryAgents:314`、`countAgents:105`、`removeAgent:335`、`getAgentConfigById:144`、`updateAgentConfig:313`、`publish/setVisibility:54/102`、`resolveAgentIdBySlug:28`、`updateAgentSlug:68` 等 | `api/agent_handler.go` 同名语义 RPC（`RemoveAgent` 粗化为软删 `DeleteAgent` + `RestoreAgent`） |
| `apps/server/src/routers/lambda/agentAccount.ts:423-587` | `list/get/create/update/setCredential/revoke` + email/inbox 双挂载 | `api/account_handler.go` 6 个账号 RPC（credential 写作 `SetAgentAccountCredential`）；email/inbox 未实现 |
| `apps/server/src/services/agentIdentity/index.ts:167-215,316-390` | `create`（capabilities 必填、status active）/`provision`/`update`/`setCredential`/`revoke` | `app/account_service.go` CreateAgentAccount/UpdateAgentAccount/SetAgentAccountCredential/RevokeAgentAccount；provision 未实现 |
| `db/schema.sql:1278-1321`（agents）、`:354-373`（agent_accounts） | 表结构 | store 显式列清单与扫描 |
| `db/schema.sql:8806,8813,10328,10335` | partial unique indexes | `store/errors.go` conflictSentinels 映射 |

## 4. 差异与已知缺口

1. **范围外**：不实现 AgentRuntime/会话执行/消息编排/Cron/Transfer Job/workflow，
   不接 LLM/工具/MCP，不接 edge 路由与 `cmd` 装配。
2. **Agent 未实现 RPC/路径**：`TransferAgent`/`TransferAgents`/
   `transferAgentOwnership`（跨聚合 cascade 与 transfer job）、`DuplicateAgent`、
   `CreateAgentOnly`、`AddPlatformAgent`/`ListPlatformAgents`、`GetBuiltinAgent`
   自动建行、知识库/files 挂载、`RankAgents`、`QueryBoundToDevice`、
   `GetDeleteImpact`、`GetGroupMembershipImpact`、`updateAgentPinned`、编辑锁。
3. **UpdateAgent 粗粒度**：JSON 字段整体替换，不做 `updateConfig` 深度 merge；不处理
   params 的 undefined 删除语义、legacy chatConfig graph 迁移、AgentBuilder 受保护
   字段拒绝、inbox 异构模型清理、设备绑定与固定执行目标校验、rename 通知/direct
   channel。
4. **权限粗粒度**：未接 `resource_permissions` / `agent:update` 等 workspace 权限码；
   规则为“创建者或 workspace owner/admin（仅可见行），viewer 写拒绝”；未实现 admin
   覆盖删除的确认字段、删除他人会话影响拦截、`acknowledgeForeignContent`、team pin
   释放、可见性切换时 session group visibility 重挂。
5. **ListAgents 差异**：返回完整 Agent 行（基线 `queryAgents` 精简投影并做 inbox
   normalization/heteroType/isInbox）；不支持 createdAt range 过滤与 `rankAgents`；
   `include_virtual=true` 时行为较宽松（不再单独约束 inbox）。
6. **软删范围**：仅 stamp `agents` 行（`deleted_at`/`is_deleted`），不级联
   sessions/topics/messages/tasks/agent spaces；无 purge/hard delete API 与回收站
   列表 RPC；restore 先读 trashed 行做权限校验。
7. **AgentAccount 缺口**：无 provider 注册表 `provision`（不拒绝 managed provider、
   不自动推断 capabilities）；无 managed provider 的 metadata 写保护、wake settings
   zod schema 校验；无 email/inbox RPC、provider send/release、inbound 无作用域路由
   查询（`findByRoutingKey`/`isRoutingKeyHeld`/`findByIdUnscoped`/
   `findForInboundVerification`）；无 `getCredential` 解密 API（store 仅保留 scoped
   `GetCredentialCiphertext`）；不写 resource permissions；`RevokeAgentAccount` 不调用
   provider release。
8. **迁移与既有代码**：未新增数据库迁移，直接使用 `db/schema.sql` 现有表；未修改
   Node 源码、`packages/**`、其他域既有行为。

## 5. 验证命令与预期原始结果

```bash
go test -p 1 -count=1 ./internal/domain/agent/...
go vet ./internal/domain/agent/...
golangci-lint run ./internal/domain/agent/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

真实 PG 测试临时库前缀 `lobe_native_agent_store_*` / `lobe_native_agent_api_*`，
TestMain 结束 `DROP DATABASE ... WITH (FORCE)` 并检查本 run 无残留，不触碰
`lobechat_test_hl`。功能提交 SHA 为 `f60dd46b1dbec97fb65ecadaefab15c50fdf9056`，原始输出见下。


## 6. 验证原始输出

```text
$ go test -p 1 -count=1 ./internal/domain/agent/...
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	6.678s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.002s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	6.338s

$ go vet ./internal/domain/agent/...
go vet exit 0

$ golangci-lint run ./internal/domain/agent/...
0 issues.
golangci-lint exit 0

$ go build ./...
go build exit 0

$ CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go build exit 0

$ make gen-check
cd proto && buf generate
sqlc generate
make gen-check exit 0
```

临时库残留核对（临时库均由 TestMain `DROP DATABASE ... WITH (FORCE)` 清理）：

```text
$ docker exec lobe-postgres psql -U postgres -Atc \
    "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_agent_%' ORDER BY 1"
(无输出，0 行)
```

工作区状态（docs 提交前功能提交）：

```text
$ git status --short
(无输出)
$ git rev-parse HEAD
f60dd46b1dbec97fb65ecadaefab15c50fdf9056
```
