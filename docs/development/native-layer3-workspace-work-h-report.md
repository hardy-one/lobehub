# L3 workspace 域 H 交付报告：Work / WorkVersion / ProjectWork / ProjectKnowledgeBase（LOBE-767）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`，启动时 worktree clean） |
| 启动前基线 SHA | `d523dfe9798a0b5a797371e51f097ccce78cbcbf`（`d523dfe9798`） |
| 只读语义基线 | `/home/hardy/Workspace/LobeHub/lobehub`（分支 `next`，冻结基准 `5270b46b30a`） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-workspace-work-h` |
| 本任务分支 | `refactor/native-layer3-workspace-work-h`（从上述基线创建，无 upstream，未 push） |
| 实现提交 SHA | `2e9ef1cd10138939f686737881ffd1bf9dbd40f2`（`2e9ef1cd101`） |
| 实现提交主题 | `✨ feat(workspace): add Work and project knowledge base stores and APIs (LOBE-767)` |
| 报告提交 | 本报告随后的 `📝 docs(workspace)` 提交（未 push） |

主线 worktree 与只读基线均未写入；本分支未 push。

## 2. 交付范围与文件

- **Proto 契约**：新增独立 `proto/lobehub/v1/workspace/work.proto`（复用
  `workspace.proto` 的 `NullableString`），定义 `lobehub.v1.workspace.WorkService`
  共 21 个 unary RPC，字段严格对应冻结 schema：
  - Work：`CreateWork`、`GetWork`、`ListWorks`、`UpdateWork`、`UpdateWorkStatus`、
    `DeleteWork`、`RestoreWork`、`PurgeWork`（`public.works`）。
  - WorkVersion：`CreateWorkVersion`、`GetWorkVersion`、`ListWorkVersions`、
    `PublishWorkVersion`、`DeleteWorkVersion`（`public.work_versions`）。
  - ProjectWork：`ListProjectWorks`、`AddProjectWork`、`UpdateProjectWork`、
    `RemoveProjectWork`（`public.project_works`，响应内嵌关联 `Work`）。
  - ProjectKnowledgeBase：`ListProjectKnowledgeBases`、`AddProjectKnowledgeBase`、
    `UpdateProjectKnowledgeBase`、`RemoveProjectKnowledgeBase`
    （`public.project_knowledge_bases`）。
  - 生成物一并提交：`gen/go/lobehub/v1/workspace/work*.go`、
    `gen/go/lobehub/v1/workspace/workspacev1connect/work.connect.go`、
    `gen/ts/lobehub/v1/workspace/work_{pb,connect}.ts`、Rust workspace 生成文件。
- **Core（无 I/O）**：`internal/domain/workspace/core/work.go` + `work_test.go`：
  Work 默认值（private / 分页 30/100、版本与关联分页 50/100）、visibility/change_type
  校验、knowledge base dedicated type 判定（`agent`/`project` 排除）、长度/分页上限。
- **Store（真实 PostgreSQL）**：
  - `store/work_records.go`：四张表投影、nullable/JSONB/decimal 扫描与输入记录。
  - `store/work_scope.go`：workspace/personal scope、读 active member / 写非 viewer、
    work ownership + visibility + live 过滤、project 可见性 + project viewer 守卫、
    knowledge base scope/visibility/dedicated 过滤、keyset cursor、LIKE 转义、UUID
    校验与 work 错误映射。
  - `store/work_store.go`：`WorkStore`（Work CRUD/status/软删恢复/彻底删除 +
    WorkVersion 分配/幂等去重/历史/发布/删除）。
  - `store/project_work_store.go`：`ProjectWorkStore`（`project_works` 关联
    list/add(upsert)/update/remove）。
  - `store/project_knowledge_base_store.go`：`ProjectKnowledgeBaseStore`
    （`project_knowledge_bases` 关联 list/add(upsert)/update/remove）。
  - `store/errors.go`：新增 13 个 work sentinel 与 `conflictSentinels` 约束映射；
    `store/fixtures_test.go` 清理新表。
- **App**：`internal/domain/workspace/app/work_service.go`：`WorkService` 门面，复用
  `Actor` / `ServiceOption` / `WithClock`，按请求构造三个 store；校验 actor 与分页
  默认值/上限。
- **API**：`internal/domain/workspace/api/work_handler.go`、`work_mapping.go`、
  `work_errors.go`：`WorkHandler`（`NewWorkHandler` / `Handler` / `Mount`），
  actor 仅来自 `kernel.ActorContext`，请求校验、proto 映射与 Connect 错误映射。
- **测试**：`core/work_test.go`；`store/work_store_test.go`、
  `store/work_version_store_test.go`、`store/project_work_store_test.go`、
  `store/project_knowledge_base_store_test.go`、`store/work_fixtures_test.go`；
  `api/work_handler_pg_test.go`、`api/work_relation_handler_pg_test.go`、
  `api/work_handler_auth_test.go`、`api/work_test_support_test.go`。
- **文档**：`internal/domain/workspace/README.md`、`store/README.md`（§9）、
  `api/README.md`（§9）、`app/README.md` 与本报告。

## 3. 基线映射（基线 lobehub → 本实现）

| 基线对象 / 行为 | 基线位置 | 本实现 |
| --- | --- | --- |
| `works` / `work_versions` schema、唯一索引与级联 | `packages/database/src/schemas/work.ts`；`db/schema.sql` | `store/work_store.go`、`work_records.go`、`errors.go`；严格按冻结列/索引，无迁移 |
| Work 查询/资源身份与作用域 | `WorkModel` / `workOwnership`；`utils/workspace.ts` `buildWorkspaceWhere` | `store/work_scope.go` ownership + visibility + live；`WorkStore.FindByID/List` |
| `listByWorkspace`（catalog/过滤/keyset） | `models/work/queries.ts` `listByWorkspace` | `WorkStore.List`：type / resource_type / visibility / status / origin_topic_id / origin_agent_id / search + `updated_at DESC, id DESC` cursor（默认 30、上限 100） |
| `listVersions` | `models/work/queries.ts` `listVersions` | `WorkStore.ListVersions`：version DESC + offset/limit + total（默认 50、上限 100） |
| `registerWorkVersion`（身份/版本号/`toolCallId` 去重/当前投影/唯一重试） | `models/work/writes.ts` | `WorkStore.CreateVersion`：work 行锁、`max(version)+1`、同 `tool_call_id` 返回已有版本、同事务更新 `current_version_id` 与卡片投影、唯一冲突重试 5 次 |
| `deleteWork` / 回收站软删 | `models/work/writes.ts`、`TRASH_AWARE_TABLES` | `WorkStore.SoftDelete`（`is_deleted` + `deleted_at`）/`Restore`/`Purge`（FK 级联 versions/project_works） |
| Project `listWorks/addWork/removeWork` | `models/project/index.ts` | `ProjectWorkStore.List/Add/Update/Remove`；upsert 保留 id/added_by/created_at |
| Project `listKnowledgeBases/addKnowledgeBase/updateKnowledgeBase/removeKnowledgeBase`、`assertSharedResource`、`isUserKnowledgeBase` | `models/project/index.ts`；`utils/knowledgeBaseType.ts`；`models/projectOverview` | `ProjectKnowledgeBaseStore.List/Add/Update/Remove`：KB scope/visibility/非 dedicated/live 过滤，public workspace project 仅接受 public KB |
| Router 写权限与 project viewer 边界 | `apps/server/src/routers/lambda/project.ts`（`projectWriteProcedure` / `projectModelOptions`）、任务域 `projectAccess` | `workScope.authorize`（workspace 读 member / 写非 viewer）+ `projectAccess`（public / 创建者 / 活跃 `project_members`，写拒绝 project viewer） |

## 4. 关键行为、差异与缺口

- **作用域与可见性**：actor/workspace 仅来自 `kernel.ActorContext`；workspace 读要求活跃
  成员（含 viewer），写要求 owner/admin/member；personal 模式（空 workspace）按
  `user_id` 隔离。Work 读按 `visibility`（public 对成员可见，private 仅所有者）并排除
  `is_deleted IS TRUE` 或 `deleted_at IS NOT NULL` 的行；跨 workspace/personal 互不可见。
- **Work 身份与冲突**：创建默认 visibility=`private`；空 id 生成 `wk_` + 12 位
  `kernel.NewPrefixedID`。唯一索引 `works_resource_user_scope_unique` /
  `works_resource_workspace_scope_unique`（含 share-topic 键）冲突映射
  `ErrWorkResourceConflict`（`AlreadyExists`）；`works_pkey` 冲突映射 `ErrWorkIDConflict`。
- **版本唯一与幂等**：版本号在 `works FOR UPDATE` 行锁内 `max(version)+1` 分配，版本插入
  与 Work 投影更新同事务；`(work_id, tool_call_id)` 已存在时返回既有版本
  （`created=false`）且不改 Work 投影；`(work_id, version)` / `(work_id, tool_call_id)`
  / `works` 唯一冲突最多重试 5 次后映射 `AlreadyExists`。`change_type` 仅
  `created`/`updated`；`cumulative_cost` 为 `numeric(20,6)` decimal string。
- **发布/状态**：`PublishWorkVersion` 切换 `current_version_id` 并复制该版本的
  title/description/identifier/status/url 与 tool 字段到 Work 投影，可覆盖/清空
  `works.status`；不可变版本行本身不重写。`DeleteWorkVersion` 拒绝删除当前版本
  （`FailedPrecondition`）；非当前历史版本可删。
- **软删/恢复/级联**：`DeleteWork` 仅打 `is_deleted=true, deleted_at=now`，版本与项目
  关联保留；`RestoreWork` 清空两列恢复卡片；`PurgeWork` 硬删 Work 并由 FK 级联清理
  `work_versions` / `project_works`（同时覆盖 `goal_node_work_versions`、
  `agent_delivery_works` 的 schema 级联/SET NULL）。软删 Work 不出现在项目 Work 列表。
- **项目 Work 关联**：需 project 可见可写（非 viewer / 非 project viewer）且 Work 在
  调用者 scope 可见；`(project_id, work_id)` upsert 仅更新 `sort_order`/`updated_at`，
  保留 id/added_by/created_at/workspace_id；列表 join 可见 live Work 并按
  `sort_order, created_at, id` 排序；解绑只删绑定不删 Work。
- **项目知识库关联**：需 project 可见可写且 KB 在 scope 可见、live、非 `agent`/`project`
  专用类型；共享 public workspace project 只接受 public KB（对齐基线
  `assertSharedResource`，否则 `InvalidArgument`）；upsert 仅更新
  `enabled`/`sort_order`/`updated_at`；列表 join 过滤不可见/私有他人/专用/回收站 KB；
  解绑保留 `knowledge_bases` 行；删除 KB 由 FK 级联绑定。
- **权限守卫差异（有意）**：基线 `WorkModel.deleteWork` 仅允许本人删除因其端点无独立
  RBAC 门禁；本实现 `DeleteWork`/`RestoreWork`/`PurgeWork` 走 workspace editor 权限
  + Work 可见性（private 仍仅所有者可见），与同域 Task/Project store 一致；viewer 与
  非成员一律 `PermissionDenied`/`NotFound`。
- **能力缺口（不在本任务范围）**：
  - 未实现 Work 类型 opt-in 读门禁（`includeFileWorks` / `includeArtboardWorks` /
    `includeLiveReportWorks`）、`resourceLiveFilter` 对 task/document/file 后端的实时
    存在性过滤、provider tool-result 归一化与 registration 编排（skill/shell/file/
    canvas/artboard/goal_report 等注册路径）。
  - 未实现 canvas/artboard 发布副作用、goal/delivery 引用守卫、object storage 文件内容、
    project 评审工作流、自动审核/部署、TrashService 回收站登记与审计。
  - 未把 `WorkService` 挂载到 `internal/edge/assembly` / `cmd/lobe-core`（由后续装配任务
    完成）；未改动既有 `WorkspaceService` / `ProjectService` / `TaskService` /
    `GoalService` RPC 行为。
  - Store 保留完整 `description`/`content` 快照，不执行基线写时 120/65536 字符截断
    （preview 截断留给展示投影）；`ListWorks` 对非法 cursor 采用基线容错（回退首页）。

## 5. 真实 PG 测试矩阵

所有测试使用临时库 `lobe_native_workspace_store_*` / `lobe_native_workspace_api_*`
（PostgreSQL 17+，`TEMPLATE template0` + Goose 全量迁移；`TestMain` 结束时
`DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留；不触碰 `lobechat_test_hl`），串行
`-p 1` 执行。

| 测试文件 | 覆盖 |
| --- | --- |
| `core/work_test.go` | visibility/change_type 默认与校验、dedicated KB type、分页/长度边界 |
| `store/work_store_test.go` | Work 创建默认/显式字段/`wk_` id/元数据、唯一资源与 id 冲突、FK 引用失败、workspace/personal/跨 workspace/private 可见性、viewer 写拒绝、三态更新/清空/元数据、状态设置/清空、type/resource/visibility/status/origin/search/literal `%` 过滤、keyset 分页与非法 cursor 容错、软删/恢复/彻底删除、nil DB、context cancel |
| `store/work_version_store_test.go` | 版本 1..N 分配与 current 投影、decimal cost/usage/metadata 往返、`tool_call_id` 幂等去重、按版本号/版本 id 查询、历史排序与 offset/limit/total、发布历史版本切换/状态覆盖/清空、当前版本删除拒绝、历史版本删除、权限/跨 scope/FK/非法数字/非法 change_type、Purge 级联 versions+project_works |
| `store/project_work_store_test.go` | 绑定与 upsert 保留字段、重复 id 冲突、private project 可见性（创建者/项目成员/非成员）、project viewer 与 workspace viewer 拒绝、跨 workspace/personal 隔离、列表 join 可见 live Work 与排序/分页、软删 work 隐藏与恢复、Update 缺失/权限、Remove 幂等与保留 Work、项目删除 FK 级联、nil DB/context cancel |
| `store/project_knowledge_base_store_test.go` | KB 绑定默认值与 upsert 保留字段、重复 id 冲突、共享 public project 仅 public KB、dedicated/trashed/cross-scope/missing KB 拒绝、project/workspace viewer 拒绝、personal scope 隔离、列表 join 过滤私有他人/专用/回收站 KB 与排序/分页、Update 缺失/权限、Remove 保留 KB 行、KB 删除级联绑定、nil DB/context cancel |
| `api/work_handler_pg_test.go` | ConnectRPC 端到端：CreateWork/GetWork/ListWorks/UpdateWork/UpdateWorkStatus、版本创建/幂等/查询/历史分页/发布/删除守卫、软删恢复彻底删除、private/cross-workspace/NotFound/PermissionDenied/InvalidArgument/AlreadyExists/Unauthenticated、列表过滤与 keyset 分页 |
| `api/work_relation_handler_pg_test.go` | ProjectWork 关联/upsert/排序/分页/更新/解绑/权限/跨 scope；ProjectKnowledgeBase 关联/upsert/共享资源校验/专用与回收站过滤/列表分页/更新/解绑/权限/跨 scope；personal scope 隔离 |
| `api/work_handler_auth_test.go` | 全部 21 个 RPC：缺失 actor 与 anonymous → `Unauthenticated`；nil DB → 固定 `Internal "internal error"` |

## 6. 门禁原始输出

以下在实现提交 `2e9ef1cd10138939f686737881ffd1bf9dbd40f2` 上执行：

```text
== go test ==
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	30.917s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.002s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	17.596s
TEST_EXIT=0
== go vet ==
VET_EXIT=0
== golangci-lint ==
0 issues.
LINT_EXIT=0
== go build ==
BUILD_EXIT=0
== CGO_ENABLED=0 go build ==
CGO0_BUILD_EXIT=0
== make gen-check ==
GEN_CHECK_EXIT=0
cd proto && buf generate
sqlc generate
```

补充检查：

```text
$ gofmt -l internal/domain/workspace/api/work_*.go internal/domain/workspace/app/work_service.go \
    internal/domain/workspace/core/work*.go internal/domain/workspace/store/work*.go \
    internal/domain/workspace/store/project_work_store*.go \
    internal/domain/workspace/store/project_knowledge_base_store*.go
（无输出；仅基线既有未格式化文件 api/task_test_support_test.go 未改动）

$ git status --short
（无输出）

$ docker exec lobe-postgres psql -U postgres -tAc \
    "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%' ORDER BY 1"
（无输出，无临时库残留）
```
