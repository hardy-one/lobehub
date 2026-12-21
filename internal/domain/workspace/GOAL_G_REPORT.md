# LOBE-766（L3 workspace 域 G：Goal + GoalGraph/Subscription/Share/Trace）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-workspace-goal-g`
- 分支：`refactor/native-layer3-workspace-goal-g`（从基线创建，无 upstream，未 push）
- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`，分支
  `refactor/native-backend`，启动前确认并记录的 HEAD：
  `d523dfe9798a0b5a797371e51f097ccce78cbcbf`
  ```text
  d523dfe9798 🔀 merge(conversation): integrate Layer 3 conversation TrashService E (LOBE-764)
  8d06b0debef 🔀 merge(edge): integrate Layer 3 cmd/lobe-core assembly D (LOBE-763)
  ```
- 交付实现 commit：
  `6fe62bdaf34aceb2287e6467b8de4a088d3f2b2b`
  `✨ feat(workspace): add goal graph, share, subscription and trace store APIs (LOBE-766)`
- 本报告与 workspace/store/api README 更新随后以 docs commit 落在同一分支；最终 HEAD 以
  `git log -1` 为准。
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）。

## 2. 范围与文件

- 新增独立 proto（不修改既有 workspace/project/task proto 行为）：
  - `proto/lobehub/v1/workspace/goal.proto`：`GoalService` 31 个 unary RPC，字段对应冻结
    schema 列；JSONB 使用 `Struct`/`Value`，nullable 使用 proto3 `optional` 与
    `GoalNullable*` 三态包装。
  - 生成物：`gen/go/lobehub/v1/workspace/goal{,_grpc}.pb.go`、
    `gen/go/lobehub/v1/workspace/workspacev1connect/goal.connect.go`、
    `gen/ts/lobehub/v1/workspace/goal_{pb,connect}.ts`、
    `gen/rust/lobehub/v1/workspace/lobehub.v1.workspace{,.tonic}.rs`。
- Core（无 I/O）：`core/goal.go`、`core/goal_test.go`。
- Store（真实 PG）：`store/goal_scope.go`、`store/goal_records.go`、
  `store/goal_store.go`、`store/goal_graph_store.go`、`store/goal_share_store.go`、
  `store/goal_subscription_store.go`、`store/goal_trace_store.go`；
  `store/errors.go` 追加 goal sentinel 与唯一约束映射。
- Store 测试：`store/goal_fixtures_test.go`、`store/goal_store_test.go`、
  `store/goal_graph_store_test.go`、`store/goal_share_subscription_trace_store_test.go`。
- App：`app/goal_service.go`。
- API：`api/goal_handler.go`、`api/goal_mapping.go`、`api/goal_errors.go`；真实 PG 测试
  `api/goal_handler_pg_test.go`、
  `api/goal_graph_share_subscription_handler_pg_test.go`、
  `api/goal_test_support_test.go`。
- 文档：`internal/domain/workspace/README.md`、`store/README.md` §9、`api/README.md` §9、
  本报告。
- 表：仅使用冻结 schema 的 `public.goals`、`goal_nodes`、`goal_edges`、
  `goal_node_decisions`、`goal_node_work_versions`、`goal_events`、`goal_shares`、
  `goal_subscriptions`、`goal_traces`，并读取 `projects` / `project_members` /
  `workspace_members` / `workspaces` / `tasks` / `works` / `work_versions` / `widgets` /
  `widget_versions` / `widget_runs` / `metrics` / `briefs` / `acceptances` 做权限、
  来源与结算校验；**不新增表、字段或迁移**。

## 3. 基线映射（基线 lobehub → 本实现）

| 基线对象 / 行为 | 基线位置 | 本实现 |
| --- | --- | --- |
| `GoalModel.create` / `findById` / `update` / `updateStatus` / `delete` / `list` | `packages/database/src/models/goal.ts`；`apps/server/src/services/goal/GoalService/creation.ts`、`editing.ts`、`lifecycle.ts` | `store/goal_store.go` `Create`（种子 problem 节点 + created 事件）/`FindByID`/`Update`（三态 patch + 根节点改名）/`UpdateStatus`/`Delete`/`List`（graph-only、archived tab、过滤/分页/roll-up）；`app/goal_service.go`；API `CreateGoal`…`RestoreGoal` |
| `GoalArchiveModel.archive` / `unarchive` | `packages/database/src/models/goalArchive.ts` | `store/goal_store.go` `Archive`（achieved/canceled + COALESCE archived_at） / `Restore`；`GoalArchivedError` → `ErrGoalArchived`（FailedPrecondition） |
| `GoalGraphModel.getGraph` / `listEvents` / `createNode` / `createNodeOnce` / `createEdge` / `removeDraftNodes` / `removeDraftEdges` / `bindTask` / `updateNodeDescription` / `updateNodeStatus` | `packages/database/src/models/goalGraph.ts` | `store/goal_graph_store.go` `GetGraph`/`ListEvents`（毫秒 keyset cursor）/`CreateNode`/`CreateEdge`/`DeleteNodes`/`DeleteEdges`/`UpdateNode`（含 task 绑定、resolved_at、retired 终结与关闭 acceptances、事件轨迹） |
| `assertContainerEdge`（contains/answers 实验作用域规则） | `packages/database/src/models/goalEdgeRules.ts`；`packages/utils/src/goalGraph.ts` `experimentOwner`/`experimentMembers` | `core/goal.go` `ValidateContainerEdge` + `core/goal_test.go`；由 `CreateNode` 种子边与 `CreateEdge` 调用 |
| `GoalGraphModel.attachWorkVersion` / `listProducedWorkIds` / `recordGoalStatus` / `recordGoalUpdate` | `packages/database/src/models/goalGraph.ts` | `store/goal_graph_store.go` `AttachWorkVersion`；`UpdateStatus`/`Update` 事件；`goal_node_work_versions` + `works`/`work_versions` 可见性校验 |
| `GoalGraphModel.createDecision` / `resolveDecision` / `cancelDecision` / `settleDecisionBriefs` | `packages/database/src/models/goalGraph.ts` | `store/goal_graph_store.go` 同名决策流（node 唯一决策、pending 状态机、节点联动、`briefs` 结算、事件） |
| `GoalShareModel.create` / `updateVisibility` / `deleteByGoalId` / `getByGoalId` / `findByShareId` / `findByShareIdWithAccessCheck` / `incrementViewCount` | `packages/database/src/models/goalShare.ts`；`apps/server/src/routers/lambda/goalShare.ts` | `store/goal_share_store.go` `CreateShare`（22 位 share token、goal creator 恒为 owner、重复 create 同步 visibility）/`GetShareByGoal`/`UpdateShareVisibility`/`DeleteShareByGoal`/`GetSharedGoal`（trashed 过滤、private 仅 owner、非 owner 自增 page_view_count） |
| `GoalSubscriptionModel.disableForGoal`；`GoalSubscriptionService.bind` / `update` / `setEnabled` / `list` | `packages/database/src/models/goalSubscription.ts`；`apps/server/src/services/goal/subscriptions.ts`、`subscriptionPolicy.ts` | `store/goal_subscription_store.go` `BindSubscription`/`UpdateSubscription`（revision CAS、enabled/disabled cursor 重置）/`ListSubscriptions`；wake/freshness/binding 校验与 widget/version/metric 同 scope + hash 匹配 |
| `GoalTraceModel.upsert` / `findById` / `list` | `packages/database/src/models/goalTrace.ts` | `store/goal_trace_store.go` `UpsertTrace`（ON CONFLICT goal_id 全字段）/`GetTrace`/`ListTraces`（join goals 作用域，started_at DESC） |
| workspace scope、visibility 与行级管理权限 | `packages/database/src/utils/workspace.ts`；`apps/server/src/routers/lambda/_helpers/assertWorkspaceRowManageable.ts`；`goalProcedures.ts` | `store/goal_scope.go` `goalOwnershipSQL`/`goalProjectAccess`/`requireGoalManageable`；`store/access.go` `requireActiveMember`/`requireActiveEditor`；app/api actor 注入 |
| 列表 roll-up（finding/task counts、pending decisions、sign-off） | `GoalModel.list`（`goal.ts`）及 `goalSignedOffSql` | `store/goal_store.go` `List` + `goalListRollups`（只读投影，不新增列） |
| proto 契约与生成链 | `packages/trpc` / lambda routers（无既有原生 proto） | `proto/lobehub/v1/workspace/goal.proto` + `make proto-gen`（Go/TS/Rust） |

## 4. 关键行为与差异/缺口说明

- **作用域与权限**：workspace 读要求 active member（含 viewer），`goals` 按
  `workspace_id` + visibility（public 或 creator 私有）+ `is_deleted IS NOT TRUE`；
  workspace 写要求 non-viewer editor，行级管理操作（Update/Status/Delete/Archive/
  Restore/Share 管理/Subscription Update/Trace Upsert）额外要求 creator 或 workspace
  owner；personal 模式按 user 隔离。`GetSharedGoal` 不依赖 caller workspace，link share
  可匿名读取、private 仅 share owner，非 owner 自增 page_view_count，trashed goal 不可见。
  projectId 校验复用 task 的 project 可见性 + project viewer 拒绝规则。
- **创建/更新语义**：`CreateGoal` 同事务写入 goal + 根 `problem` 节点（active）+
  created 事件；`UpdateGoal` 对 title 变更同步改名根 problem 节点并追加 updated 事件；
  `UpdateGoalStatus` 按基线进入 running 补 started_at、终态补 completed_at、归档 goal
  拒绝改变状态、追加 activated/resolved/rejected/updated 事件。
- **图与级联**：`CreateEdge` 拒绝 revises（对齐 writableEdgeKind）、自环、缺失节点、
  重复与容器规则错误；`DeleteNodes`/`DeleteEdges` 仅 draft；delete goal 由 FK 级联清理
  graph/decisions/edges/events/shares/subscriptions/traces，graph Task 行保留且
  `goal_nodes.task_id` 随节点删除消失；`retire` 节点会关闭关联 task 的 acceptances。
- **差异与缺口**：
  1. 基线 `GoalShareRouter.enable` 要求 goal 已有 wrap-up report 才允许分享；本服务
     `CreateGoalShare` 未强制该 workflow 前置条件（需要 Goal report 运行时，已在范围外）。
  2. 基线 `GoalArchiveRepository` 会连带归档 graph Tasks；本实现只归档 `goals` 行
     （Task 归档与 running 任务中止属工作流装配，不在本任务范围）。
  3. 基线 `GoalService.delete` 会先停止运行中的 task/operation；本实现仅执行数据库
     删除与 FK 级联，不触发异步任务取消（异步任务/River 范围外）。
  4. 基线 `CreateGoal` 会注入 supervision 配置、处理 criteria/seed tasks、校验 agent
     可用性并按 exploration 分支种子节点；本实现保存调用方 config 原样、校验 project/
     workspace 权限，agent 仅依赖 FK，未实现 criteria/seed tasks/exploration 播种。
  5. 基线 `GoalModel.update` 对 `config` 的 coordinator 保留槽位做选择性合并；本实现
     `UpdateGoal` 对 config 做整体 JSONB 替换（工作流状态字段不在本范围）。
  6. 基线 `ListGoals` roll-up 还包含 `totalRunCost`/`totalRunDuration`；proto 与实现
     当前包含 finding/task 计数、pending decisions、sign-off（递归 task 成本归集未实现）。
  7. 基线 `GoalGraphModel.getGraph` 会 hydrate work version 展示快照；本 proto 返回
     link 行（node/work_version/relation/timestamps），不返回 work 展示元数据。
  8. 基线 `GoalSubscriptionService.list` 会 hydrate widget/metric/trend/runs/progress；
     本 `ListGoalSubscriptions` 返回 `goal_subscriptions` 行本身。
  9. 基线 `GetSharedGoal` 对匿名访客做 `graphForClient` 脱敏并附加 acceptance 视图；
     本实现返回 share owner scope 下的原始 graph + is_owner/visibility（未做字段脱敏）。
  10. `UpsertGoalTrace` 在 API 侧要求行级管理权限（基线模型无显式行守卫）；作为更严格
      的写权限收敛记录在此。
  11. work version 可见性使用 `works` 的 workspace/user + visibility 简化规则，未重复
      task/document/artboard live-resource 二次守卫（非本域装配）。
- **未触碰既有行为**：`workspace.proto` / `WorkspaceService`、`project.proto` /
  `ProjectService`、`task.proto` / `TaskService` 既有 RPC 与实现未改动；仅向
  `store/errors.go`、`core/`、`store/`、`app/`、`api/` 追加 goal 文件与必要 sentinel。

## 5. 验收命令原始输出

以下命令在交付实现 commit `6fe62bdaf34aceb2287e6467b8de4a088d3f2b2b` 的 worktree 上执行：

```text
### go test
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	15.893s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	8.087s
EXIT=0
### go vet
EXIT=0
### golangci-lint
0 issues.
EXIT=0
### go build
EXIT=0
### CGO_ENABLED=0 go build
EXIT=0
### make gen-check
cd proto && buf generate
sqlc generate
EXIT=0
```

额外检查：

```text
$ make lint-proto
cd proto && buf lint
cd proto && buf breaking --against buf.baseline.bin
(exit 0)

$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT count(*) FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%';"
0
```

## 6. 真实 PG 测试覆盖

- `internal/domain/workspace/store`：
  - `TestGoalStoreCRUDListArchivePermissionsAndCascade`：goal CRUD、默认值/校验/冲突、
    public/private 可见性、personal/workspace 隔离、creator/owner/viewer/project 权限、
    三态更新与根节点改名、状态时间戳与事件、archive guard/restore/归档冻结、列表过滤
    分页排序/archived tab/legacy 隐藏/roll-up、project 守卫、Delete 级联。
  - `TestGoalStoreGraphNodesEdgesDecisionsEventsWorkAndDraftEdits`：节点创建/校验、
    contains/answers 容器规则、边冲突/自环/缺失/revises、节点更新/状态/resolved_at/
    retired、member 公共 goal 编辑、决策 create/resolve/cancel + briefs 结算、work
    version attach/冲突/私有可见性、事件 keyset 分页/过滤、draft 节点与边删除、task
    绑定/解绑规则。
  - `TestGoalStoreSharesSubscriptionsAndTraces`：share 创建/复用/token/visibility/
    权限/GetSharedGoal（private/link/owner/非 owner 计数/trashed）、subscription bind
    校验/source hash/策略/冲突/list/revision CAS/enable-disable、trace upsert 替换/
    get/list/可见性排序/权限、删除级联且 works 保留。
- `internal/domain/workspace/api`：
  - `TestGoalServicePGCRUDListPermissionsArchiveAndDelete`：ConnectRPC 鉴权、请求校验、
    Create/Get/Graph/Update tri-state/Status/Events/Archive/Restore/List（状态/分页/
    project/agent/topic 过滤）/Delete 权限与级联。
  - `TestGoalServicePGGraphShareSubscriptionAndTrace`：节点/边/容器规则、节点更新、
    决策 resolve/cancel、work version attach、事件 cursor/过滤/错误、share 生命周期/
    GetSharedGoal 匿名读取与计数、subscription bind/list/update 错误码、trace upsert/
    get/list、删除 goal 级联清理。
- 临时库：store 使用 `lobe_native_workspace_store_<pid>_<token>_main`，api 使用
  `lobe_native_workspace_api_<pid>_<token>_main`；`TestMain` 结束
  `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留，不触碰 `lobechat_test_hl`。
