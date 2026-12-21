# L3 Workspace 深度语义与审计埋点交付报告（LOBE-826）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 任务 | LOBE-826（依赖 LOBE-820 审计报告 §7.5 L3-WORKSPACE-DEEP） |
| 指定基线 | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite` 分支 `refactor/native-backend` HEAD `979b64ef489dd9f7bb8c9daeb4e29ead7c3c825b`（`📝 docs(integration): record Layer 3 batch 15 integration and gates (LOBE-821)`） |
| 只读语义基线 | `/home/hardy/Workspace/LobeHub/lobehub`（分支 `next`，`474667336f92967d323d01f8778ceaacd6bb9b14`；未写入） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-workspace-deep-aj` |
| 本任务分支 | `refactor/native-layer3-workspace-deep-aj`（从指定基线创建，无 upstream，未 push） |
| 实现提交 | `085a54fc72b66a07d81580c3b9091491c25c87d4`（`✨ feat(workspace): deepen task/project/goal/work semantics and audit instrumentation (LOBE-826)`） |
| 本报告提交 | 随后的 `📝 docs(workspace)` 提交（未 push） |

不修改基线 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，不修改只读 Node
仓库 `/home/hardy/Workspace/LobeHub/lobehub`，不写 `packages/` 或既有 Node 源码，不依赖
可写 subagent，不 push。

## 2. 范围与规模

- 仅修改 `internal/domain/workspace/{core,store,app,api}`、`proto/lobehub/v1/workspace/*.proto`、
  对应 `gen/` 生成物（`make gen` 生成，未手改）、workspace README 与本报告。
- 新增/变更 proto RPC：workspace 域总 RPC 由基线 **176** 增至 **191**（+15）：
  - `TaskService` 29 → 34（+5）；`GoalService` 30（字段扩展，无新 RPC）；
    `WorkService` 21（列表字段 + 语义，无新 RPC）；
    `ProjectService` 17 → 20（+3）；`ProjectWorkingDirectoryService` 5 → 10（+5）；
    `WorkspaceService` 42 → 44（+2）；`ProjectOpsService` 22、`TaskCollabService` 8、
    `WorkspaceAuditService` 2 保持不变。
- 生成物：`gen/go/**`、`gen/ts/**`、`gen/rust/**` 由 `cd proto && buf generate` 重新生成；
  `make gen-check` 通过。

## 3. 基线映射（Node 基线 → 本实现）

### 3.1 Task

| 审计项 / 基线行为 | 基线位置 | 本实现 |
| --- | --- | --- |
| `context`/`config` 深合并、`undefined` 删除 | `packages/utils/src/merge.ts`；`TaskModel.updateTaskConfig` / `updateContext`；`models/task/config.ts` `updateVerifyConfig` | `core/merge.go` `DeepMergeJSON`（嵌套对象递归合并、数组替换、`null` 删键）；`store/task_store.go` `Update` 在行锁内对 `current.Context` / `current.Config` 合并；`api/task_handler.go` 沿用 `TaskNullableStruct` |
| assignee 切换清 stale repos | `models/task/utils.ts` `withStaleReposCleared`；`packages/types/src/task/execution.ts` | `core/merge.go` `ClearTaskReposSelection`；`store/task_store.go` 在 agent 变化且本次未显式提供 `config.execution` 时清除 `repos`/`workingDirectory`/`workingDirectoryConfig`，保留 `boundDeviceId` |
| assignee / visibility 不变量 | `services/task/index.ts` `assertAgentVisibilityCompat` / `assertAssigneeUserVisibilityCompat` / `assertAssigneeUserAssignable`；`assertParentVisibilityCompat` | `store/task_deep_store.go` `validateAssigneePair` / `validateParentChange`（public task 不可指 private agent；private task 只能指创建者；workspace assignee 需活跃非 viewer；personal 只能本人；parent 不能是自身/后代，子任务不能比父任务更公开） |
| 子树可见性 + takeover 守卫 | `packages/database/src/models/task/tree.ts` `setSubtreeVisibility` / `lockWholeSubtree` / `takeOverSubtree`；`TaskSubtreeRepository.updateVisibility` | `store/task_deep_store.go` `UpdateSubtreeVisibility`：事务内 task/dependency/document 镜像；降级清非创建者 assignee 并级联 topics/comments/activities；`take_ownership` 校验隐藏 private 子树与 running task 后转移 creator、停 automation、同步 task Work owner/visibility |
| 整树归档到项目（refusal 口径） | `models/task/tree.ts` `moveUnfiledTreeToProject`；`services/task/patchValidation.ts` `projectMoveRefused` | `store/task_deep_store.go` `MoveTreeToProject`：仅无 project 根、整树无 project、拒绝 filed subtask 与跨 project 外部依赖，错误映射 `InvalidArgument` |
| 批量操作（status/字段/archive/delete） | `services/task/batch.ts` `TaskBatchService.updateFields` / `updateStatus` / `archive` / `delete`；`batchLimits.ts`（500、可批量状态） | `core/task.go` `TaskBatchMaxIDs=500` / `IsTaskBatchStatus`；`store/task_deep_store.go` `BatchUpdateTasks` / `BatchArchiveTasks` / `BatchDeleteTasks` 逐项 `updated`/`skipped` + reason；app/api 映射 `BatchTaskOutcome` |

### 3.2 Goal

| 审计项 / 基线行为 | 基线位置 | 本实现 |
| --- | --- | --- |
| config 合并（保留 runtime 键与 `rollout.spec`） | `packages/database/src/models/goal.ts` `update` | `core/merge.go` `MergeGoalConfig`；`store/goal_store.go` `Update` 使用合并结果（保留 `planningCheckpoint`/`planningProtocol`/`supervisorState`/`managerState`/`understanding`/`quotaRetryWakeAt`/`rolloutState`/`sweepBackoff` 与当前 `rollout.spec`） |
| 成本/耗时汇总 | `models/goal.ts` `graphTaskRunStats`（`task_tree` 递归 CTE + `task_topics`/`topics`） | `store/goal_store.go` `goalListRunStats` / `goalTaskOwnershipSQL`；`GoalListSummary.total_run_cost` / `total_run_duration`；API 映射与 `ListGoals` 返回 |
| 读视图 Work 快照 | `GoalGraphModel.getGraph` hydrate work version | `store/goal_graph_store.go` `listGoalWorkVersions` LEFT JOIN `work_versions`/`works`，hydrate `work_id`/`work_type`/`version`/`title`/`identifier`/`status`/`url`；proto + mapper 透出 |
| 访客脱敏 | `apps/server/src/routers/lambda/_helpers/sharedGoalView.ts` allow-list；`goalShare.ts` `getSharedGoal` | `store/goal_share_store.go` `redactSharedGoalGraph`；非 owner `GetSharedGoal` 清 owner/workspace/agent/project/config/budget/subject/deleted 字段、node 敏感字段与 decisions/events/work links，返回 `redacted=true`；owner 保持完整 |

### 3.3 Work

| 审计项 / 基线行为 | 基线位置 | 本实现 |
| --- | --- | --- |
| 类型 opt-in 读门禁 | `models/work/registry.ts` `resolveAllowedWorkTypes` / `OPT_IN_WORK_TYPES` / `ARTBOARD_OPT_IN_WORK_TYPES` / `LIVE_REPORT_OPT_IN_WORK_TYPES` | `core/merge.go` `ResolveAllowedWorkTypes` / `IsAllowedWorkType`；`store/work_store.go` `List` 以 `type = ANY(...)` 过滤；`ListWorksRequest` 新增三个 `include_*` 布尔；`goal_report` 永不列出 |
| `resourceLiveFilter` | `models/work/internal.ts` `resourceLiveFilter` | `store/work_store.go` `workResourceLiveFilterSQL`：隐藏失效/回收的 task/document/file/artboard/live_surface 引用 |
| 引用守卫 | `models/work/writes.ts` `deleteWork`（FK 级联 goal_node_work_versions）；审计项指出的 `agent_delivery_works` | `store/work_store.go` `Purge` 事务内检查 `agent_delivery_works.work_id` 与 `goal_node_work_versions → work_versions.work_id`；命中 `ErrWorkReferenced` → API `FailedPrecondition` |

### 3.4 Project / WorkingDirectory

| 审计项 / 基线行为 | 基线位置 | 本实现 |
| --- | --- | --- |
| `Move`（before/after 手动排序） | `models/project/index.ts` `move`（advisory lock + `sort_order`、保留 `updated_at`） | `store/project_deep_store.go` `Move`；`ProjectService.MoveProject`；proto `MoveProject` |
| `listOverviews` | `repositories/projectOverview/index.ts` | `store/project_deep_store.go` `ListOverviews`（所有可见项目、task 计数排除 canceled、最近 4 任务仅最新带 summary、agent 计数与前 3 成员 coordinator 优先）；proto `ListProjectOverviews` |
| `moveTask`（基线已禁用） | `routers/lambda/project.ts` `moveTask` 返回 `PRECONDITION_FAILED` | `ProjectService.MoveProjectTask` 返回 `ErrProjectTaskMoveDisabled` → `FailedPrecondition`；proto `MoveProjectTask` |
| WorkingDirectory `resolve` / `listTopics` / `associateTopic` | `models/projectWorkingDirectory.ts` `resolve` / `listTopics`；`repositories/projectDirectory/index.ts` `associateTopic` | `store/project_directory_deep_store.go` `Resolve` / `ListTopics` / `AssociateTopic`（scope + topic visibility + agent 可见性；拒绝 running、跨 project、不同目录绑定、来源路径/设备不一致；workspace visibility 校验）；proto 同名 RPC |
| `executionOrder` / `reorderExecutionEnvironments` | `repositories/projectDirectory/index.ts` `executionOrder` / `reorderExecutionEnvironments` | `store/project_directory_deep_store.go` `GetExecutionOrder` / `ReorderExecutionEnvironments`（目录 `sort_order` + `"sandbox"` 槽位；顺序必须恰好覆盖所有 runner） |

### 3.5 成员查询与守卫

| 审计项 / 基线行为 | 基线位置 | 本实现 |
| --- | --- | --- |
| `listRemovedMembers`（profile + audit 归因） | `models/workspaceMember.ts` `listRemovedMembers` | `store/workspace_member_query_store.go` `ListRemovedMembers`（owner/admin；join `users`；读取 `workspace_audit_logs` 的 `member.removed`/`member.left`，忽略早于本次 `deleted_at` 的旧周期审计）；proto `ListWorkspaceRemovedMembers` |
| `searchAssignableMembers` | `models/workspaceMember.ts` `searchAssignableMembers` | `store/workspace_member_query_store.go` `SearchAssignableMembers`（活跃 owner/admin/member，排除 viewer；nickname/name/username/email 搜索；SQL 侧 total + 有界排序）；proto `SearchWorkspaceAssignableMembers` |
| 删除/离开守卫 | `models/workspaceMember.ts` `removeMember`；`models/workspace.ts` `delete`（pending `transfer` 阻塞、`copy` 不阻塞） | 既有 `RemoveMember`/`LeaveWorkspace`/`Delete` 守卫保留并补齐测试；成员删除/离开写 `member.removed`/`member.left` 审计；`ListRemovedMembers` 以审计归因；workspace 硬删仍按冻结 FK 级联清理审计行 |

### 3.6 审计埋点（AuditLogWriter）

`app/audit_emit.go` 通过顶层 `workspace.AuditLogWriter` 端口写入
`workspace_audit_logs`（`AuditLogStore.AppendAuditLog`），workspace/actor 身份由已认证
`Actor` 或显式目标 workspace 绑定；personal scope（空 workspace）自动 no-op；metadata 走
store 的敏感键清洗与大小/深度限制。接入写路径：

- **TaskService**：`task.created/updated/deleted/archived/restored`、`task_label.*`、
  `task.dependency_*`、`task.external_link_*`、`task.document_*`、`task.topic_*`、
  `task.tree_moved`、`task.visibility_updated`、`task.batch_updated/archived/deleted`。
- **TaskCollabService**：`task.comment_created/updated/deleted`、`task.activity_appended`。
- **ProjectService**：`project.created/updated/status_updated/deleted/moved`、
  `project.member_*`、`project.environment_*`、`project.directory_*`、
  `project.topic_associated`、`project.execution_order_updated`、
  `project.work_*`、`project.knowledge_base_*`。
- **ProjectOpsService**：`project.completion_requested/accepted/rejected`、`project.reopened`、
  `project.site_*`、`project.agent_*`、`project.chat_group_*`。
- **GoalService**：`goal.created/updated/status_updated/deleted/archived/restored`、
  `goal.node_*`、`goal.edge_*`、`goal.work_attached`、`goal.decision_*`、
  `goal.share_*`、`goal.subscription_*`、`goal.trace_upserted`。
- **WorkService**：`work.created/updated/status_updated/deleted/restored/purged`、
  `work.version_created/published/deleted`、`project.work_*`、`project.knowledge_base_*`。
- **LifecycleService**：`member.joined`（邀请接受，绑定邀请 workspace）、
  `member.removed`、`member.left`。
- **WorkspaceHandler**（沿用同一 app helper）：`workspace.created/updated/
  primary_ownership_transferred`、`member.added/role_updated/profile_updated/restored/
  purged`、`member.invited`、`invitation.link_created/revoked/link_revoked/
  status_updated`。

说明：`workspaces` 硬删仍会通过冻结 FK 级联清理该 workspace 的审计行（LOBE-781 已记录），
因此删除本身不会留下可查询事件；如需保留需后续独立的审计导出/归档策略。

## 4. 真实 PG / API 测试覆盖

新增测试文件：

- `store/task_deep_store_test.go`：`context`/`config` 深度合并与 null 删除、数组替换、
  assignee 切换清 stale repos 且保留 device pin、显式 execution 优先、assignee/agent/
  private 不变量、子树可见性升级/降级（task/dependency/document/topic/comment/activity）、
  takeover 成功与隐藏 private 子树拒绝、整树归档到项目与拒绝路径、批量 update/archive/
  delete 结果。
- `store/goal_deep_store_test.go`：Goal config 合并保留 runtime 键与 `rollout.spec`、
  `List` 递归 task 子树 `totalRunCost`/`totalRunDuration`、`GetGraph` Work/version
  hydration、`GetSharedGoal` owner 完整 / 非 owner 脱敏。
- `store/work_gate_store_test.go`：list 类型 opt-in 门禁（file/artboard/live_report）、
  `resourceLiveFilter`（document/task/file 孤儿隐藏）、goal 引用拒绝 Purge、解除引用后成功。
- `store/project_deep_store_test.go`：`Move` 排序与锚点、`ListOverviews` 计数/最近任务/
  agent、目录 `Resolve`/`ListTopics`/`AssociateTopic`/execution order/reorder；
  `ListRemovedMembers` audit 归因与权限、`SearchAssignableMembers` 排除 viewer 与查询。
- `api/deep_semantics_pg_test.go`：Task 新 RPC（深合并、子树、整树、批量）及审计事件落库；
  Goal config merge、Work hydration、共享访客脱敏与审计；Work 读门禁、Purge 引用守卫与
  审计；Project move/overview/directory-topic/execution order、成员 removed/assignable
  查询、workspace/project/member/audit 事件。
- `core/merge_test.go`：`DeepMergeJSON`、`MergeGoalConfig`、`ClearTaskReposSelection`、
  `ResolveAllowedWorkTypes` 纯单测。

既有 `workspace` 测试同步更新两处测试夹具（Work 列表现在受 `resourceLiveFilter` 约束，
`document`/`task` 测试插入对应 backing row；旧 `note` 类型改为 legacy `external` 以继续
验证默认 private 语义）。

## 5. 门禁原始输出

在 clean worktree、实现提交 `085a54fc72b66a07d81580c3b9091491c25c87d4` 上执行（完整
PATH 指向 `lobehub-native-rewrite/.tools/bin`、`.tools/cargo/bin`、
`tools/ts/node_modules/.bin`）：

```text
=== git ===
085a54fc72b66a07d81580c3b9091491c25c87d4
=== go test ===
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	28.321s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.463s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/wiring	[no test files]
TEST_EXIT=0
=== go vet ===
VET_EXIT=0
=== golangci-lint ===
0 issues.
LINT_EXIT=0
=== go build ===
BUILD_EXIT=0
=== CGO0 build ===
CGO0_EXIT=0
=== make gen-check ===
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
=== buf ===
BUF_EXIT=0
=== dbs ===
lobe_native_integration_store_323233_ff1bdcdf_main
DB_QUERY_EXIT=0
lobechat_test_hl
```

```text
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%' ORDER BY 1;"
(no rows)
WORKSPACE_DBS_EXIT=0

$ docker exec lobe-postgres psql -U postgres -Atc \
    "SELECT datname, count(*) FROM pg_stat_activity WHERE datname LIKE 'lobe_native_%' GROUP BY datname;"
lobe_native_integration_store_323233_ff1bdcdf_main|2
```

`lobe_native_integration_store_323233_ff1bdcdf_main` 属于并发 `integration` 测试（有其他
连接在使用，非本任务临时库），未强行删除；本任务所有 `lobe_native_workspace_*` 临时库已
由 `TestMain` DROP 并核对为 0 行；`lobechat_test_hl` 始终保留。

## 6. 明确延后项（不依赖 AgentRuntime/gateway/外部服务之外不可落地部分）

以下项属于 gateway / AgentRuntime / 外部服务或工作流运行期，按审计 §7.5 的边界在本次明确
延后，未伪造实现：

1. **WorkingDirectory**：`deviceGateway.statPath` 的 `bind`/`relocate`/`moveTopic`/
   `startTopic` 设备路径探测与 topic↔device 绑定校验；environment auto-ensure、实例
   (`environment_instances`) 创建/启用校验、`project_environments` 默认实例与仓库配置
   (`attachRepository`/`saveEnvironment`/`attachEnvironment`)；目录路径按设备 platform
   归一化；topic start 的 agent snapshot/LLM 配置与 sandbox placement。
2. **Project**：创建时自动主 agent/default channel/default team/环境；`replaceCoordinator`
   及文件回收；completion review 的 LLM/通知/自动部署/验收运行；ProjectSite 自动
   acceptance/verify_run/部署；Project/WorkingDirectory 的 S3 清理与执行平面清理；
   project 创建/更新的 `privatizeProjectGoals` 级联（跨 goal/task 工作流）。
3. **Task**：`TaskShare`、`TaskAcceptance`、`TaskChatGroup`、自动调度/心跳 tick、
   origin 同步校验、channel delivery 校验、`copyTaskToWorkspace`、acceptance repair；
   批量操作中的 edit-lock/Redis 并发锁与 undo/revert、批量 delete 的回收站语义
   （冻结表无软删列）。
4. **Goal**：wrap-up report 前置检查（`CreateGoalShare`）、criteria/seed task/exploration
   播种、supervision/manager 运行时状态机、graph Task 归档/取消、LLM 评审与自动
   acceptance 部署、Goal 列表的 subscription/widget/metric 读视图 hydrate。
5. **Work**：provider tool-result 归一化与 registration 编排（skill/shell/file/canvas/
   artboard/goal_report）、canvas/artboard 发布副作用、对象存储文件内容、project 评审
   工作流/自动审核/TrashService 登记、Work 的 live 资源二次可见性检查与 owner 迁移
   （除 task Work 的子树同步外）。
6. **Workspace / 成员**：gateway 在线 socket 反注册、邀请接受/成员变更邮件与实时通知、
   限流、API key/connector 设置助手、workspace plan/billing 写操作、messenger 账号身份
   参与 assignable 搜索、审计导出/归档/保留清理 worker/SIEM/合规报表。
7. **全局**：所有域的 Redis 运行态、后台 River 工作流、设备 gateway、对象存储、外部
   IM/SMTP/Market 与 edge/cmd 装配变更（本次未改 `internal/edge/assembly`，沿用既有
   13 个 workspace 服务全挂载）。

## 7. 收尾状态

- 实现提交：`085a54fc72b66a07d81580c3b9091491c25c87d4`；报告提交随后落在同一分支。
- `git status --porcelain` 在本报告提交后为空；分支无 upstream，未 push。
- 未触碰 `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`、`/home/hardy/Workspace/LobeHub/lobehub`、
  `lobechat_test_hl`；本任务临时库 `lobe_native_workspace_*` 无残留。
