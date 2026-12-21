# L3 workspace 域 K 交付报告：TaskComments + TaskActivities 真实 PG store 与 API（LOBE-789）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（分支 `refactor/native-backend`） |
| 启动前基线 SHA | `3ee1fea7016cea7c231fcff6da820e811d728eed`（`3ee1fea7016`，启动前 clean） |
| 只读语义基线 | `/home/hardy/Workspace/LobeHub/lobehub`（分支 `next`，`474667336f92967d323d01f8778ceaacd6bb9b14`，未写入） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-workspace-task-collab-k` |
| 本任务分支 | `refactor/native-layer3-workspace-task-collab-k`（从上述基线创建，无 upstream，未 push） |
| 实现提交 SHA | `480b7e52bf5db4a3fc6e545e57a52fc990c86599`（`480b7e52bf5`） |
| 实现提交主题 | `✨ feat(workspace): add task comments and activities stores and APIs (LOBE-789)` |
| 报告提交 | 随后的 `📝 docs(workspace)` 提交（未 push） |

验证时实现提交的父提交为 `3ee1fea7016cea7c231fcff6da820e811d728eed`，工作区
`git status --porcelain` 为空；主线 worktree 与只读语义基线均未写入。

## 2. 交付范围与文件

- **Proto**：新增独立 `proto/lobehub/v1/workspace/task_collab.proto`，定义
  `TaskCommentService`（5 个 unary RPC：`CreateTaskComment`、`GetTaskComment`、
  `ListTaskComments`、`UpdateTaskComment`、`DeleteTaskComment`）与
  `TaskActivityService`（3 个 unary RPC：`AppendTaskActivity`、`GetTaskActivity`、
  `ListTaskActivities`）。未修改既有 `task.proto` / `project.proto` / `goal.proto` /
  `work.proto` / `workspace.proto` / `workspace_audit.proto` 的任何 RPC。
- **生成物**：Go（`gen/go/lobehub/v1/workspace/task_collab.pb.go`、
  `task_collab_grpc.pb.go`、`workspacev1connect/task_collab.connect.go`）、TypeScript
  （`gen/ts/lobehub/v1/workspace/task_collab_{pb,connect}.ts`）与 Rust 包级聚合文件
  （`gen/rust/lobehub/v1/workspace/lobehub.v1.workspace{,.tonic}.rs` 追加新消息/服务）。
- **Core**：新增 `core/task_collab.go`，统一评论/活动列表默认 50、上限 200 与负数/
  越界校验。
- **Store**：新增 `store/task_comment_store.go`（`TaskCommentStore`）、
  `store/task_activity_store.go`（`TaskActivityStore`）与 `store/task_collab_scope.go`
  共享守卫；扩展 `store/errors.go`（新 sentinel 与 `task_comments_pkey` /
  `task_activities_pkey` 冲突映射）与 `store/task_scope.go`（已知错误集合）。
- **App**：新增 `app/task_collab_service.go`（`TaskCollabService`），复用
  `TaskService.authorizeTaskAccess` 并绑定 per-request comment/activity store。
- **API**：新增 `api/task_comment_handler.go`、`api/task_activity_handler.go`、
  `api/task_collab_mapping.go`、`api/task_collab_errors.go`；两个 handler 均提供
  `Handler` / `Mount`，未修改既有 Task/Project/Goal handler。
- **真实 PG 测试**：新增 `store/task_comment_store_test.go`、
  `store/task_activity_store_test.go`、`api/task_comment_handler_pg_test.go`、
  `api/task_activity_handler_pg_test.go`、`api/task_collab_test_support_test.go` 与
  `api/task_collab_proto_test.go`。
- **文档**：更新 `internal/domain/workspace/README.md`、`store/README.md`、
  `app/README.md`、`api/README.md` 与本报告。

## 3. 基线映射

语义基线为只读 `/home/hardy/Workspace/LobeHub/lobehub` 的
`packages/database/src/models/task/{index,comments,activities,context,tree,transfer,utils}.ts`、
`packages/database/src/schemas/task.ts`、`packages/types/src/task/index.ts`、
`apps/server/src/routers/lambda/task/comments.ts`、`apps/server/src/services/task/{detail,statusTransitions,batch}.ts`、
`packages/openapi/src/services/task-advanced.service.ts` 与 `packages/openapi/src/types/task-advanced.type.ts`。

| 本层实现 | 基线位置 | 语义对齐 |
| --- | --- | --- |
| `TaskComment` / `TaskActivity` proto 字段 | `db/schema.sql:4566-4599`（`task_activities`、`task_comments`）；`schemas/task.ts` | 14 / 10 列逐字段对应；nullable 用 proto3 `optional` / unset Timestamp/Value；`visibility` 复用 `TaskVisibility`（private/public） |
| `TaskCommentStore.CreateComment` | `models/task/comments.ts` `addComment`；`comments.ts` router `addComment` | 锁父 task 后镜像 task visibility；写入 `user_id`、`author_user_id`（无 agent 时）或 `author_agent_id`、`content`、`editor_data`、`brief_id`、`topic_id`、`workspace_id`；默认 id `cmt_<12>` 对齐 `idGenerator('taskComments')` |
| `TaskCommentStore.FindComment` / `ListComments` | `comments.ts` `findCommentById` / `getComments`；`context.ts` `commentsOwnership` | 父 task 可见 + project 读守卫；child 读谓词镜像 `commentsOwnership`（public 或 author；task 创建者可见本 task 全部；personal 按 user_id） |
| `TaskCommentStore.UpdateComment` / `DeleteComment` | `comments.ts` `updateComment` / `deleteComment`；`task-advanced.service.ts` `requireOwnComment` + `assertRowManageable(comment.userId, 'AGENT_UPDATE')` | 仅评论归属成员或 workspace owner/admin 可改删；Update 替换 content/editor_data（省略清空）并刷新 updated_at；Delete 对齐基线硬删 |
| `TaskActivityStore.AppendActivity` | `models/task/activities.ts` `addActivity`；`utils.ts` `taskActivityActor` | 锁父 task 后镜像 visibility；`user_id`=actor；`actor_user_id`/`actor_agent_id` 互斥并防伪造；payload JSON 原样保存；uuid 主键 |
| `TaskActivityStore.FindActivity` / `ListActivities` | `activities.ts` `getActivities`；`context.ts` `activitiesOwnership` | 父 task + project 可见；child 读谓词镜像 `activitiesOwnership`；默认按 `created_at ASC`（加 `id ASC` 稳定 tie-break） |
| `TaskCollabService` + API handlers | `apps/server/src/services/task/*`、`task-advanced.service.ts`、`comments.ts` router | actor/workspace 只取 `kernel.ActorContext`；任务/project 可见与 viewer 守卫；输入校验、错误码映射、响应字段映射 |
| 评论相关通知/mention | `comments.ts` router `collectTaskCommentRecipients`、`apps/server/src/utils/commentMentions.ts`、`@/business/server/task/notifyTaskCommentActivity` | **不在范围**（任务明确排除通知/邮件、mention 提醒） |

## 4. 与基线的差异

1. **评论删除为硬删**：冻结 `task_comments` 表没有 `deleted_at` / `is_deleted` 列，
   任务允许“软删或删除”；本实现按基线 `TaskModel.deleteComment` 执行硬删，并测试了
   物理删除后行数归零、重复删除返回 `NotFound`。不新增迁移或字段。
2. **评论/活动列表分页**：基线 `getComments` 返回全部（仅 `created_at` 排序）、
   `getActivities(taskId, limit)` 取最新 N 行（仍以最旧优先返回）。本实现在保持
   `created_at ASC` 语义的基础上增加稳定 `id ASC` tie-break、offset/limit 分页
   （默认 50、上限 200）与 `total`；活动列表新增 `types`（OR）、`user_id`、
   `actor_user_id`、`actor_agent_id`、`created_after`（含）与 `created_before`（不含）
   组合过滤。
3. **活动追加对外暴露**：基线 `addActivity` 仅作为内部模型/服务写入口，无对外 RPC；
   本任务明确要求 `TaskActivityService` 的 activity 追加，因此提供
   `AppendTaskActivity`，同时保持 append-only（无 update/delete 方法或 RPC）。
4. **activity 不可变按基线语义**：`TaskActivityService` 与 `TaskActivityStore` 均不提供
   更新/删除面，行只随 task/workspace 的 FK 级联移除；未新增数据库触发器，避免阻断
   冻结 schema 的 `actor_user_id` / `actor_agent_id` `ON DELETE SET NULL` 外键动作。
   测试用反射与 protoreflect 断言方法/RPC 集合固定。
5. **评论编辑权限统一**：基线 tRPC `commentsRouter` 写路径未单独检查行归属，而 REST
   `task-advanced.service.ts` 用 `assertRowManageable(comment.userId, 'AGENT_UPDATE')`；
   本实现统一在 app/store 层强制“评论归属成员或 workspace owner/admin”，member 不能
   修改他人评论，viewer 不能写。
6. **引用校验更严格**：基线评论 router 仅验证 `authorAgentId` 可用性，`topic_id` /
   `brief_id` 依赖 FK 存在性；本实现在同一事务内校验 `author_agent_id`（同 workspace
   public 或本人 / personal 本人）、`topic_id`（同 scope 可见、非回收站）与 `brief_id`
   （调用者本人同 workspace/personal），跨 scope/私有引用统一 `NotFound`。
7. **活动 actor 防伪**：`actor_user_id` 只能等于认证调用者（或省略时默认调用者），
   `actor_agent_id` 与其互斥且需调用者可用；不能把事件伪造到他人名下。
8. **时间戳由 store 时钟显式写入**：评论 `accessed_at`/`created_at`/`updated_at`、活动
   `created_at` 取注入 clock（UTC），替代基线依赖数据库 `now()` 默认值，便于确定性测试。
9. **未改动既有 Task 行为**：`TaskStore.Update` 既有“不向子表级联 visibility”的缺口
   （见 LOBE-760 `TASK_REPORT.md`）保持原状；评论/活动写入时镜像父 task visibility，
   且读路径先强制父 task 可见，因此 task 降为 private 后其他成员无法通过评论/活动
   访问探知任务或历史行。task 创建者仍可读本 task 全部评论/活动。

## 5. 验收命令与原始输出

以下均在实现提交 `480b7e52bf5db4a3fc6e545e57a52fc990c86599`、clean worktree 上执行。

### 5.1 `go test -p 1 -count=1 ./internal/domain/workspace/...`

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	26.504s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	14.884s
EXIT=0
```

新增真实 PG 测试（`-v -run 'TestTaskComment|TestTaskActivity|TestTaskCollab'`）原始输出：

```text
[workspace store test] created temporary database lobe_native_workspace_store_3482482_6953be30_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
[workspace store test] applied all Goose migrations to lobe_native_workspace_store_3482482_6953be30_main
=== RUN   TestTaskActivityStoreIsAppendOnly
--- PASS: TestTaskActivityStoreIsAppendOnly (0.00s)
=== RUN   TestTaskActivityStoreAppendGetListFiltersPermissionsAndCascades
--- PASS: TestTaskActivityStoreAppendGetListFiltersPermissionsAndCascades (0.77s)
=== RUN   TestTaskActivityStorePersonalScopeNilDBAndCancellation
--- PASS: TestTaskActivityStorePersonalScopeNilDBAndCancellation (0.78s)
=== RUN   TestTaskCommentStoreCRUDPaginationPermissionsAndVisibility
--- PASS: TestTaskCommentStoreCRUDPaginationPermissionsAndVisibility (0.80s)
=== RUN   TestTaskCommentStorePersonalScopeNilDBAndCancellation
--- PASS: TestTaskCommentStorePersonalScopeNilDBAndCancellation (0.25s)
PASS
[workspace store test] dropped temporary database lobe_native_workspace_store_3482482_6953be30_main
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	9.927s
[workspace api test] created temporary database lobe_native_workspace_api_3483003_03552edb_main on PostgreSQL 17.11 (Debian 17.11-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
[workspace api test] applied all Goose migrations to lobe_native_workspace_api_3483003_03552edb_main
=== RUN   TestTaskActivityHandlerPGAppendGetListFiltersPermissionsAndCascades
--- PASS: TestTaskActivityHandlerPGAppendGetListFiltersPermissionsAndCascades (0.98s)
=== RUN   TestTaskCollabProtoServicesAndFrozenSchemaFields
--- PASS: TestTaskCollabProtoServicesAndFrozenSchemaFields (0.00s)
=== RUN   TestTaskCommentHandlerPGCreateGetListUpdateDeleteAndGuards
--- PASS: TestTaskCommentHandlerPGCreateGetListUpdateDeleteAndGuards (0.84s)
PASS
[workspace api test] dropped temporary database lobe_native_workspace_api_3483003_03552edb_main
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	5.047s
EXIT=0
```

覆盖矩阵：

- 评论：创建（默认/显式 id、editor_data、topic/brief/agent 引用）、查询、按
  `(created_at, id)` oldest-first 列表与分页/边界、更新（content/editor_data 清空/时间
  戳）、硬删与重复删缺失、归属成员与 owner/admin 管理权限、viewer/非成员/跨 workspace/
  private task/private project/project viewer 越权、task 删除与 workspace 删除级联、
  personal scope 隔离、nil DB、context cancel。
- 活动：追加（默认/显式 actor、公共/私有 agent、payload JSON、private visibility）、
  查询、type/user/actor_user_id/actor_agent_id/时间区间组合过滤、分页与边界、跨
  task/workspace/personal 隔离、project viewer 只读、visibility 降级隔离、task/workspace
  删除级联、显式 ID 冲突与非法 uuid、nil DB、context cancel。
- 不可篡改：`TestTaskActivityStoreIsAppendOnly` 反射断言 `TaskActivityStore` 仅导出
  `AppendActivity` / `FindActivity` / `ListActivities`；`TestTaskCollabProtoServicesAndFrozenSchemaFields`
  以 protoreflect 断言 `TaskActivityService` 仅含 3 个只读/追加 RPC 且无 update/delete/
  remove/patch，并核对 `TaskComment` 14 字段、`TaskActivity` 10 字段与冻结 schema 顺序。

### 5.2 `go vet ./...`

```text
（无输出）
EXIT=0
```

### 5.3 `golangci-lint run ./internal/domain/workspace/...`

```text
0 issues.
EXIT=0
```

### 5.4 `buf lint`（附加）

```text
（无输出）
EXIT=0
```

### 5.5 `go build ./...`

```text
（无输出）
BUILD_EXIT=0
```

### 5.6 `CGO_ENABLED=0 go build ./...`

```text
（无输出）
BUILD_NOCGO_EXIT=0
```

### 5.7 `make gen-check`

```text
cd proto && buf generate
sqlc generate
GEN_CHECK_EXIT=0
```

### 5.8 临时库与工作区卫生

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%' OR datname = 'lobechat_test_hl' ORDER BY 1"
lobechat_test_hl

$ git status --porcelain
（无输出）
STATUS_LINES=0
```

确认：无任何 `lobe_native_workspace_*` 临时库残留，且未删除既有的
`lobechat_test_hl`；worktree 干净，未 push。

## 6. 差异、缺口与后续

- 未实现（任务明确排除）：评论通知/邮件与 Web 推送、@mention 解析/提醒、实时协作/
  SSE、附件上传、自动任务状态审计钩子全库铺开、`internal/edge/assembly` 与
  `cmd/lobe-core` 装配。两个服务已提供 `Handler`/`Mount` 供后续装配任务接入。
- 评论无软删：冻结 `task_comments` 无 `deleted_at`/`is_deleted` 列，保持基线硬删；
  如需回收站语义需先扩展冻结 schema 与 baseline 迁移。
- activity 不可变只在 store/API 边界强制（无 update/delete 方法/RPC），未增加数据库
  触发器；若需要 DB 级拒绝直接 UPDATE/DELETE，需同时设计对
  `actor_user_id`/`actor_agent_id` `ON DELETE SET NULL` 外键动作的兼容策略。
- `TaskStore.Update` 既有不向子表级联 `visibility` 的缺口保持原状（LOBE-760 已知缺口）；
  读路径的父 task 可见性守卫已覆盖安全影响，但若后续需要与基线
  `TaskSubtreeRepository.updateVisibility` 完全一致，应在 TaskSubtree/树级操作中补齐。
- `brief_id` 校验采用基线 `BriefModel.ownership`（调用者本人 + 同 workspace）；agent
  代写评论时若需引用 agent 所属成员的 brief（非调用者本人），目前会返回
  `NotFound`，需按后续消息/通知需求再行扩展。
- 未记录评论编辑历史/`updated_by`，也未在评论更新时修改父 task `updated_at`；与基线
  `TaskModel.updateComment` 一致。
- 活动列表新增过滤/分页与 `TaskActivityService.AppendTaskActivity` 对外 RPC 属于
  任务要求的新增 contract，基线仅有内部模型写入口与 detail 聚合读取。
