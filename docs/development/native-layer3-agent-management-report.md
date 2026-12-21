# L3 agent 域 G：Agent 管理收尾交付报告（LOBE-817）

## 1. 基线、工作区与提交

- 行为基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准
  `5270b46b30a`，Node/TS 语义参照）。
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 主线分支：`refactor/native-backend`
- 任务启动基线 SHA：`2466f136fd2a4405d9f758618c5897960b7c7a5e`
  （任务开始时 `git rev-parse HEAD` 确认）。
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-agent-management-ab`
- 本任务分支：`refactor/native-layer3-agent-management-ab`
- 实现提交 SHA：`1a2aa7d765a892b26b5902d80529854758910444`
  （`✨ feat(agent): complete agent management closure and ownership handover (LOBE-817)`，
  gitmoji，未 push；包含 proto 生成物、store/app/api、真实 PG 测试与 README 更新）。
- 本报告由后续 docs-only gitmoji 提交加入；分支最终 HEAD 以任务评论与
  `git rev-parse HEAD` 为准。

## 2. 交付范围

本任务补齐 native agent 域「差异与未实现范围」中不依赖 AgentRuntime / LLM /
外部服务 / gateway 的管理缺口：

- `UpdateAgent` 对齐基线 `AgentModel.updateConfig`：JSON 深度合并、数组替换、
  `profile` 整体替换、`params` 浅合并与 `undefined` 删除（proto 用
  `params_delete_keys` 表达）、显式 null 禁用、`agencyConfig` API binding 脱敏、
  legacy `chatConfig.graph` 迁移、inbox 异构 provider/model 清理、`agent-builder`
  受保护字段整次拒绝、platform agent 定义锁定字段剥离、`systemRole` 单独写清空
  `editorData`、`workingDirByDevice` 按 `replace_working_dir_device_ids` 整项替换。
- 同 workspace ownership handover：`TransferAgent(target_member_id)` 创建 pending
  `resource_transfer_requests`；`TransferAgentOwnership(request_id)` 原子接受并改写
  ownership（含 recipient/authority 校验、TTL/陈旧/冲突/守卫、设备绑定清洗、
  cron/bot 重归属+禁用、private agent 的 group/project/task 解绑）。
- `GetBuiltinAgent` 自动建行（含 persist 配置刷新与 legacy session inbox 迁移）、
  `CreateAgentOnly`（事务创建 + 入群 + 默认权限）、`AddPlatformAgent` /
  `ListPlatformAgents`（开源构建空目录，可注入目录）、`RankAgents`、
  `GetAgentDeleteImpact`、`GetGroupMembershipImpact`、`UpdateAgentPinned`、
  `QueryAgentsBoundToDevice`（只读候选查询）。
- 细粒度权限接入：新增 `app/access.go`，复用 `identity.PermissionEvaluator` 读取
  `resource_permissions`（general access + collaborator grant）与 workspace RBAC
  （内置角色矩阵 + 全局 RBAC 授权）；新管理 RPC 使用该判定，既有 CRUD 叠加 RBAC
  能力上限；`SetAgentVisibility` / `CreateAgent` / `DuplicateAgent` /
  `CreateAgentOnly` / `AddPlatformAgent` / `TransferAgents` 同步维护 public/private
  的 `resource_permissions` 行。

## 3. 基线能力逐项映射（`apps/server/src/routers/lambda/agent*`）

### 3.1 `agent/` 路由 41 个 procedure

| 基线 procedure | 状态 | 本层实现/延后原因 |
| --- | --- | --- |
| `createAgent` | 已实现（兼容增强） | `CreateAgent`；新增 `agent:create` RBAC 上限、workspace public 默认 `resource_permissions` edit、`sanitizeAgentApiConfig`。 |
| `getAgentConfigById` | 部分实现 | `GetAgent` 返回行；`DEFAULT_AGENT_CONFIG`/server/user 默认模型分层、welcome Redis、profile 脱敏延后（依赖用户设置/运行时）。 |
| `getAgentConfig` | 延后 | session/reference resolve、默认配置分层、welcome Redis 属于会话解析/运行时，不在本任务勾选清单。 |
| `getBuiltinAgent` | 已实现（建行） | 自动建 virtual 行、persist model/provider/chatConfig、legacy session inbox 迁移、inbox title/avatar 归一化；默认配置分层/builtin avatar fallback 延后。 |
| `updateAgentConfig` | 已实现（核心语义） | `UpdateAgent` 深度合并/params 删除/受保护字段/API 脱敏/legacy graph 迁移/inbox 清理/platform 锁定字段/editorData 清理；设备绑定/fixed target 校验、subagent reasoning effort、share model 锁、edit lock 延后。 |
| `updateAgentSlug` | 已实现（兼容增强） | `UpdateAgentSlug`；新增 `agent:update` RBAC 上限，结果契约不变。 |
| `setAgentVisibility` | 已实现（兼容增强） | `SetAgentVisibility`；新增 `agent:update` 上限与 `resource_permissions` 同步；private connector 绑定、task/group demotion 守卫、team pin 释放、session group visibility 重挂延后。 |
| `publishAgentToWorkspace` | 已实现（经 `SetAgentVisibility`） | 复用可见性切换与权限同步；team pin 必须走 `UpdateAgentPinned`，private connector/team pin 释放守卫延后。 |
| `removeAgent` | 已实现（兼容增强） | `DeleteAgent` 软删进回收站、builtin 保护、creator/owner/admin；新增 `agent:delete` RBAC 上限与 pending handover 取消；`acknowledgeForeignContent`/`acknowledgeOtherCreator` 双重确认与通知延后。 |
| `createAgentOnly` | 已实现 | `CreateAgentOnly` 单事务创建 agent + `chat_groups_agents`（assistant/order 0）+ 默认权限；workspace 先判 `agentGroup` edit ACL。 |
| `duplicateAgent` | 已实现（兼容增强） | `DuplicateAgent`；新增 `agent:fork` RBAC 上限与默认权限；无 async copy job / 会话历史复制。 |
| `addPlatformAgent` | 已实现 | `AddPlatformAgent` 幂等建行、目录注入、默认权限、冲突/NotFound；`platform:writer` 等定义锁定读路径、builtin skill 转换延后。 |
| `listPlatformAgents` | 已实现 | `ListPlatformAgents`；开源构建空目录（与基线 `packages/business-server/src/platformAgents.ts` 一致）。 |
| `getAgentDeleteImpact` | 已实现 | `GetAgentDeleteImpact`；personal 零影响，workspace 按 delete/manage authority 与 foreign topic/comment/message 计数。 |
| `getGroupMembershipImpact` | 已实现 | `GetGroupMembershipImpact`；visible agent 过滤、blocked/leaving、隐藏群隐藏 group 身份。 |
| `rankAgents` | 已实现 | `RankAgents`；非 share-visitor live topic 计数、inbox 包含/其他 virtual 排除、limit 0..50。 |
| `queryAgents` | 已实现（经 `ListAgents`） | 现有 `ListAgents`；精简投影/inbox normalization/heteroType/isInbox、createdAt range 仍与基线有差异（README 已记录）。 |
| `countAgents` | 已实现（既有） | 现有 `CountAgents`。 |
| `updateAgentPinned` | 已实现 | `UpdateAgentPinned`；public workspace row 要求 `agent:update:all`，private/personal 按 visibility scope。 |
| `resolveAgentIdBySlug` | 已实现（既有） | 现有 `ResolveAgentIdBySlug`。 |
| `resolveAgentRoute` | 延后 | 旧客户端兼容 route 解析（slug 含 `_` 直接当 id），非持久化管理能力。 |
| `checkByMarketIdentifier` | 延后 | marketplace/import 查询，本任务无 marketplace 运行链路。 |
| `getAgentByMarketIdentifier` | 延后 | 同上，marketplace import 链路。 |
| `getAgentByForkedFromIdentifier` | 延后 | fork provenance / marketplace clone 链路。 |
| `getTransferJobStatus` | 延后 | 无异步 transfer history backfill job（仅保留 pending job 守卫）。 |
| `prioritizeTransferTopic` | 延后 | 同上，依赖 transfer job 队列。 |
| `transferAgent` | 已实现（兼容增强） | 既有跨 scope 迁移 + `target_member_id` pending request；异步 backfill job、通知、invalidating identity 状态由后续能力承担。 |
| `transferAgents` | 已实现（兼容增强） | 既有批量迁移 + RBAC 上限 + 源 workspace pending handover 取消。 |
| `acquireAgentLock` | 延后 | 编辑锁依赖 Redis lease 与 resource events，非本任务范围。 |
| `getAgentLock` | 延后 | 同上。 |
| `releaseAgentLock` | 延后 | 同上。 |
| `getPluginAgentModes` | 延后 | plugin mode 存储/查询不在本任务清单。 |
| `setPluginMode` | 延后 | plugin mode 写入不在本任务清单。 |
| `updateAgentExecutionTarget` | 延后 | 共享执行目标/设备校验依赖 devices 与运行链路，任务明确延后。 |
| `getKnowledgeBasesAndFiles` | 延后 | 知识库/文件挂载不在本任务清单。 |
| `createAgentFiles` | 延后 | 同上。 |
| `createAgentKnowledgeBase` | 延后 | 同上。 |
| `deleteAgentFile` | 延后 | 同上。 |
| `deleteAgentKnowledgeBase` | 延后 | 同上。 |
| `toggleFile` | 延后 | 同上。 |
| `toggleKnowledgeBase` | 延后 | 同上。 |

### 3.2 基线模型/服务能力与相邻 `agent*` 路由

| 基线能力 | 状态 | 说明 |
| --- | --- | --- |
| `AgentModel.updateConfig`（`packages/database/src/models/agent/update.ts`） | 已实现（无运行时部分） | `app/agent_update.go` + `core/merge.go` 覆盖合并/删除/迁移/保护/脱敏；设备校验、subagent reasoning effort、share model 锁延后。 |
| `AgentModel.getBuiltinAgent` | 已实现（建行） | `store.CreateIfAbsent` + `MigrateLegacyInboxAgent`；默认配置合成延后。 |
| `AgentModel.transferAgentOwnership` | 已实现（核心 handover） | `store.CreateOwnershipTransferRequest` + `AcceptOwnershipTransfer`；labels/quota/spaces/knowledge mounts/connectors/expertise/documents 跨域 rehome 与通知延后。 |
| `AgentModel.getDeleteImpact` | 已实现 | `store.GetDeleteImpact` + app 权限判定。 |
| `AgentModel.getGroupMembershipImpact` | 已实现 | `store.GetGroupMembershipImpact`。 |
| `AgentModel.rank` | 已实现 | `store.RankAgents`。 |
| `AgentModel.queryBoundToDevice` | 已实现（只读候选） | `store.QueryAgentsBoundToDevice`；调用者 device override 有效目标合成延后。 |
| `AgentModel.updatePinned` / `pinned` 列 | 已实现 | `UpdateAgent` 的 `Pinned` patch + `UpdateAgentPinned` RPC。 |
| 权限服务 `resourcePermission` / workspace RBAC | 已实现（新管理路径 + 既有 CRUD 上限） | `app/access.go` + `identity.PermissionEvaluator`；account/share/document/label 等既有子域仍保留原粗粒度策略，不在本任务扩展。 |
| `agentAccount.ts` | 既有实现 | 6 个 AgentAccount RPC 已由 LOBE-738 交付；provider registry provisioning、wake settings、inbound/query/decrypt 仍延后。 |
| `agentGroup/**`、`agentLabel.ts`、`agentDocument/**`、`agentQuota.ts`、`agentEvalExternal.ts`、`agentSkills.ts`、`agentBotProvider*`、`agentNotify.ts`、`agentSignal.ts`、`agentInbox.ts`、`agentSteerQueue.ts`、`agentTrace.ts` | 非本任务范围 / 既有批次 | 分别由 LOBE-738/747/761/768/775/782 或依赖 AgentRuntime、外部渠道、通知、LLM 的后续批次覆盖；本任务未修改其行为。 |

## 4. 实现与测试落点

- `proto/lobehub/v1/agent/agent.proto`：`AgentService` 23 → 33 RPC；新增 10 个管理
  RPC 与 `UpdateAgent` / `TransferAgent` 向后兼容字段；`make gen` 生成 Go/TS/Rust
  并提交。
- `internal/domain/agent/core/`：`merge.go`（DeepMergeJSON、API binding 脱敏、
  heterogeneous model 判定）、`builtin.go`（14 个 builtin persist 配置 + inbox 默认
  身份）、`platform.go`（platform id/slug 校验）、`rules.go`。
- `internal/domain/agent/store/`：`agent_manage_store.go`（权限 upsert/remove、
  builtin/legacy inbox、rank、delete impact、group impact、device query、
  CreateAgentOnly）、`agent_ownership_store.go`（pending request 创建/查询/接受、
  事务交接与守卫）、`agent_store.go` / `records.go` / `agent_transfer_store.go` /
  `agent_trash_store.go` / `errors.go`。
- `internal/domain/agent/app/`：`access.go`（identity evaluator + RBAC/resource
  permissions 读取）、`agent_update.go`（UpdateAgent 深度合并语义）、
  `agent_management_service.go`（新管理能力 + ownership flow）、既有 service 的
  RBAC/权限同步增强。
- `internal/domain/agent/api/`：`agent_handler.go`（10 个新 RPC + 兼容字段）、
  `mapping.go`、`support.go`（platform catalog option）。
- 真实 PG 测试：
  - `core/merge_test.go`：合并/替换/null、API binding 脱敏、builtin persist 模板隔离、
    platform slug/hetero model 判定。
  - `store/agent_management_store_test.go`：rank、delete impact、group impact、
    pinned、bound-to-device、create only 事务、builtin/legacy inbox、ownership
    request + handover（成功/重复/过期/陈旧/recipient/viewer/share/job guard/
    private 解绑/设备清洗/cron+bot 重归属）。
  - `api/agent_management_handler_test.go` / `api/agent_management_flow_test.go`：
    UpdateAgent 合并/删除/迁移/保护/清洗、pinned 权限、builtin 自动建行与 legacy
    inbox、platform 目录与幂等、create only + ACL/回滚、rank/delete/group impact、
    bound-to-device、ownership pending/accept/stale/expired/share guard/authority
    重校验、visibility 与 resource_permissions 同步；以及
    missing actor/anonymous/nil DB 统一矩阵。
- README：`internal/domain/agent/README.md`（主「差异与未实现范围」）、
  `api/README.md`、`app/README.md`、`store/README.md` 同步。

## 5. 门禁原始输出

执行环境（任务指定 PATH）：

```bash
export PATH="/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/.tools/cargo/bin:/home/hardy/Workspace/LobeHub/lobehub-native-rewrite/tools/ts/node_modules/.bin:$PATH"
```

### 5.1 `go test -p 1 -count=1 ./internal/domain/agent/...`

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/agent	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/api	53.060s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/app	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/core	0.004s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/internal/pgtest	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/agent/store	60.623s
?   	github.com/hardy-one/lobehub-native/internal/domain/agent/wiring	[no test files]
```

退出码：`0`。

### 5.2 `go vet ./internal/domain/agent/...`

```text
（无 stdout/stderr 输出）
```

退出码：`0`。

### 5.3 `golangci-lint run ./internal/domain/agent/...`

```text
0 issues.
```

退出码：`0`。

### 5.4 `go build ./...`

```text
（无 stdout/stderr 输出）
```

退出码：`0`。

### 5.5 `CGO_ENABLED=0 go build ./...`

```text
（无 stdout/stderr 输出）
```

退出码：`0`。

### 5.6 `make gen-check`

```text
cd proto && buf generate
sqlc generate
```

退出码：`0`。

## 6. 未实现 / 延后清单

- **UpdateAgent**：设备绑定校验与 fixed execution target 校验（依赖 devices 与
  共享执行目标策略）；subagent legacy reasoning effort 的 model-bank 数据迁移；
  shared-agent model allowlist 锁；edit lock（Redis）；rename 通知/渠道 direct
  channel；`workingDirByDevice` 中 undefined 删除（proto JSON 无法表达，已由
  `replace_working_dir_device_ids` 覆盖整项替换语义）。
- **GetBuiltinAgent**：`DEFAULT_AGENT_CONFIG` / server / user 默认模型分层合成、
  builtin avatar branding fallback、welcome Redis 合并。
- **Ownership handover**：labels/quota bindings/spaces/knowledge mounts/
  connectors/expertise/documents 的跨域 rehome；通知与渠道投递；identity 通用
  `ApproveTransferRequest` 仍只迁状态（agent 交接需走 `TransferAgentOwnership`）；
  async transfer history backfill job。
- **Platform agent**：`skills` 到 builtin skill 的 `{identifier, mode:'auto'}`
  转换；部署目录默认仍为空（开源构建与基线一致）。
- **Device query**：`queryBoundToDevice` 只返回候选行；workspace user settings 的
  per-agent device override 合并与有效目标判定由后续设备/运行时层负责。
- **权限**：新管理路径已接入 `resource_permissions` + workspace RBAC，既有
  agentAccount/document/share/label 等子域仍保留原粗粒度策略；admin 删除双重
  确认、`acknowledgeForeignContent`、team pin 从 private 发布时的个人 pin 列表
  释放、visibility 切换的 session group visibility 重挂、private connector
  绑定守卫。
- **基线其余 procedure**：编辑锁、知识库/文件挂载、plugin mode、async transfer
  job 查询/优先、marketplace/fork 查询、session resolve/default config 合成、
  `updateAgentExecutionTarget`、`resolveAgentRoute` 等均按第 3 节表格延后。

## 7. 仓库与数据库卫生

- 所有代码与生成物在 `refactor/native-layer3-agent-management-ab` 分支的独立
  worktree 完成，未改写主线 `lobehub-native-rewrite`（HEAD 仍为基线
  `2466f136fd2a4405d9f758618c5897960b7c7a5e`，worktree 干净），未 push。
- 真实 PG 测试使用 `lobe_native_agent_store_*` / `lobe_native_agent_api_*` 临时库，
  每个 TestMain 结束执行 `DROP DATABASE ... WITH (FORCE)` 并检查本次前缀无残留；
  本任务所有运行结束后无 `lobe_native_agent_*` 库残留，`lobechat_test_hl` 保持存在
  且未被触碰。
- 任务结束前并行执行的其它任务可能仍持有各自的 `lobe_native_*` 临时库；本任务
  只清理并核对自身前缀 `lobe_native_agent_*`，不删除其它任务的运行中数据库。
