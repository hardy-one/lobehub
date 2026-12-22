# agent — Agent / AgentAccount / 资源 / 配额与调度 / 运行干预 / Eval（L3 agent 域 A+B+C+D+E+F+G）

> **L4A-4 补充（LOBE-840）**：新增 `agent/eval`（Agent/RAG Eval 执行闭环：调度、评分、
> 外部 fake、benchmark 导入、memory 抽取）、`agent/billing`（`runtime.BillingTransport`
> 真实 PG quota/pricing/ledger 消费）与 `agent/runtimebridge`（`callAgent`、group
> dispatch、`StepExecutorInvoker`、`EvalCaseExecutor`）。详见各子目录 README 与
> `docs/development/native-layer4a-eval-tools-report.md`。

本目录交付 native agent 限界上下文七批基础能力：

- **A（LOBE-738）**：`public.agents` 与 `public.agent_accounts` 的 PostgreSQL store、
  纯规则 core、应用编排 app、AgentService ConnectRPC handler 与真实 PG 测试。
- **B（LOBE-747）**：Agent transfer（单/批）、copy/duplicate、批量软删、restore、
  purge（单/批）、empty trash 与作用域守卫，`trash_items` 注册及真实 PG store/API 测试。
- **C（LOBE-761）**：`public.agent_documents`（联表 `documents` 元数据）、
  `public.agent_shares`/`public.agent_share_grants`、`public.agent_labels`/
  `public.agent_label_assignments` 的真实 PG store、权限/app、ConnectRPC
  `AgentDocumentService` / `AgentShareService` / `AgentLabelService` 与真实 PG 测试。
- **D（LOBE-768）**：`public.agent_quota_{windows,snapshots,calibrations,usage_ledger}`
  与 `public.agent_cron_jobs` / `public.agent_history_jobs` /
  `agent_history_job_{agents,groups,topics}` 的真实 PG store、纯规则/app、
  ConnectRPC `AgentQuotaService` / `AgentCronJobService` /
  `AgentHistoryJobService` 与真实 PG 测试。
- **E（LOBE-775）**：`public.agent_operations`、`public.agent_interventions`、
  `public.agent_intervention_resolutions` 的真实 PG store、状态机/幂等/冲突规则、
  app 编排、ConnectRPC `OperationService` / `InterventionService` 与真实 PG 测试。
- **F（LOBE-782）**：`public.agent_eval_benchmarks` / `datasets` / `environments` /
  `experiments` / `experiment_benchmarks` / `runs` / `run_topics` / `test_cases` /
  `memories` 的真实 PG store、状态机/校验 core、app 编排、ConnectRPC
  `AgentEvalService`（43 RPC）与真实 PG 测试。
- **G（LOBE-817）**：Agent 管理收尾：`UpdateAgent` 深度合并 / 参数删除 /
  受保护字段 / legacy graph 迁移、`GetBuiltinAgent` 自动建行、`CreateAgentOnly`、
  `AddPlatformAgent` / `ListPlatformAgents`、`RankAgents`、`GetAgentDeleteImpact`、
  `GetGroupMembershipImpact`、`UpdateAgentPinned`、`QueryAgentsBoundToDevice`、
  同 workspace `TransferAgentOwnership`（pending transfer request + handover），
  以及复用 `resource_permissions` / workspace RBAC 的细粒度权限接入与真实 PG 测试。

## 基线与范围

- A 基线：主线 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （`refactor/native-backend`）`6fca2da28edb95bc89bcf98ca4ced27b75566607`。
- B 基线：`2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc`（当前主干
  `refactor/native-backend`）。
- C 基线：`739a9cd83f69a9c3be82839f9b7c5254f9d00a4a`（当前主线
  `refactor/native-backend` 任务启动 SHA；worktree
  `/home/hardy/Workspace/LobeHub/lobehub-native-agent-resources-c`，分支
  `refactor/native-layer3-agent-resources-c`）。
- C 表：`public.agent_documents`（`db/schema.sql:506-534`）、
  `public.agent_labels`（`:922-934`）、`public.agent_label_assignments`
  （`:906-917`）、`public.agent_shares`（`:1193-1206`）、
  `public.agent_share_grants`（`:1179-1188`），背靠 `public.documents`
  （`:2288-2319`）与 `public.agents`。
- C 关键唯一索引：`agent_documents_agent_document_user_unique`
  （`(agent_id, document_id, user_id)`，`:9048`）、`agent_shares_agent_id_unique`
  （`:10100`）、`agent_share_grants_share_user_unique`（`:10086`）、
  `agent_labels_user_id_name_unique` / `agent_labels_workspace_id_name_unique`
  （active name partial unique，`:9722`/`:9736`）、
  `agent_label_assignments_label_id_agent_id_unique`（`:9694`）。
- C 对照模型/路由：`packages/database/src/models/agentDocuments/**`、
  `packages/database/src/models/agentShare/{index,personGrants}.ts`、
  `packages/database/src/models/agentLabel.ts`；
  `apps/server/src/routers/lambda/{agentDocument/**,share.ts,agentLabel.ts}`。
- D 基线：`d523dfe9798a0b5a797371e51f097ccce78cbcbf`（主线
  `refactor/native-backend` 任务启动 SHA；worktree
  `/home/hardy/Workspace/LobeHub/lobehub-native-agent-quota-d`，分支
  `refactor/native-layer3-agent-quota-d`）。
- D 表：`public.agent_cron_jobs`（`db/schema.sql:398-427`）、
  `agent_history_job_agents`（`:717-726`）、`agent_history_job_groups`（`:728-737`）、
  `agent_history_job_topics`（`:739-751`）、`agent_history_jobs`（`:753-774`）、
  `agent_quota_calibrations`（`:1072-1093`）、`agent_quota_snapshots`（`:1096-1116`）、
  `agent_quota_usage_ledger`（`:1118-1145`）、`agent_quota_windows`（`:1147-1175`）；
  FK 背靠 `agent_provider_accounts`、`devices`、`agents`、`topics`、`messages`、
  `agent_operations`、`chat_groups`、`users`、`workspaces`。
- D 关键唯一索引：`agent_quota_windows_natural_key_unique`
  （`(account_id, limit_type, scope_key, resets_at)`，`:10068`）、
  `agent_quota_usage_ledger_external_event_unique`（partial，`:10019`）、
  `agent_history_job_{agents,groups,topics}_*_unique`（`:9473`/`:9487`/`:9494`）。
- D 对照模型/路由：`packages/database/src/models/agentQuota.ts`（quota
  snapshots/ledger/calibrations/windows 段）、`agentCronJob.ts`、
  `agentHistoryJob.ts`、`agentCopyJob.ts`、`agentTransferJob.ts`；
  `apps/server/src/routers/lambda/agentQuota.ts`；
  行为参考 `packages/heterogeneous-agents/src/quota/{types,windows,readings}.ts`。
- F 基线：`42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b`（主线
  `refactor/native-backend` 任务启动 SHA；worktree
  `/home/hardy/Workspace/LobeHub/lobehub-native-agent-eval-f`，分支
  `refactor/native-layer3-agent-eval-f`）。
- G 基线：`2466f136fd2a4405d9f758618c5897960b7c7a5e`（主线
  `refactor/native-backend` 任务启动 SHA；worktree
  `/home/hardy/Workspace/LobeHub/lobehub-native-agent-management-ab`，分支
  `refactor/native-layer3-agent-management-ab`）。
- F 表：`public.agent_eval_benchmarks`（`db/schema.sql:531-548`）、
  `agent_eval_datasets`（`:552-570`）、`agent_eval_environments`（`:574-589`）、
  `agent_eval_experiment_benchmarks`（`:593-602`）、`agent_eval_experiments`
  （`:606-619`）、`agent_eval_memories`（`:623-651`）、`agent_eval_run_topics`
  （`:655-669`）、`agent_eval_runs`（`:673-692`）、`agent_eval_test_cases`
  （`:696-713`）；FK 背靠 `users`、`workspaces`、`agents`、`topics`、`threads`。
- F 关键唯一索引：`agent_eval_benchmarks_identifier_user_id_unique` /
  `_workspace_id_unique`、`agent_eval_datasets_identifier_*`、
  `agent_eval_environments_identifier_*`、`agent_eval_experiment_benchmarks`
  复合主键、`agent_eval_run_topics_run_id_topic_id_pk`。
- F 对照模型/路由：`packages/database/src/models/agentEval/**`、
  `packages/database/src/schemas/{agentEvals,agentEvalMemory}.ts`、
  `apps/server/src/routers/lambda/agentEval/**`、
  `apps/server/src/services/{agentEvalRun,agentEvalMemory}/**`。
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）。
- 表：`public.agents`（`db/schema.sql:1278-1321`）、`public.agent_accounts`
  （`db/schema.sql:354-373`）。
- 关键唯一索引：
  - `agents_slug_user_id_unique`（`db/schema.sql:10328`，personal slug 唯一）；
  - `agents_slug_workspace_id_unique`（`:10335`，workspace slug 唯一）；
  - `agent_accounts_agent_kind_provider_identifier_unique`（`:8806`，
    `WHERE status <> 'revoked'`）；
  - `agent_accounts_provider_identifier_unique`（`:8813`，`WHERE status <> 'revoked'`）。
- 对照模型/路由：
  - `packages/database/src/models/agent/{create,update,list,find,trash,transfer,transferOwnership,groupMembership,context,index}.ts`、
    `packages/database/src/models/agentAccount.ts`；
  - `packages/database/src/repositories/agentTransfer/index.ts`；
  - `packages/database/src/utils/{workspace,agent-access,agencyConfigDevices}.ts`；
  - `packages/database/src/schemas/{agent,agentAccount}.ts`；
  - `apps/server/src/routers/lambda/agent/{lifecycle,config,visibility,routing}.ts`、
    `apps/server/src/routers/lambda/agent/transfer.ts`、`apps/server/src/routers/lambda/agentAccount.ts`、
    `apps/server/src/routers/lambda/trash.ts`；
  - `apps/server/src/services/trash/{index.ts,handlers/agent.ts}`；
  - `apps/server/src/services/agentIdentity/index.ts`。
## 基线 file:line 映射摘要

| 基线 | 语义 | 本层实现 |
| --- | --- | --- |
| `packages/database/src/models/agent/create.ts:21-68` | `stripReservedSlug` / `create` | `app.CreateAgent` + `store.AgentStore.Create` |
| `packages/database/src/models/agent/update.ts:136-153` | `update` | `app.UpdateAgent` + `store.AgentStore.Update` |
| `packages/database/src/models/agent/update.ts:244-292` | `setVisibility` 写侧 | `app.SetAgentVisibility` + `store.AgentStore.SetVisibility` |
| `packages/database/src/models/agent/update.ts:582-616` | `updateSlug` 结果契约 | `app.UpdateAgentSlug` + `store.AgentStore.RenameSlug` |
| `packages/database/src/models/agent/list.ts:159-300` | `queryAgents` / `countAgents` | `store.AgentStore.List/Count` + `app.ListAgents/CountAgents` |
| `packages/database/src/models/agent/index.ts:166-186`、`find.ts:318-330` | `getAgentConfig*` / `resolveIdBySlug` | `app.GetAgent` / `ResolveAgentIdBySlug` |
| `packages/database/src/models/agent/trash.ts:19-61` | `softDelete` / `restore` | `app.DeleteAgent/RestoreAgent` + `store.SoftDelete/GetTrashedByID/Restore` |
| `packages/database/src/repositories/agentTransfer/index.ts`、`models/agent/transfer.ts` | 跨 scope transfer cascade/guards | `app.TransferAgent(s)` + `store.AgentStore.TransferAgents` |
| `apps/server/src/services/trash/{index.ts,handlers/agent.ts}`、`models/agent/trash.ts` | agent 软删/恢复/purge/empty trash | `app.DeleteAgents/PurgeAgent(s)/EmptyAgentTrash` + `store.TrashAgents/RestoreAgents/PurgeAgents/EmptyTrash` |
| `packages/database/src/models/agent/create.ts:115-180`、`utils/agencyConfigDevices.ts` | duplicate 与 workspace device 清洗 | `app.DuplicateAgent` + `store.SanitizeAgencyConfig` |
| `packages/database/src/utils/workspace.ts:88-206`、`agent-access.ts:15-70` | workspace 作用域与 agent usable 谓词 | `store` scopeConditions / accountScopeConditions |
| `packages/database/src/models/agentAccount.ts:128-340` | `create` / `update` / `setCredential` / `revoke` / `query` / `findById` / `getCredential` | `store.AgentAccountStore` + `app/account_service.go` + `api/account_handler.go`（解密仅密文读取） |
| `packages/database/src/schemas/agent.ts:37-136`、`agentAccount.ts:37-114`、`db/schema.sql:354-373,1278-1321,8806,8813,10328,10335` | 表列与 partial unique indexes | `store/agent_store.go`、`store/agent_account_store.go`、`store/errors.go` |

完整对照与验证输出见 `docs/development/native-layer3-agent-core-report.md`
（A）与 `docs/development/native-layer3-agent-lifecycle-b-report.md`（B）。


## 目录结构

| 层 | 内容 |
| --- | --- |
| `core/` | 无 I/O 纯规则：agent 可见性/长度/opening 与 slug、workspace 默认策略、编辑/删除/可见性/转移权限、回收站/复制、账号状态机、配额/调度规则、operation/intervention 校验，以及 eval run/run-topic 状态机与标识/枚举/embedding 校验。 |
| `store/` | 真实 PostgreSQL 存储：`AgentStore`、`AgentAccountStore`、`MembershipStore`、`AgentOperationStore`、`AgentInterventionStore`、`AgentEvalStore`；作用域谓词、分页/过滤、生命周期/回收站（含 `agent_rehome.go` 跨域 rehome 与 `agent_trash_cleanup.go` 外部副作用清理）、配额/调度、eval 事务/幂等/冲突/级联、错误分类。 |
| `app/` | 应用服务：`AgentService`、资源/配额/调度服务、`OperationService`、`InterventionService`、`AgentEvalService`；actor/scope、校验、事务编排、密码学端口接线与错误映射。 |
| `api/` | ConnectRPC handler：`AgentHandler`、资源/配额/调度 handler、`OperationHandler`、`InterventionHandler`、`AgentEvalHandler`；仅从 `kernel.ActorContext` 取 user/workspace，proto 映射与错误码转换；`InterventionHandler` 支持 resolution/cancel 续跑 hook。 |
| `core/runtime/` + `context/` + `core/model/` | L4A-1：纯 `Step` 状态机（9 指令/9 事件/golden）、9 个 `RuntimeTransports` 端口、确定性 `ContextEngine` 管线。 |
| `executor/` | L4A-3：River 驱动的 Step Executor、PG/Redis operation lease+fencing、原子状态/入队提交、Abort Pub/Sub、挂起/超时收割、`AgentStateManager` Redis 运行态、`StreamEnvelope` Redis Streams 产出、`PGApprovalTransport`、`RegistryToolDispatcher`（消费 `integration.ToolRegistry`）与 usage rollup。详见 `executor/README.md`。 |
| `ports.go` | 跨域端口：`agent.SecretCipher`（`Encrypt` / `Decrypt`）。 |
| `internal/pgtest/` | 测试专用临时 PG 数据库工具，数据库名前缀 `lobe_native_agent_*`，退出时删除并检查残留。 |

## L4A-3 运行期（executor）

- 入口：`executor.New(Config)` + `RegisterWorkers(workers)`；River Job kind：
  `agent_operation_step`、`agent_operation_timeout`。
- PG 表（`db/migrations/00023_agent_runtime_execution.sql`）：`operation_leases`、
  `operation_runtime_states`、`operation_messages`。lease 以
  `owner_id + fencing_token` 校验写入；状态/operation 汇总/intervention/下一步
  River job 在同一事务提交。
- Redis：`agentstate`（运行态热缓存，key 对齐 Node `agent_runtime_state:*`）、
  `agentstream`（`common.v1.StreamEnvelope` 写入 Redis Streams，单调 `seq_id` +
  `last_seq_id` 重放）、`agentabort`（`abort:<operation_id>` Pub/Sub）、
  `agentlease`（PG fencing 的 fast-path 锁）。
- 挂起/收割：`waiting_for_human` 与 `waiting_device`（`waiting_for_client`）
  记录 wait token/timeout，调度 timeout job；`ReapExpiredWaits` 可主动收割。
- Intervention：审批/提问/选择写入真实 `agent_interventions`；
  `app.InterventionService` 的 resolution hook 把决策转换为下一步
  `human_*_result` job，Abort/取消走终态与取消 hook。
- 认证装配：`edge/authn` 的 `Authenticator.Internal` +
  `HeteroOperationVerifier` + `store.OperationLivenessStore` 已在
  `edge/assembly` 通过 `LOBE_INTERNAL_JWKS` 装配（见 `internal/edge/authn/README.md`）。

## Proto / RPC

`proto/lobehub/v1/agent/agent.proto` 定义 `AgentService` 共 33 个 unary RPC：

### Agent 核心与生命周期（17）

`CreateAgent`、`GetAgent`、`ResolveAgentIdBySlug`、`ListAgents`、`CountAgents`、
`UpdateAgent`、`UpdateAgentSlug`、`SetAgentVisibility`、`DeleteAgent`（软删进入
回收站）、`RestoreAgent`、`TransferAgent`、`TransferAgents`、`DuplicateAgent`、
`DeleteAgents`、`PurgeAgent`、`PurgeAgents`、`EmptyAgentTrash`。

### AgentAccount 关联/生命周期（6）

`CreateAgentAccount`、`GetAgentAccount`、`ListAgentAccounts`、`UpdateAgentAccount`、
`SetAgentAccountCredential`、`RevokeAgentAccount`。

### Agent 管理收尾（10，LOBE-817）

`GetBuiltinAgent`（按 slug 自动建行/迁移 legacy inbox）、`CreateAgentOnly`（建 agent
并入群）、`AddPlatformAgent`、`ListPlatformAgents`、`UpdateAgentPinned`、
`RankAgents`、`GetAgentDeleteImpact`、`GetGroupMembershipImpact`、
`QueryAgentsBoundToDevice`、`TransferAgentOwnership`（接受同 workspace 成员交接请求）。
`UpdateAgent` 增加 `params_delete_keys`（protobuf 表达 JS `undefined` 删除）与
`replace_working_dir_device_ids`（`workingDirByDevice` 整项替换）；`TransferAgent`
增加可选 `target_member_id` 与响应 `request_id` / `request_status`（向后兼容）。


### 域 C 资源服务（23，独立 proto）

`proto/lobehub/v1/agent/agent_resources.proto` 定义三个独立服务（不修改
`agent.proto` 既有 `AgentService`）：

- `AgentDocumentService`（6）：`CreateAgentDocument`（新建 backing document 或
  `document_id` 幂等关联）、`GetAgentDocument`、`ListAgentDocuments`、
  `UpdateAgentDocument`、`DeleteAgentDocument`（软删）、`RestoreAgentDocument`。
- `AgentShareService`（9）：`CreateAgentShare`、`GetAgentShare`、
  `UpdateAgentShare`、`UpdateAgentShareSlug`、`DeleteAgentShare`、
  `GrantAgentShare`、`ListAgentShareGrants`、`RevokeAgentShareGrant`、
  `CheckAgentShareAccess`。
- `AgentLabelService`（8）：`CreateAgentLabel`、`GetAgentLabel`、
  `ListAgentLabels`、`UpdateAgentLabel`、`DeleteAgentLabel`、`SetAgentLabels`
  （整体替换）、`ToggleAgentLabel`（单标签增量）、`ListAgentLabelAssignments`。

生成物：`gen/go`（含 `agentv1connect` 三个服务 handler）、`gen/ts`、`gen/rust`
（`lobehub.v1.agent.rs` / `.tonic.rs`）一并提交；`make gen-check` 验证不漂移。
生成物：`gen/go`（含 `agentv1connect`）、`gen/ts`、`gen/rust` 一并提交；
`make gen-check` 验证不漂移。

## 作用域与访问规则

- **身份来源**：仅从 edge authn 注入的 `kernel.ActorContext` 读取 user id 与
  workspace id；请求消息不携带调用者身份。缺失、匿名或非法主体一律
  `Unauthenticated("authentication required")`。
- **personal / workspace**：actor 带 workspace 时进入 workspace 模式，要求
  `workspace_members` 中存在活跃成员行（缺成员 → `PermissionDenied`），写操作拒绝
  `viewer`；actor 不带 workspace 时进入 personal 模式，按
  `user_id = caller AND workspace_id IS NULL` 隔离。
- **Agents 读**：workspace 模式下可见 `visibility IS NULL OR visibility = 'public'`
  或调用者自己的 `private`/遗留 `owner` 行；personal 模式按 user + `workspace_id IS NULL`。
  普通读写都不返回软删行（`is_deleted IS NOT TRUE`）；`GetTrashedByID` 仅用于恢复前
  的权限检查，仍遵守 visibility/workspace 作用域。
- **Agents 写（既有 RPC 兼容规则 + RBAC 上限）**：创建/更新/软删/恢复/改 slug/
  账号写要求写权限成员；既有核心 CRUD 仍保留基线兼容的粗粒度编辑规则（编辑 =
  创建者，或 workspace `owner`/`admin`；他人 private 行在 store 层即 `NotFound`），
  同时要求调用者具备对应的 workspace RBAC 能力（`agent:create` / `agent:update` /
  `agent:delete` / `agent:fork` 的 `owner` 或 `all` scope，built-in 角色下与既有行为
  一致）。新管理路径（pinned、delete impact、CreateAgentOnly 群 ACL、ownership
  handover、platform add）复用 `identity.PermissionEvaluator`，读取
  `resource_permissions`（general access + collaborator grant）与 workspace RBAC
  （内置角色矩阵 + 全局 RBAC 授权），不绕过现有权限。
- **可见性**：`SetAgentVisibility` 仅 workspace 模式；仅创建者可调用
  （`CanChangeAgentVisibility`）；内置 slug（`inbox` 等 14 个）禁止改可见性、删除、
  改 slug；个人模式返回 `InvalidArgument`。private → public 写入默认
  `resource_permissions` edit，public → private 清除该 agent 的全部 workspace
  `resource_permissions`。
- **软删/恢复**：`DeleteAgent` / `DeleteAgents` 在同一事务内 stamp agent、
  agent 名下 live topics 与 topicless messages，并在 `trash_items` 注册根
  （`meta` 含 avatar/backgroundColor/childCount，workspace 额外记 `private`；
  30 天 `expires_at`）与 topic/message children。软删同时删除该 agent 的
  `inbound_webhooks`，并为 topic `metadata.ownedWorktrees` 写入
  `cleanup={state:'pending',trigger:'trashed'}` 记录（running/waitingForHuman 或
  `runningOperation` 的 topic 保持 hold，不写清理记录）。`RestoreAgent` /
  `RestoreAgents` 恢复 agent 与登记的 children、删除 registry 行，并取消由本次
  trash 写入的 pending worktree cleanup 记录。pending transfer/copy job 阻断软删。
- **Transfer**：单/批（1–100）在一个事务内迁移 agent 与核心 conversation/
  association 行（sessions、topics、messages 及 child tables、threads、
  agents_files/knowledge_bases、cron/bot providers、tasks/children/briefs），
  并在同一事务内完成跨域 rehome（详见「跨域 rehome 与外部副作用」）；目标 scope
  slug 冲突自动 `-1..-99`；跨 workspace 清洗设备绑定并清 pinned/session_group。
  源 workspace 仅创建者或 primary owner（非 private）可转移；目标 workspace 需
  active 非 viewer 成员；pending job、share、owned group 与非 owner 携带他人会话
  均拒绝；目标 public 写入 `resource_permissions` edit。
- **Duplicate**：复制可见 live agent 的配置子集到调用者名下，新 `agt_` id 与随机
  slug；标题规则显式 `new_title` → `<title> (Copy)` → `Copy`；workspace 清 team
  pin 并清洗设备绑定，个人 scope 保留 pin/设备配置；workspace 复制写入默认
  `resource_permissions` edit；要求 `agent:fork` RBAC 能力。
- **Purge / Empty trash**：`PurgeAgent` / `PurgeAgents` 仅永久删除 trashed 可见
  agent，解绑存活 topic 下的 messages/threads，删除 agent、registry、源
  `resource_permissions` 与空 session shell；同时清理 agent documents/uploads、
  share visitor 上传、tool-result 图片（经 workspace 作用域的文件引用检查）、
  agent spaces、connector 绑定与 mounted 标记；释放的 `global_files` 与对象经
  `FileObjectDeleter` 端口删除（对象删除在事务内执行，失败回滚为
  `ErrAgentFileObjectCleanup` 以便重试）。pending/running 且未过期（30 天）的
  owned-worktree cleanup 会以 `ErrAgentWorktreeCleanupPending` 阻断 purge。
  `EmptyAgentTrash` 清空当前回收站，workspace member 只清自己删除的根，
  owner/admin 清全部可见根（private 根始终仅删除者可见）。
- **回收站管理 RPC 与 deleted-by 守卫**：agent 类型通过统一
  `conversation.TrashService`（`ListTrashItems` / `CountTrashByType` /
  `RestoreTrashItems` / `PurgeTrashItems` / `EmptyTrash`）暴露 list/count/
  restore-by-id/purge；`agent/wiring/trash_port.go` 提供 `Supports("agent")` 适配。
  直接 agent RPC 的恢复/彻底删除同样遵守 `trash_items.deleted_by_user_id`：
  workspace 非 manager 成员仅能管理自己删除的根，owner/admin 可管理可见 public 根，
  private 根仍由 visibility 作用域隔离；无 registry 行的遗留根退回
  creator-or-manager 规则。
- **slug**：创建时省略/空/内置/`platform:` 前缀会被替换为随机 slug；重命名按
  `^[a-z0-9]+(?:-[a-z0-9]+)*$` 校验并小写化，返回
  `invalid` / `builtin` / `reserved` / `taken` / 成功结果；唯一冲突映射
  `AlreadyExists`。
- **workspace 策略默认值**：workspace 创建的 `agency_config` 补齐
  `executionTargetSelectionPolicy` / `modelSelectionPolicy` / `topicSharePolicy = "member"`
  （基线 `DEFAULT_WORKSPACE_AGENT_SELECTION_POLICIES`）。
- **AgentAccounts 作用域**：账号读取同时套用账号作用域（personal:
  `user_id = caller AND workspace_id IS NULL`；workspace: `workspace_id = ws`）与
  所属 agent 的可见性/未软删谓词（基线 `agentUsableBy`）；他人 private agent 的账号
  一律 `NotFound`，跨 workspace 不可见。账号写还要求对所属 agent 的粗粒度编辑权限。
- **AgentAccounts 生命周期**：创建必填 `capabilities`（无 provider registry 接线），
  初始 `status = active`；`UpdateAgentAccount` 只允许
  `display_name`/`capabilities`/`metadata`/`settings`，不支持改 `status`/credentials；
  `SetAgentAccountCredential` 要求注入 cipher（未注入返回 `FailedPrecondition`），
  将 `map<string,string>` 序列化后经 keyvault 加密，仅写入密文列与
  `credential_hint`（camelCase JSON 键，服务端 stamp `rotatedAt`），响应只暴露
  `has_credential` 与 hint；`RevokeAgentAccount` 置 `status = revoked`、stamp
  `revoked_at`，默认清除 credentials 与 hint（`purge_credential=false` 可保留），
  撤销后 partial unique 索引释放 routing key，可被新账号复用。
- **唯一/冲突**：slug 冲突 → `AlreadyExists("agent slug already exists in this scope")`；
  账号同 agent+kind+provider+identifier 或全局 provider+identifier（live 行）冲突 →
  `AlreadyExists`（routing-key 冲突消息 `agent account routing key already exists`）。

### 域 C 资源实现（LOBE-761）

- **AgentDocument（`agent_documents` + `documents` 元数据）**：
  - 作用域：binding 按 personal `user_id=caller AND workspace_id IS NULL` /
    workspace `workspace_id=ws`；backing document 按 personal 同用户或 workspace
    可见性（public 或本人 private/owner）；所属 agent 必须可见、未软删且属于 caller
    作用域。读取要求活跃成员；创建/更新/删除/恢复要求 workspace 非 viewer（personal
    即所有者）。
  - 创建：优先校验可见 agent；传 `document_id` 时幂等关联（唯一冲突返回既有 binding，
    `created=false`），否则生成 `docs_` id 写入 `documents`（默认
    `file_type=agent/document`、`source_type=agent`、
    `source=agent-document://<agent>/<escaped filename>`、标题为去扩展名 filename、
    统计字符/行数、metadata 去 `agentShare` 并派生 description）并插入 binding。
  - 字段：access 5-bit 0..31、policy_load
    `always|progressive|disabled`、policy_load_position/format/rule 校验；新建绑定
    默认 `policy_load=progressive`、`access_self=31`、position=`before-first-user`、
    format=`raw`、rule=`always`，policy JSON 归一化 context 默认值。
  - 列表：`agent_id` / `document_id` / `template_id` / `policy_load` /
    `source_type`（`all|file(非web)|web`）/ `keyword`（title/filename/description
    ILIKE）+ `include_deleted`/`deleted_only` + limit 默认 20 最大 100 / offset，
    返回 total；排序 `updated_at DESC, id ASC`。
  - 更新：binding 设置与 backing document 元数据同事务 patch；三态 wrapper 清空可空列；
    content 更新重算统计，metadata 更新派生 description；无字段/
    `policy_load` 等非空列被清空/非法 uuid/非法枚举 → InvalidArgument。
  - 软删/恢复：软删保留 backing `documents` 行，binding stamp
    `deleted_at`/`deleted_by_user_id`、`delete_reason`、`policy_load=disabled`；
    恢复清软删元数据并置 `policy_load=progressive`；唯一冲突
    `agent_documents_agent_document_user_unique` 映射 store
    `ErrDocumentBindingConflict` → `AlreadyExists`。
  - 级联：agent/document/user/workspace FK `ON DELETE CASCADE`（deleted_by 为
    `SET NULL`），label/share 等表同理由 schema 级联。
- **AgentShare / Grant（`agent_shares` + `agent_share_grants`）**：
  - 作用域：所有读写要求 agent 在 caller 作用域可见且未软删；写操作
    （创建 share、改 visibility/config/slug、删除、grant/revoke/list grants）要求
    workspace 非 viewer 且 `CanEditAgent`（创建者或 owner/admin）；`GetAgentShare`
    对 workspace 活跃成员可读；`CheckAgentShareAccess` 以 caller 为单位不要求成员。
  - 创建：每个 agent 幂等一行（`ON CONFLICT (agent_id) DO NOTHING`，冲突返回既有
    行且 `created=false` 不改写）；默认 `visibility=private`，默认 config
    （`maxMessagesPerVisitor=100`、`monthlySpendLimit=10`、
    `maxFileStorage=512MiB`、`tipsEnabled=true`、`deviceAccess=none`、
    `seedDefaultGrants=true` 等）；新行按 agent slug 种子自定义 slug（校验
    3–64 小写字母数字连字符、排除 UUID 形状与保留词，advisory lock + 跨 share 全局
    唯一冲突）。
  - 更新：visibility `private|link|card`；config patch 顶层 jsonb 合并并剥离
    `slug` 键；`UpdateAgentShareSlug` 用三态 wrapper 设置/清除 slug，冲突/保留/格式 →
    InvalidArgument/AlreadyExists；`DeleteAgentShare` 硬删 share 并 FK 级联 grants。
  - Grant：`GrantAgentShare` 锁住所属 agent 行，`ON CONFLICT (share_id,user_id)`
    仅恢复 revoked 行（live grant 保留原 source 不重复返回），source 默认
    `{type:"direct", grantedBy: actor}`；重复 live grant 幂等；未知用户 FK 冲突 →
    NotFound；`ListAgentShareGrants` 支持 `include_revoked` 与分页；`RevokeAgentShareGrant`
    stamp `revoked_at` 保留行（旧卡不可恢复，仅后续 grant 可恢复）。
  - 访问判定：owner 恒允许（reason `owner`）；`link` 允许（`link`）；`card`
    仅 live grant 允许（`card_grant` / `card_denied`）；`private` 对非 owner 返回
    NotFound（隐藏存在性）；可按 share_id 或 `slug_or_id`（UUID 视作 id，否则
    lowercase slug）解析；agent 软删后隐藏。
- **AgentLabel / Assignment（`agent_labels` + `agent_label_assignments`）**：
  - 作用域：personal 按 user+workspace NULL；workspace 标签/分配按 `workspace_id`
    共享给全部成员；读取要求活跃成员，写操作要求非 viewer（viewer 拒绝，非成员
    PermissionDenied）。label 名称必填、color 校验
    `^#(3|6|8位hex)$`；active 名称按 scope partial unique，重复（含 unarchive 冲突）
    → `ErrLabelNameConflict` → AlreadyExists；archived 标签不占名称，可复用名称。
  - CRUD/筛选：`CreateAgentLabel`/`GetAgentLabel`/`ListAgentLabels`
    （`query` 对 name/description ILIKE、`archived` 三态过滤、limit/offset 与
    total、按 name asc 排序并计算 `usage_count`——只统计当前 scope 可见 live
    listed agents，排除非 inbox 虚拟 agent）/`UpdateAgentLabel`（name/description/
    color/archived 三态 patch，无字段/blank/非法 color InvalidArgument）/
    `DeleteAgentLabel`（硬删并由 FK 级联 assignments；跨 scope 返回 deleted=false）。
  - 分配：`SetAgentLabels` 整体替换（要求 agent 在 scope 且为 listed live agent；
    任何未知/跨 scope label 返回 NotFound 且事务回滚不丢现有分配；archived 标签
    不可新增但已存在可保留；去重保序；空数组清空）；`ToggleAgentLabel` 单标签增量
    （archived 抛 FailedPrecondition；非 inbox 虚拟 agent/隐藏 private agent →
    NotFound）；`ListAgentLabelAssignments` 支持 agent_id/label_id 过滤与分页；
    删除 agent/label 由 FK 级联 assignment。
  - 越权：workspace member 可给可见 public agent 打标签（列表组织，粗粒度允许），
    但他人 private agent 与跨 workspace/跨用户 agent 不可见/不可操作；跨 workspace
    标签与分配不可见。

## 域 D 配额与调度实现（LOBE-768）

- **Proto / RPC（独立 proto，24 unary RPC）**：`proto/lobehub/v1/agent/agent_quota.proto`
  定义三个独立服务，不改 `agent.proto` / `agent_resources.proto`：
  - `AgentQuotaService`（11）：`UpsertQuotaWindow`、`ListQuotaWindows`、
    `CreateQuotaSnapshot`、`ListQuotaSnapshots`、`GetLatestQuotaSnapshots`、
    `CreateQuotaCalibration`、`GetLatestQuotaCalibration`、`ListQuotaCalibrations`、
    `CreateQuotaUsageLedger`、`ListQuotaUsageLedger`、`GetQuotaUsageSummary`。
  - `AgentCronJobService`（7）：`CreateAgentCronJob`、`GetAgentCronJob`、
    `ListAgentCronJobs`、`UpdateAgentCronJob`、`DeleteAgentCronJob`、
    `PauseAgentCronJob`、`ResumeAgentCronJob`。
  - `AgentHistoryJobService`（6）：`CreateAgentHistoryJob`、`GetAgentHistoryJob`、
    `ListAgentHistoryJobs`、`UpdateAgentHistoryJobStatus`、
    `PrioritizeAgentHistoryJobTopic`、`DeleteAgentHistoryJob`。
  生成物提交 `gen/go`、`gen/ts`、`gen/rust`；`make gen-check` 保证不漂移。
- **Quota（`agent_quota_*`）**：所有读写继承 `agent_provider_accounts` 的 personal/
  workspace visibility；workspace 写入要求 active 非 viewer；account/device 跨 scope
  返回 NotFound。窗口按自然键 `(account_id, limit_type, scope_key, resets_at)` upsert：
  `peak_utilization = GREATEST`、`rate_limited_at = COALESCE`（保留最早 429）、
  `window_start_at = resets_at - window_seconds` 与 utilization 0..100 校验。
  Snapshot 为 append-only，支持时间序列分页与每 `(limit_type, scope_key)` 最新读数。
  Calibration 支持创建/最新/列表；Ledger 以 `external_event_id` 幂等（同 scope 返回既有行
  `created=false`，跨 scope 冲突 → AlreadyExists），provenance 链接仅保留当前 scope
  可见目标，否则写 NULL；workspace 列表/汇总同时隐藏他人 private account 与未归属他人
  行。Summary 只聚合已上报 cost/token，不做模型定价、扣费或 provider 调用。
- **Cron（`agent_cron_jobs`）**：读写需所属 agent 可见且 live；workspace 作用域内
  agent 需为 public 或 caller 自己的 private；group 可选并做同 scope 校验。创建
  校验五段 cron / IANA timezone / execution_conditions，`remaining_executions =
  max_executions`；更新 cron_pattern/timezone 变化清空 `last_executed_at`，
  max_executions 变化重置 `remaining_executions`；Pause/Resume 持久化启停，
  remaining=0 时 Resume 返回 FailedPrecondition，`reset_executions` 归零计数并
  重新启用；Delete 为软删（stamp `deleted_at`/`is_deleted` 并禁用）。
- **History Job（`agent_history_jobs` + junction）**：单事务创建 job 与
  agent/group/topic 关联；目标 agent/group/topic/session 必须在 target scope 可见，
  跨 scope/重复/计数不一致/时间缺失/异常 payload 拒绝并回滚；job 对 source/target
  user 与 workspace 双作用域可见；状态机 pending→completed、进度单调、completed_at
  stamp；`PrioritizeAgentHistoryJobTopic` 仅 pending；删除 job 级联 associations，
  agent/group/topic 删除由 FK 级联 junction 但保留 job 历史。
- **纯规则边界**：`core/quota.go` 实现 reset 分钟规范化、limit type → 窗口秒数、
  时间窗口/利用率/校准/ledger 校验、`QuotaWindowAccumulator`（peak/first/last/429）、
  contamination 阈值、rollover/current utilization、`CalculateQuotaBudget`；
  `core/scheduling.go` 实现 cron/timezone/execution_conditions 校验与 history job
  type/status/payload/progress 规则。无 DB/网络/模型依赖。
- **真实 PG 测试**：`store/agent_{quota,cron_job,history_job}_store_test.go`、`api/{quota,cron_job,history_job}_handler_test.go`、
  `core/{quota,scheduling}_test.go`，覆盖 CRUD/分页过滤、窗口/快照/校准/ledger/summary、
  cron 调度字段与启停、history job 状态/关联/级联、跨 user/workspace/private
  account/agent 越权、唯一/状态/时间窗口校验和 Auth/nil DB 错误映射。

域 D 详细交付报告见
`docs/development/native-layer3-agent-quota-d-report.md`。

## 域 E Operation / Intervention / Resolution（LOBE-775）

- **Proto / RPC（独立 proto，11 unary RPC）**：`proto/lobehub/v1/agent/agent_operation.proto`
  定义 `OperationService`（4）与 `InterventionService`（7），不修改既有
  `AgentService` / `agent_resources.proto` / `agent_quota.proto`：
  - `OperationService`：`CreateOperation`、`GetOperation`、`ListOperations`、
    `UpdateOperationStatus`。
  - `InterventionService`：`CreateInterventionBatch`、`GetIntervention`、
    `ListInterventions`、`ResolveInterventionBatch`、`CancelIntervention`、
    `GetInterventionResolution`、`ListInterventionResolutions`。
  - 生成物 `gen/go`（含 `agentv1connect` 两个 handler）、`gen/ts`、`gen/rust`
    一并提交；`make gen-check` 验证不漂移。
- **Operation（`agent_operations`）**：全列记录映射；显式 `operation_id` 幂等创建，
  空值生成 `op_<uuid>`，初始状态默认 `running`（也接受 `idle`）；同身份 replay
  返回 `created=false`，同 id 不同身份或跨 scope 返回 AlreadyExists。读取按
  personal `user_id + workspace_id IS NULL`，或 workspace 同 workspace 且
  creator / 关联 agent 对 caller 可见（public 或本人 private、未软删）；跨
  user/workspace 返回 NotFound。写操作另要求活跃非 viewer workspace member。
  创建时校验 agent/topic/thread/task/chat group/parent operation 引用在同一可见
  scope。列表支持状态、agent/topic/thread/task/group/parent/trigger/model/provider、
  created/updated/started/completed 时间范围、limit/offset 与 total。
- **Operation 状态机**：`idle → running/terminal`，live → waiting/done/error/
  interrupted/abandoned，terminal 不可回到 live；重复相同 terminal 结果幂等，
  不同终态 payload 或 stale `expected_status` 返回 FailedPrecondition。终态默认
  `completion_reason` 与 `completed_at`；状态更新同时可写入 step/token/cost/
  error/interruption/usage/model/provider/metadata patch 等运行汇总。
- **Intervention（`agent_interventions`）**：按完整 sealed batch 原子创建，全列
  映射；校验 source/kind/surface/eligibility/approval mode、64 位 hex revision
  与 review-token hash、unique tool call / allowed action、禁止 raw arguments 的
  sanitized request、safe_single_binary 与 heterogeneous provider 约束。runtime
  batch 仅允许在 `waiting_for_human` operation 上创建；同 batch identity 重放
  返回 `created=false`，冲突或唯一键竞争返回 AlreadyExists。列表支持 operation/
  batch/status/source/kind/tool call/resolution id/created/deadline 时间过滤与分页。
- **Resolution（`agent_intervention_resolutions`）**：`ResolveInterventionBatch` 以
  `resolution_request_id` 幂等，校验完整 batch 的 sealed/index/itemCount、全部
  expected versions 与 request revision hashes、scope（single/selected/all）/
  selected ids、pending/deadline 与逐项 allowed actions；在同一事务插入 resolution
  （全列、actor 与 operation owner 分离）、将目标项置 `resolved`（`stop` /
  `cancel_interaction` 为 `cancelled`）、写入 `resolution_id`/时间并递增
  `version`。重放同 request + 同 payload 返回 `idempotent=true`；复用 request id
  但 payload 不同返回 AlreadyExists。`CancelIntervention` 仅取消 pending 项并
  支持 `expected_version`；重复取消幂等，已 resolved/resolving/canceled 以外的
  状态返回 FailedPrecondition。`GetIntervention` 附带 resolution，另有按 id 或
  request id 查询与分页列表。
- **级联与差异**：operation 删除由 FK 级联 interventions → resolutions（真实 PG
  测试验证）。当前不执行真实 runtime continuation、tool message 参数改写、
  remember allow-list 写入、事件流/SSE、自动 timeout/reaper、producer ACK 分阶段
  流转或通知推送；`submit_custom` 只持久化 action 与 pending custom-execution
  字段，不执行外部副作用。resolution 因此原子落为 `completed`，而非基线
  resolving→published→acknowledged/completed 多阶段 outbox。

域 E 详细交付报告见
`docs/development/native-layer3-agent-operation-e-report.md`。

## 域 F AgentEval（LOBE-782）

- **表与映射**：`agent_eval_benchmarks`、`agent_eval_datasets`、
  `agent_eval_environments`、`agent_eval_experiments`、
  `agent_eval_experiment_benchmarks`、`agent_eval_runs`、`agent_eval_run_topics`、
  `agent_eval_test_cases`、`agent_eval_memories` 全列映射到
  `store.AgentEval*Record`、`proto.AgentEval*` 与 ConnectRPC `AgentEvalService`
  （43 unary RPC；不改既有 Agent/Operation/Quota RPC）。
- **作用域与权限**：caller/workspace 只来自 `kernel.ActorContext`；personal 为
  `user_id=caller AND workspace_id IS NULL`，workspace 为
  `workspace_id=actor.workspace_id`；system 行（`user_id IS NULL AND workspace_id
  IS NULL`）跨 scope 可读但不可改。workspace 读要求活跃成员、写拒绝 viewer；
  非成员 PermissionDenied。run 的 `target_agent_id`、run-topic 的
  `topic_id/test_case_id`、memory 的 `run_id/topic_id/thread_id` 均校验当前
  scope 可见性与 live 状态；test case 必须属于 run 的 dataset。
- **状态机**：run 状态 `idle→pending/running/aborted`、
  `pending→running/failed/aborted`、`running→completed/failed/aborted/external`，
  terminal 仅允许通过 `pending` 重新排队；重复相同状态幂等，stale
  `expected_status` 或非法迁移 FailedPrecondition。run-topic 状态
  pending/running 可进入终态，passed/failed 允许重判互换，judge_error 可重判为
  passed/failed，其余终态不原地回退。schema 的 `agent_eval_experiments` 无 status
  列，因此 experiment 生命周期由创建、benchmark 关联替换/增删、删除 detach/delete
  runs 体现，不伪造 status 字段。
- **唯一、冲突与级联**：benchmark/dataset/environment 的 scoped identifier partial
  unique、experiment/run 主键、experiment-benchmark 与 run-topic 复合主键映射
  AlreadyExists；显式 experiment/run id 在同 scope 且不可变参数一致时幂等返回
  `created=false`。非法状态、固定 Lobe Bench dataset 改写、含 active run 的
  experiment/benchmark 删除映射 FailedPrecondition。删除 regular benchmark 由 FK
  级联 datasets/cases/runs/run_topics/memories；固定 Lobe Bench benchmark 保留
  datasets 并 detach benchmark_id；删除 dataset 级联 cases/runs/run_topics/memories；
  删除 environment 令 test_cases.environment_id 置空；删除 experiment 默认 detach
  runs/source datasets，`delete_runs=true` 时删 runs 并守住 pending/running；
  删除 run 级联 run_topics/memories（不删除会话 topics）。
- **差异与缺口**：不实现真实 Eval 执行器/模型调用/评分器/River 调度/结果可视化/
  memory 抽取/外部 benchmark 导入（当前 agent 域 10/10 服务已由 runtime.go 挂载）；不删除 conversation topics
  或 case agents；环境 config 的 connectorBindings 不实施 Node 的连接凭据归属
  守卫；dataset 创建与 case 创建拆分为独立 RPC（Node 支持创建 dataset 时内嵌
  cases）；run-topic 状态机较 Node 直接 `updateByRunAndTopic` 更严格。

域 F 详细交付报告见
`docs/development/native-layer3-agent-eval-f-report.md`。

## 域 G Agent 管理收尾（LOBE-817）

- **UpdateAgent 语义（基线 `AgentModel.updateConfig`）**：JSON 列深度合并（对象递归、
  数组/标量整体替换、显式 null 覆盖）；`profile` 整体替换；`params` 浅合并，protobuf
  `params_delete_keys` 表达 JS `undefined` 删除，显式 null 保留为禁用标记；
  `agencyConfig.heterogeneousProvider.apiConfig` 仅保留非密文字段（model/source/
  providerId/smallFastModel）；legacy `chatConfig.graph` 迁移到 `agencyConfig.graph`
  并从 `chatConfig` 清理，`agencyConfig.graph`（含 null）为权威；`workingDirByDevice`
  按 `replace_working_dir_device_ids` 整项替换；inbox 剥离 `heterogeneousProvider`
  并清理 legacy 异构 model id；`agent-builder` 自有行拒绝 title/name/description/
  avatar/backgroundColor/tags/systemRole（整次拒绝，不做半写）；platform agent 丢弃
  定义锁定字段；`systemRole` 单独更新时清空 `editorData`。
- **GetBuiltinAgent**：已知 builtin 无行时自动创建 `virtual = true` 行（持久化
  `persist` 中的 model/provider/chatConfig，workspace 补齐选择策略默认值）；
  重复读取复用同一行并刷新带 `chatConfig` 的 builtin 配置；legacy session-backed
  inbox 迁移为 `slug = 'inbox'`；inbox 空 title/avatar 归一化为 `Lobe AI` /
  `/avatars/lobe-ai.png`；未知 slug 返回 `found = false`。
- **CreateAgentOnly**：在单事务内创建 agent、写入 `chat_groups_agents`
  （`role = 'assistant'`、`order = 0`）并为 workspace public agent 写入默认
  `resource_permissions` edit；缺失/跨 scope 群返回 `NotFound` 且不留下孤儿 agent；
  workspace 调用先用 `resource_permissions` + RBAC 判定 `agentGroup` edit，
  并要求 `agent:create` 能力。
- **Platform agent**：`ListPlatformAgents` 默认返回空目录（开源构建无 platform
  agent），可通过 `app.WithPlatformAgentCatalog` / `api.WithPlatformAgentCatalog`
  注入部署目录；`AddPlatformAgent` 校验 id 长度，按 `platform:<id>` 幂等创建，
  写入默认 workspace 权限；不可见 private 副本占用 slug 时返回
  `AlreadyExists`；未知 id 返回 `NotFound`。
- **RankAgents**：按 live 且非 share-visitor（`topics.sender_id IS NULL`）topic 数
  排序，排除其他 virtual agent、包含 inbox；limit 默认 10、最大 50（0 返回空）；
  workspace 遵循 visibility 作用域；inbox 返回归一化 title/avatar。
- **GetAgentDeleteImpact**：personal 返回零影响；workspace 按基线
  `resolveAgentDeleteAuthority` 判定（creator / `agent:delete:all` / admin 以
  `manage` 覆盖），统计 live 外属 topics、topic comments（含 NULL author）、topic
  内 messages 与 topicless messages，并返回 `createdByOther` / `creatorName`；
  缺失/跨 workspace 返回 `NotFound`，无权返回 `PermissionDenied`。
- **GetGroupMembershipImpact**：仅检查调用者可见 agent；按基线
  `resolveGroupMembershipType` 分 `blocked`（group-owned）与 `leaving`；不可见群仍
  计入影响但隐藏 group id/title/avatar（`groupVisible=false`）；1–100 个 id 校验。
- **UpdateAgentPinned**：personal / private row 允许可写成员（受 visibility 作用域
  限制）；workspace public row 的 pin 是 team pin，要求 `agent:update:all`
  （owner/admin）。
- **QueryAgentsBoundToDevice**：只读查询 visible live agents 中
  `agency_config->>'boundDeviceId' = device_id` 且 `executionTarget IN ('device','local')`
  的行，并合并 `extra_agent_ids`；包含 inbox、排除其他 virtual；按 `updated_at DESC`
  排序；不解析调用者设备 override（由上层运行时/用户设置负责）。
- **同 workspace TransferAgentOwnership**：
  - `TransferAgent(target_member_id=...)` 创建 pending
    `resource_transfer_requests`（`resource_type='agent'`、7 天 TTL、previous owner
    取当前 agent owner），校验 transfer 权限（creator 或 primary owner 且具备
    `agent:update`）、目标为活跃非 viewer 成员且不是当前 owner/发起人，virtual
    agent 拒绝，重复 pending 返回 `AlreadyExists`；
  - `TransferAgentOwnership(request_id)` 仅 recipient 可接受，事务内锁定请求与
    agent，过期/已解决/陈旧 owner 分别映射 `FailedPrecondition` 并持久化
    expired/cancelled；成功后改写 `agents.user_id`、清空 `client_id`、按目标
    owner 清洗设备绑定、停用并改归属旧 owner 的 `agent_cron_jobs` /
    `agent_bot_providers`；private agent 另外解除非 recipient 所属 group/project
    关联与非本人创建的 task 指派；同一事务内执行 quota bindings + exclusive
    provider accounts、labels + exclusive labels、agent space、knowledge/file
    mounts（detach 不可见 + 保留项重归属/合并）、connectors（剥离凭据/解挂）、
    expertise（独占域重归属/共享域解绑）与 documents（dedicated 重归属，associated
    仅在 recipient 可见时保留 binding，不可见则解绑，duplicate binding 合并）；
    pending transfer/copy job、share、group-owned agent 仍阻断交接且请求保持
    pending。
- **权限接入**：`app/access.go` 复用 `identity.PermissionEvaluator`，直接读取
  `workspace_members` / workspaces primary owner / 全局 RBAC codes /
  `resource_permissions` general access 与 collaborator grant；新管理 RPC 全部走
  该判定，既有 CRUD 在兼容规则之上叠加 RBAC 能力上限。
- **未实现/延后（域 G）**：`UpdateAgent` 的设备绑定 / fixed execution target 校验
  （依赖 devices 与共享目标策略，任务明确延后）、subagent legacy reasoning effort
  的 model-bank 数据迁移、shared-agent model allowlist 锁、edit lock（Redis）、
  rename 通知/渠道 direct channel；`GetBuiltinAgent` 的 `DEFAULT_AGENT_CONFIG` /
  server/user 默认模型分层与 builtin avatar fallback；platform `skills` 的 builtin
  skill 转换；handover / transfer 的跨域 rehome 通知与渠道投递（行迁移已实现）；
  `queryBoundToDevice` 的有效目标
  override 合成与 `loadDeviceBoundAgents` 全链路。基线 `apps/server/src/routers/
  lambda/agent*` 的其余未在本任务范围的 procedure（编辑锁、知识库/文件挂载、
  plugin mode、async transfer job、marketplace/fork 查询、session resolve/
  default config 合成、execution target RPC）保持延后，详见交付报告。

## 跨域 rehome 与外部副作用（LOBE-831）

上述能力按冻结 schema 在现有事务内直接落库（与既有 agent store 跨表操作一致），
不引入新的 proto/RPC；跨域失败与原有写入一起回滚，可重试。

### 跨 scope Transfer / 同 workspace Ownership handover

| 聚合 | Transfer（`TransferAgents`） | Ownership handover（`AcceptOwnershipTransfer`） | 基线 |
| --- | --- | --- | --- |
| `agent_labels` / `agent_label_assignments` | 删除源 scope assignment（label 属于源注册表） | assignment 重归属；仅被本 agent 使用的 label 一并重归属 | `repositories/agentTransfer/index.ts`、`utils/agentLabelsOwnership.ts` |
| `agent_account_bindings` / `agent_provider_accounts` | binding 随 agent 迁移到目标 scope；目标用户独占的 provider account 一并迁移 | binding 重归属；仅被本 agent 使用的 account 一并重归属 | `models/agent/transferOwnership.ts`、`utils/agentQuotaBindings.ts` |
| `knowledge_bases`（`type='agent'`） | agent 专属 space 随 agent 迁移并应用目标 visibility；未迁移文档从 space 解绑 | space 重归属（`client_id` 清空） | `utils/agentSpaceOwnership.ts` |
| `agents_knowledge_bases` / `agents_files` | 随 agent 迁移 `user_id`/`workspace_id` | 先 detach recipient 不可见的 KB/file mount；保留项重归属，`agents_files` 重复 (agent,file) 合并 | `utils/agentKnowledgeMounts.ts` |
| `user_connectors` / `user_connector_tools` | 普通 agent-owned connector 与 tool 行迁移；他人凭据清空并转 disconnected 壳、Composio account 字段清除；mounted base row 解挂；`agentEval` connector 不动 | 同上（recipient 视角）；他人 mounted base row 仅移除 `mountedByAgentId` | `utils/agentConnectors.ts` |
| `expertise_bindings` / `expertise_domains` / `expertise_insights` / `expertise_runs` | binding 迁移；仅由迁移 agent 独占的域及 insights/runs 迁移，共享域留在源 scope | recipient 不可见的独占域重归属，共享域仅解绑本 agent binding | `repositories/agentTransfer/index.ts`、`utils/agentExpertise.ts` |
| `agent_documents` / `documents` / `document_histories` / `topic_documents` / `task_documents` | dedicated provenance（`agent-document://<agent>/…`、skill-management 模板）且无外部消费者的文档连同 binding/history 迁移；associated 与外部共享文档解绑；slug 冲突置空；文档树整体迁移；topic/task junction 随文档迁移或清理 | dedicated 文档与 history 重归属；associated 仅 recipient 可见时保留并重归属 binding，不可见则解绑；duplicate binding 合并到 recipient | `utils/agentDocumentsOwnership.ts` |

### Trash / purge 外部副作用

| 副作用 | 实现 |
| --- | --- |
| Worktree cleanup 记录 | `TrashAgents` 为非 hold 的 topic `ownedWorktrees` 写 `pending/trashed` 记录（镜像 `scheduleWorktreeCleanup` 在无设备可达时的结果）；`RestoreAgents` 取消本次 trash 写入的 pending 记录；`PurgeAgents` 在 cleanup 仍等待设备（<30 天）时返回 `ErrAgentWorktreeCleanupPending`（统一 TrashService 映射为 `blocked`）。 |
| Inbound webhooks | 软删即删除 agent 名下 `inbound_webhooks`（镜像 `removeByAgent`，不依赖外部 gateway）。 |
| Agent documents / uploads / 对象 | `purgeAgentsTx` 删除 agent 的 `agent_documents` binding，删除无其他 binding 的 backing `documents`（保留被其他 agent 共享的文档），再对 unreferenced 的 `agent-document` 文件走 chunk/embedding/mirror-document/async-task/global-file 清理，并调用注入的 `FileObjectDeleter` 删除对象；对象删除失败回滚整个 purge（`ErrAgentFileObjectCleanup`）。 |
| Share visitor | 删除 agent share 的 visitor 上传 `files`（`metadata.agentShare.shareId`）、`agent_share_grants` 随 share FK 级联删除，并释放对应对象。 |
| Tool-result 图片 | purge 前收集 agent 消息工具卡片引用的 `fileId`，删除消息后仅清理不再被 message/Work/history 引用的 `tool-result` 文件与对象。 |
| Agent spaces / connectors | 删除 `knowledge_bases`（`type='agent'`）并让文档 `knowledge_base_id` 经 FK 置空；agent-owned connector 随 FK 级联，其他成员的 base connector 移除 `mountedByAgentId` 标记。 |

装配：`edge/assembly/runtime.go` 将同一存储对象 deleter（`knowledge/wiring.NewFileObjectDeleter`）
注入 `agent/wiring.NewTrashPortFactory` 与 `agentapi.WithObjectDeleter`；未配置对象存储时
保持纯 DB 清理。真实 PG/API 测试见 `store/agent_rehome_store_test.go`、
`store/agent_trash_cleanup_store_test.go`、`api/agent_rehome_api_test.go` 与
`conversation/api/unified_trash_pg_test.go`。

## 验证命令

```bash
go test -p 1 -count=1 ./internal/domain/agent/...
go vet ./internal/domain/agent/...
golangci-lint run ./internal/domain/agent/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

真实 PG 测试临时库前缀 `lobe_native_agent_store_*` / `lobe_native_agent_api_*`，
TestMain 结束 `DROP DATABASE ... WITH (FORCE)` 并检查无本次运行残留；不会触碰
`lobechat_test_hl`。

## 差异与未实现范围

- **域 C AgentDocument**：只覆盖 binding + backing `documents` 元数据 CRUD；不实现
  VFS 目录树/重命名移动、模板初始化、clone/copy 全量流程、文件解析/上传/历史/
  chunk/embedding、headless editor 修复与 agent space/knowledge 挂载；`UpdateAgentDocument`
  的 `policy` 为粗粒度 JSON 替换（不做基线 normalizePolicy 合并之外的 loadRules
  深度合成）；关联既有 document 采用幂等返回既有 binding（即使已软删）；access
  5-bit 列只存储与校验范围，不实现按 channel/public 的动态读取矩阵与共享文档 scope。
- **域 C AgentShare/Grant**：不接入访问者会话/消息配额/计费/存储限额执行、设备
  allowlist/contacts 解析、featured works/profile、授权观察者通知与渠道 card/
  request 自动授予；只提供 direct grant 与统一 access 判定，不暴露计费字段执行；
  `UpdateAgentShare` 同时改 visibility 与 config 时顺序执行两次写（未合并单事务）；
  `DeleteAgentShare` 为硬删（基线产品路径的暂停用 visibility=private 保留 id/slug）；
  未实现 workspace share 审计列表/管理员 force-disable 与 view counter 自增 RPC。
- **域 C AgentLabel**：未接 `agent_label:*` / `agent:update` 细粒度 RBAC 与自定义角色，
  仅按 workspace 非 viewer 粗粒度控制；未提供按 label id 批量筛选 agent 列表的专用
  RPC（可通过 `ListAgentLabelAssignments` 过滤）；`usage_count` 每次列表实时子查询，
  未做物化缓存；标签排序固定 name asc（不支持自定义顺序）。

- 不实现 AgentRuntime / 会话执行 / 消息编排 / 真实 Cron 调度器与 River 执行 /
  history job 回放与生成 / 模型调用扣费；不启动 Transfer Job workflow；
  不接 LLM、工具、MCP；agent 域 10/10 服务已由 `internal/edge/assembly/runtime.go` 挂载。
- **域 D 缺口**：不实现真实调度器、job drain/replay、model pricing/扣费、provider
  account/binding/login 管理（配额表仅依赖既有 `agent_provider_accounts`）；
  history job 仅维护簿记与状态/关联，不执行同步/异步迁移；cron job 的 group 校验为
  粗粒度 scope，不执行 `execution_conditions`；服务已由 `internal/edge/assembly/runtime.go` 挂载；
  `DeleteAgentCronJob` 采用软删（基线模型为硬删），`Resume` 无新上限时会真正重置
  `remaining_executions`（修正基线仅保留旧值的行为）。
- **域 E 缺口**：不实现 AgentRuntime/真实操作执行、事件流/SSE、自动干预决策、
  Eval/Signal、通知推送；服务已由 `internal/edge/assembly/runtime.go` 挂载；不暴露 operation 硬删
  RPC（保留审计记录，FK 级联仅在 store/PG 层验证）；不实现 baseline 的
  `recordAgentInterventionDispatch/Preparation`、server-default relay、abandonment、
  stale redrive/child usage rollup 等专用运行辅助；不应用 tool argument edits、
  remember effects、user-settings allow-list 或 message/plugin 写侧；不维护
  resolution 的 published/acknowledged/rolled_back 运行阶段。`verify_status` /
  `verify_plan` 按冻结 schema 保留读写但已标记 deprecated。
- **域 F 缺口**：不实现真实 Eval 执行器、模型调用、评分器、River 调度、结果
  可视化、memory 抽取、外部 benchmark 导入；服务已由 `internal/edge/assembly/runtime.go` 挂载；不负责
  conversation topics/case agents 清理或 eval connector 凭据生命周期；环境
  `connectorBindings` 不实施 Node 的跨 Dataset 连接归属校验；实验无 status 列，
  仅提供关联/解绑与 detach/delete-runs 生命周期；run-topic 状态迁移比 Node 模型
  更严格（禁止终态原地回 idle/pending）。
- 不实现编辑锁（`acquireAgentLock`/`getAgentLock`/`releaseAgentLock`）、知识库/
  files 挂载（`createAgentFiles`、`toggleKnowledgeBase` 等）、plugin mode
  （`getPluginAgentModes`/`setPluginMode`）、async transfer job 查询/优先
  （`getTransferJobStatus`/`prioritizeTransferTopic`）、marketplace/fork 查询
  （`checkByMarketIdentifier`/`getAgentByMarketIdentifier`/
  `getAgentByForkedFromIdentifier`）、session reference resolve
  （`getAgentConfig`/`resolveAgentRoute`）、execution target RPC
  （`updateAgentExecutionTarget`）。
- `UpdateAgent` 已实现深度合并、params 删除、受保护字段拒绝、legacy graph 迁移、
  API binding 清洗与 inbox 清理；仍不实现设备绑定/固定执行目标校验、subagent
  legacy reasoning effort 迁移、shared-agent model allowlist 锁、rename 通知/
  渠道 direct channel。
- 权限已接入 `resource_permissions` + workspace RBAC（新管理路径走 identity
  evaluator，既有 CRUD 叠加 RBAC 能力上限）；仍不实现 admin 覆盖删除的双重确认、
  `acknowledgeForeignContent` 拦截、team pin 从 private 发布时的个人列表释放、
  可见性切换时 session group visibility 重挂与 private connector 绑定守卫。
- `ListAgents` 返回完整 Agent 行（基线 `queryAgents` 返回精简投影并做 inbox
  normalization/heteroType/isInbox）；不支持 createdAt range 过滤；
  `include_virtual=true` 时当前实现不再按 inbox 单独过滤。
- Transfer 同步重写迁移行（无异步 history backfill job，也不返回 transferJobId；
  pending job 仅作守卫）。已迁移 labels（跨 scope 解绑）、quota bindings/exclusive
  provider accounts、spaces、knowledge/data mounts、connectors/webhooks、
  expertise、agent documents（dedicated 迁移，associated 解绑）、topic/task
  document junctions 与 topic/task checkpoint 外的全部现有事务行；未实现异步
  transfer/copy history backfill job、transferJobId、通知与渠道投递、task
  checkpoint remap、historical message rewrite threshold 与 VFS 目录树重建。
  同 workspace handover 已完整实现 labels/quota/spaces/knowledge mounts/
  connectors/expertise/documents 的跨域 rehome（通知延后）；identity 通用
  `ApproveTransferRequest` 也执行部分 agent rehome，完整交接以 agent 域
  `TransferAgentOwnership` 为准（未在本任务改动 identity 域）。
- Trash/purge 已覆盖 agent + topics/topicless messages + registry，并清理 agent
  documents/uploads、share visitor 与 tool-result 文件、释放的 `global_files`
  与存储对象（`FileObjectDeleter` 端口）、agent spaces、connector 绑定/mounted
  标记与 inbound webhooks；trash 记录 owned-worktree pending cleanup，purge 在
  cleanup 仍等待设备时（30 天内）返回 blocked，restore 取消本次 trash 写入的
  pending cleanup。仍不实现真实 S3/对象存储集群、device gateway 实际删除 worktree、
  share visitor 的远程会话/消息配额清理、project/visibility 侧过滤（由统一
  TrashService 承担）与后台 sweep worker 接入 River/cron；回收站 list/count/
  restore-by-id/purge 由统一 `conversation.TrashService` 暴露（agent 走
  `agent/wiring/trash_port.go`），直接 agent RPC 已带 `deleted_by_user_id` 守卫。
- Duplicate 只复制 agent 配置，不复制会话历史（无 async copy job）；不执行
  跨域关联复制（documents/labels/quota/spaces 等）。
- AgentAccount 不实现 provider 注册表 `provision`（不会拒绝 managed provider /
  自动推断 capabilities）；不实现 managed provider 的 metadata 写保护、wake
  settings zod schema 校验；不实现 email/inbox RPC、provider send/release 调用、
  inbound 路由无作用域查询（`findByRoutingKey` / `isRoutingKeyHeld` /
  `findByIdUnscoped` / `findForInboundVerification`）；不暴露 `getCredential` 解密
  API（store 仅保留 scoped `GetCredentialCiphertext` 供内部/测试）。
- 未修改既有 Node 源码、`packages/**` 或数据库迁移。
