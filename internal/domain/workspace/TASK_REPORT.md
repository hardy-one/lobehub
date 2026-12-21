# LOBE-760（L3 workspace 域 F：Task 聚合）交付报告

## 1. 交付版本与工作区

- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-workspace-task-f`
- 分支：`refactor/native-layer3-workspace-task-f`（无 upstream，未 push）
- 主线基线：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支
  `refactor/native-backend`），创建前确认 HEAD：
  `739a9cd83f69a9c3be82839f9b7c5254f9d00a4a`
  ```text
  739a9cd83f6 🔀 merge(knowledge): integrate Layer 3 knowledge FTS sync B (LOBE-757)
  77ff29ae6bc 🔀 merge(integration): integrate Layer 3 integration connector D (LOBE-756)
  ```
- 交付实现 commit：
  `6fbd94f8d85babbce3028c7ca0666d3a8602bbe3`
  `✨ feat(workspace): add task, label, dependency, link, document and topic stores APIs (LOBE-760)`
- 本报告、workspace README 与 store/api README 更新随后以 docs commit 落在同一分支；
  最终 HEAD 以 `git log -1` 为准。
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）。

## 2. 范围与文件

- 新增独立 proto，不修改既有 `workspace.proto` / `WorkspaceService` 行为：
  - `proto/lobehub/v1/workspace/task.proto`：`TaskService` 29 个 unary RPC，覆盖 task
    CRUD/查询/分页过滤、归档/恢复、label registry 与挂解、dependency、external link、
    document、topic 关联；字段严格对应冻结 schema 列。
  - 生成物：`gen/go/lobehub/v1/workspace/task{,_grpc}.pb.go`、
    `gen/go/.../workspacev1connect/task.connect.go`、`gen/ts/lobehub/v1/workspace/task_{pb,connect}.ts`、
    `gen/rust/lobehub/v1/workspace/lobehub.v1.workspace{,.tonic}.rs`。
- Core（无 I/O）：`core/task.go`、`core/task_test.go`、`core/rules.go`（新增 `IsEditorRole`）。
- Store（真实 PG）：
  - `store/task_records.go`、`store/task_scope.go`、`store/task_store.go`、
    `store/task_label_store.go`、`store/task_dependency_store.go`、
    `store/task_document_topic_store.go`。
  - `store/access.go`（新增 `requireActiveEditor`）、`store/errors.go`（task/label/dependency/
    link/document/topic/project/archive sentinel 与唯一约束映射）。
  - 测试：`store/task_fixtures_test.go`、`store/task_store_test.go`、
    `store/task_label_store_test.go`、`store/task_relation_store_test.go`。
- App：`app/task_service.go`（scope/member/project 守卫、分页与枚举校验、状态/归档/关联编排）。
- API：`api/task_handler.go`、`api/task_label_handler.go`、`api/task_relation_handler.go`、
  `api/task_mapping.go`、`api/task_errors.go`；真实 PG 测试
  `api/task_handler_pg_test.go`、`api/task_relation_handler_pg_test.go`、
  `api/task_test_support_test.go`。
- 文档：`internal/domain/workspace/README.md`（新建）、`store/README.md`（追加 §7）、
  `api/README.md`（追加 §7）、本报告。
- 表：仅使用冻结 schema 的 `public.tasks`、`public.task_labels`、
  `public.task_label_links`、`public.task_dependencies`、`public.task_external_links`、
  `public.task_documents`、`public.task_topics`，并读取 `projects` / `project_members` /
  `documents` / `topics` / `workspace_members` / `users` 做作用域与权限校验；
  **不新增表、字段或迁移**。

## 3. 基线映射（基线 lobehub → 本实现）

| 基线对象 / 行为 | 基线位置 | 本实现 |
| --- | --- | --- |
| `TaskModel.create`（seq 分配、project 前缀 identifier、父子 project 约束、工作区/个人 scope、retry） | `packages/database/src/models/task/index.ts` `create`；`models/task/rows.ts` `insertWithNextSeq`；`utils.ts` `DEFAULT_TASK_IDENTIFIER_PREFIX` | `store/task_store.go` `Create` / `createOnce`；`store/task_scope.go` `projectAccess`；`core/task.go` `TaskIdentifier` / `TaskIdentifierPrefix` |
| `TaskModel.findById` / `findByIds` / `resolve` / `resolveRefs` | `models/task/queries.ts` `findById`；`models/task/refs.ts` `resolveRefs` | `store/task_store.go` `FindByID` / `FindByReference`（`task_` 前缀按 id，其余按大写 identifier） |
| `TaskModel.update`（patch、状态时间戳、assignee 等） | `models/task/index.ts` `update`；`models/task/rows.ts` `writeRow`；状态服务 `statusTransitions.ts` | `store/task_store.go` `Update`（`Optional` 三态；running/terminal 自动补 `started_at`/`completed_at`）；`app/task_service.go` `UpdateTask` |
| `TaskModel.list` / `listWithTotal` / 过滤与分页 | `models/task/queries.ts` `list`；`models/taskListFilters.ts` `buildTaskListFilters` / `buildTaskFilterConditions` | `store/task_store.go` `List` / `buildTaskListConditions`；`app/task_service.go` `ListTasks`；proto `ListTasksRequest` |
| `TaskModel.delete` / `deleteAll` / 子任务与关联级联 | `models/task/rows.ts` `deleteTask`；`schemas/task.ts` FK CASCADE / SET NULL | `store/task_store.go` `Delete`；依赖 schema FK 级联清理 5 组关联表并将子 task `parent_task_id` 置空 |
| `TaskArchiveModel.archive` / `archiveMany` / `unarchive` / `unarchiveMany`；`isTaskArchiveBlocked` | `models/taskArchive.ts`；`packages/types/src/task/archive.ts`；`task/lifecycle.ts` `archive` | `core/task.go` `IsTaskArchiveBlocked`；`store/task_store.go` `Archive` / `Restore`；API `ArchiveTask` / `RestoreTask`（失败 `FailedPrecondition`） |
| `TaskLabelModel.query` / `create` / `update` / `delete` / `findById(s)` / `findByNames` / `changeTaskLabels` / `addTaskLabels` / `removeTaskLabels` / `setTaskLabels` / `getTaskLabels` / `getLabelsForTasks` | `models/taskLabel.ts`；`schemas/taskLabel.ts`（名称大小写唯一索引、group 约束） | `store/task_label_store.go` 全部对应方法；`app/task_service.go` label 方法；API 8 个 label RPC；`ListTaskLabels` 复用可见未归档 task 的 usage 统计 |
| `TaskModel.addDependency` / `removeDependency` / `getDependencies` / `getDependents`（同 project 边界） | `models/task/index.ts` `addDependency`；`models/task/dependencies.ts` | `store/task_dependency_store.go` `AddDependency`（递归 CTE 环检测、重复/自依赖/跨 project 拒绝）/`RemoveDependency`/`ListDependencies` |
| `TaskExternalLinkModel.create` / `findByTaskId` / `update` / scoped unique | `models/taskExternalLink.ts`；`schemas/taskExternalLink.ts` | `store/task_dependency_store.go` `CreateExternalLink` / `GetExternalLink` / `UpdateExternalLink` / `DeleteExternalLink`（绝对 http(s) URL 校验、task 唯一与 scope 外链 id 唯一） |
| `TaskModel.pinDocument` / `unpinDocument` / `getPinnedDocuments`（document 可见性、link 镜像 task visibility、幂等） | `models/task/documents.ts`；`task/relations.ts` `pinDocument` / `unpinDocument` | `store/task_document_topic_store.go` `PinDocument` / `UnpinDocument` / `ListTaskDocuments`；`api/task_relation_handler.go` |
| `TaskTopicModel.add` / `list` / `remove` / `incrementTopicCount` | `models/taskTopic.ts`；`models/task/index.ts` `incrementTopicCount` / `updateCurrentTopic` | `store/task_document_topic_store.go` `AddTopic` / `ListTaskTopics` / `RemoveTopic`（自动 seq、幂等、维护 `tasks.total_topics`） |
| workspace scope、visibility 与权限 | `models/task/context.ts` `taskOwnership` / `childOwnership` / `seqOwnership`；router `taskProcedureWrite`（`agent:update`）与 `workspacePermission` | `store/task_scope.go` `taskOwnershipSQL` / `taskScopeSQL` / `childScopeSQL` / `labelScopeSQL` / `projectAccess`；`store/access.go` `requireActiveEditor`；`app/task_service.go` `authorizeTaskAccess` |

## 4. 关键行为与差异说明

- **作用域与可见性**：workspace 模式按 `workspace_id` + 活跃成员（读）/非 viewer
  （owner/admin/member，写）；personal 模式要求 `workspace_id IS NULL` 且按
  `created_by_user_id` / `user_id` 隔离。task 读额外按 `visibility`（public 或创建者
  private）并排除回收站（`is_deleted IS NOT TRUE`），与基线 `taskOwnership` 一致。
  seq/identifier 分配使用 visibility-blind 的 scope 查询，避免团队成员私有 task 占用的
  identifier 导致插入冲突；并发冲突最多重试 5 次。
- **项目/成员守卫**：`CreateTask` / `UpdateTask` / 列表按 project 过滤以及所有按 task id
  的关联/写操作在 app 与 store 两层校验 project 可见性（public / 创建者 /
  `project_members`）和写权限；project member role 为 `viewer` 时拒绝写。task 若绑定
  project，其 project 必须在 caller scope；父子 task 必须同 project（创建时缺省继承父
  project）。
- **归档与状态**：`UpdateTask` 在 status 进入 `running` 且未提供 `started_at` 时写入当前
  时间；进入 `completed`/`failed`/`canceled` 且未提供 `completed_at` 时写入当前时间。
  `ArchiveTask` 在事务内锁 task，并拒绝 `running` 或仍可触发的 schedule/heartbeat
  （基线 `isTaskArchiveBlocked`；paused schedule 可归档），`archived_at` 使用
  `COALESCE` 保留首次归档时间；`RestoreTask` 清空 `archived_at`。
- **Label 规则**：同 scope 名称大小写不敏感唯一（DB 唯一索引冲突映射
  `AlreadyExists`）；group 不能作为 task label，group 不能再嵌套；task 每个 group
  最多一个 label，挂入同 group 新 label 会替换旧兄弟；`SetTaskLabels` 保留未变 link 的
  `created_at`；`GetTaskLabels` 只返回 caller 可见 task 的 label；`ListTaskLabels` 的
  `usage_count` 是 `task_label_links` 叠加上可见、未归档 task 的只读投影（对齐基线
  `TaskLabelModel.query` 的 `TaskLabelWithUsage`，不是存储列）。
- **依赖 / 外链 / 文档 / Topic**：dependency 拒绝自依赖、重复、递归 CTE 成环以及跨
  project（含一边无 project 一边有 project）；external link 每 task 唯一、scope 内
  `(provider, external_id)` 唯一、URL 只允许绝对 `http(s)`；document pin 校验 document
  在 caller scope 可见、link `visibility` 镜像 task、`ON CONFLICT DO NOTHING` 幂等；
  topic add 校验 topic 可见、自动分配 `max(seq)+1`、幂等插入并仅在实际插入时
  `total_topics + 1`，remove 仅在删除行时 `total_topics - 1`（不小于 0）。
- **删除级联**：`DeleteTask` 硬删 task，由冻结 schema FK 级联清理 `task_dependencies`、
  `task_documents`、`task_external_links`、`task_label_links`、`task_topics`，`tasks`
  自引用 FK 将子 task `parent_task_id` 置 NULL；测试验证级联后各表计数为 0。
- **错误映射**：`ErrTaskNotFound` / `ErrTaskProjectNotFound` / `ErrTaskLabelNotFound` /
  `ErrTaskExternalLinkNotFound` / `ErrTaskDocumentNotFound` / `ErrTaskTopicNotFound` /
  `ErrReferenceViolation` → `NotFound`；`ErrTaskConflict` / `ErrTaskLabelConflict` /
  `ErrTaskDependencyConflict` / `ErrTaskExternalLinkConflict` → `AlreadyExists`；
  `ErrTaskArchiveBlocked` / `ErrTaskDependencyCycle` → `FailedPrecondition`；
  `ErrInvalidInput` / `ErrTaskLabelInvalid` / `ErrTaskLabelGroupConflict` /
  `ErrTaskDependencyInvalid` / `ErrTaskDependencyCrossProject` → `InvalidArgument`；
  `ErrPermissionDenied` → `PermissionDenied`；context canceled/deadline →
  `Canceled`/`DeadlineExceeded`；`ErrNilDB` / 数据库未知错误 → 固定 `Internal` 文案，
  不透传 SQL/绑定值/cause。
- **未触碰既有行为**：`workspace.proto` / `WorkspaceService` 42 个 RPC 与既有
  Workspace/Member/Team/Invitation/UserSettings 实现未改动；只在 `core/rules.go`、
  `store/access.go`、`store/errors.go` 追加共享规则与 sentinel。

## 5. 验收命令原始输出

以下命令在交付实现 commit `6fbd94f8d85babbce3028c7ca0666d3a8602bbe3` 的 worktree 上执行：

```text
$ go test -p 1 -count=1 ./internal/domain/workspace/...
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	9.837s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	3.320s
EXIT=0

$ go vet ./...
EXIT=0

$ golangci-lint run ./internal/domain/workspace/...
0 issues.
EXIT=0

$ go build ./...
EXIT=0

$ CGO_ENABLED=0 go build ./...
EXIT=0

$ make gen-check
cd proto && buf generate
sqlc generate
EXIT=0

$ cd proto && buf lint && buf breaking --against buf.baseline.bin
BUF_EXIT=0

$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%' ORDER BY 1;"
(no rows) QUERY_EXIT=0
```

说明：`go test` 的临时库名为 `lobe_native_workspace_store_*`（store 包）与
`lobe_native_workspace_api_*`（api 包），由各自 `TestMain` 的 `DROP DATABASE ... WITH (FORCE)`
清理并校验本次 run 前缀无残留；不触碰 `lobechat_test_hl`。`make gen-check` 校验
`gen/` 与 `internal/domain/identity/store` 无差异。`git status --porcelain` 在实现提交后为空；
分支未配置 upstream，未 push。

## 6. 测试矩阵摘要

- `core/task_test.go`：状态/终态判定、visibility、priority 0..4、automation/dependency 类型、
  label 名称/hex 颜色、identifier 前缀与缺省、归档守卫（running/heartbeat/schedule/paused
  schedule/terminal）、分页默认与上限。
- `store/task_store_test.go`：task create/find/findByReference/update/delete/list；
  workspace 全局 seq 与 project 前缀；private visibility 隔离；viewer 读允许写拒绝；
  跨 workspace 不可见；running/terminal 时间戳；archive/restore 与 running/heartbeat 守卫；
  status/priority/project/search/parent(含 roots)/visibility/automated/createdAt 排序/
  offset+limit/total；project private/public 与 project member viewer/member 守卫；
  personal scope；删除后子 task 解绑与不存在错误；输入校验。
- `store/task_label_store_test.go`：label 注册表 CRUD、大小写重复冲突、group/child 约束、
  label 挂解与同 group 替换、viewer 写拒绝、跨 workspace 隔离、usage count（排除私有其他
  成员与归档 task）、重命名冲突、group 冲突、删除 label 级联 link、删除 group 级联子 label。
- `store/task_relation_store_test.go`：dependency add/list/remove、重复/自依赖/环/跨 project/
  跨 workspace；external link create/get/重复/非法 URL/update/delete；document pin 幂等/
  可见性/镜像 visibility/unpin；topic add 幂等/seq/trigger/total_topics/remove/
  可见性；viewer 权限；删除 task 级联清空 5 组关联。
- `api/task_handler_pg_test.go`：ConnectRPC 端到端（h2c + httptest + 真实 PG）：未认证、
  create/get/find/list(过滤/分页)/update/archive/restore/delete、嵌套 `TaskNullable*` 清空
  语义、viewer/private/跨 workspace 隔离、project member/viewer 守卫、无效参数与
  `FailedPrecondition`。
- `api/task_relation_handler_pg_test.go`：ConnectRPC 端到端 label 分组挂解/冲突、dependency
  环与重复、external link 唯一/URL/update/delete、document pin/unpin、topic 幂等与计数、
  viewer/跨 workspace 权限、删除 task 级联；`api/task_test_support_test.go` 提供独立
  `TaskService` 挂载与真实 PG fixture。

## 7. 差异与缺口

- 未实现 `TaskComments`、`TaskActivities`、`TaskChatGroup`、`TaskShare`、`TaskAcceptance`、
  Goal / Work / Dashboard / SCM / Linear 同步、异步任务调度与自动 agent 执行；这些表/路由
  不在本任务范围，proto 未发明对应字段。
- 未实现回收站软删/恢复/彻底删除（`deleted_at` / `is_deleted` 列仅在读取过滤与 proto
  只读映射中体现；删除是基线 `TaskModel.delete` 的硬删 + FK 级联）。
- 未实现 `TaskSubtreeRepository` 的整树移动/可见性级联、tree 统计与子任务排序
  （`reorderSubtasks`）、批量状态/配置更新、`TaskService` 的自动调度/心跳 tick 语义；
  当前 RPC 只覆盖任务记录、归档、label 与四组关联的读写。
- 未实现 task `context`/`config` 的深合并更新 RPC（`UpdateTask` 对 `context`/`config`
  整对象替换；`editor_data` 任意 JSON 替换）；基线中的 assignee 切换清除 stale repos
  配置、任务 origin 校验、channel delivery 校验与 `copyTaskToWorkspace` 不在本任务范围。
- 未将 `TaskService` 挂载到 `internal/edge/assembly` / `cmd/lobe-core`（由后续装配任务
  LOBE-763 完成）；`TaskLabel.usage_count` 为查询期派生计数，不落库；未实现 workspace
  audit log、通知推送或外部 provider 的真实同步/回调。
- `tasks.identifier` 唯一性沿用冻结 schema 的 `(workspace_id, identifier)` / 个人
  `(created_by_user_id, identifier)` 索引；服务不改变既有 Node/Go 迁移链，也未修改
  Project / Workspace 既有 RPC 行为。
