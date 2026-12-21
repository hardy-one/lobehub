> **历史快照**：本文记录 LOBE-759 交付当时的装配状态；当前 workspace 域 13/13 服务均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/workspace/api/README.md` 为准；历史门禁证据与数字保持原样。

# L3 workspace 域 E 交付报告：Project / WorkingDirectory / Environment / Member（LOBE-759）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`，启动时 worktree clean） |
| 启动前基线 SHA | `739a9cd83f69a9c3be82839f9b7c5254f9d00a4a`（`739a9cd83f6`） |
| 只读语义基线 | `/home/hardy/Workspace/LobeHub/lobehub`（分支 `next`，冻结基准 `5270b46b30a`） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-workspace-project-e` |
| 本任务分支 | `refactor/native-layer3-workspace-project-e`（从上述基线创建） |
| 实现提交 SHA | `ada7a09e4735a6dc58f45c9ffa299cf7e580d726`（`ada7a09e473`） |
| 实现提交主题 | `✨ feat(workspace): add project, directory, environment and member PG stores and APIs (LOBE-759)` |
| 报告提交 | 本报告随后的 `📝 docs(workspace)` 提交（未 push） |

主线 worktree 与只读基线均未写入；本分支未 push。

## 2. 交付范围与文件

- **Proto 契约**：新增独立 `proto/lobehub/v1/workspace/project.proto`（导入 `workspace.proto`
  复用 `NullableString`，未改现有 proto 文件），定义：
  - `lobehub.v1.workspace.ProjectService`：17 个 unary RPC（项目 CRUD/列表/按引用读取/
    状态/删除、identifier 查重、project member 覆盖 CRUD、project environment link CRUD）。
  - `lobehub.v1.workspace.ProjectWorkingDirectoryService`：5 个 unary RPC（工作目录
    list/get/create/update/delete）。
  - 生成物随提交：`gen/go/lobehub/v1/workspace/project*.go`、
    `gen/go/lobehub/v1/workspace/workspacev1connect/project.connect.go`、
    `gen/ts/lobehub/v1/workspace/project_{pb,connect}.ts`、rust workspace 包重新生成文件。
- **Core 规则**：`internal/domain/workspace/core/project_rules.go` 及
  `project_rules_test.go`：项目状态/状态转移、可见性、角色解析、ID/slug/identifier 校验、
  目录权限。
- **Store**：
  - `store/project_store.go`：`ProjectStore`（`projects`），创建/按引用查找/分页过滤列表/
    更新/状态/删除（含项目自有环境释放、FK 级联）。
  - `store/project_member_store.go`：`ProjectMemberStore`（`project_members`）。
  - `store/project_working_directory_store.go`：`ProjectWorkingDirectoryStore`
    （`project_working_directories`）。
  - `store/project_environment_store.go`：`ProjectEnvironmentStore`
    （`project_environments`）。
  - `store/project_scope.go`：四个 store 共享的 actor/workspace scope、可见性、项目加载与
    agent/device/environment/instance scope 校验助手。
  - `store/errors.go`：新增项目域冲突/状态/成员工作区哨兵与 `conflictSentinels` 映射；
    `store/fixtures_test.go` 增加新表清理顺序。
- **App**：`internal/domain/workspace/app/project_service.go` 提供 `ProjectService` 门面，
  按 actor 构造四个 store 并注入共享 clock；`WithClock` 对 lifecycle/project 服务统一生效。
- **API**：`internal/domain/workspace/api/project_handler.go`（`ProjectHandler` 同时实现
  两个 ConnectRPC handler 接口，`NewProjectHandler(db, opts...)`、`Handler` /
  `WorkingDirectoryHandler` / `Mount`）、`project_mapping.go`、`errors.go` 项目错误映射。
- **测试**：
  - Store 真实 PG：`project_store_test.go`、`project_member_store_test.go`、
    `project_directory_store_test.go`、`project_environment_store_test.go`、
    `project_fixtures_test.go`。
  - API 真实 PG：`project_handler_pg_test.go`、`project_relation_handler_pg_test.go`、
    `project_working_directory_handler_pg_test.go`、`project_handler_auth_test.go`、
    `project_handler_test_support_test.go`；`api/fixtures_test.go` 扩充 truncate 表清单。
- **README / 报告**：`internal/domain/workspace/store/README.md`、
  `core/README.md`、`api/README.md`、`app/README.md` 及本报告。

## 3. 基线映射

基线位置均指只读 `/home/hardy/Workspace/LobeHub/lobehub`：

| 本层实现 | 基线 | 语义 |
| --- | --- | --- |
| `proto/.../project.proto` 的 `ProjectService` / `ProjectWorkingDirectoryService` | `native-migration-contract-map.md:257,258`；`apps/server/src/routers/lambda/project.ts`、`projectWorkingDirectory.ts` | 契约映射中 24 + 20 个 procedure 的可落地子集；项目/成员/环境/目录字段严格取冻结 `db/schema.sql`（`projects`、`project_members`、`project_working_directories`、`project_environments`）列 |
| `ProjectStore.Create/FindByReference/List/Update/Delete` | `packages/database/src/models/project/index.ts`；`packages/database/src/repositories/project/index.ts`；`models/projectIdentifier.ts`；`packages/types/src/project/index.ts` | 项目默认值、引用解析 id > slug > identifier、scope/visibility/soft-delete 过滤、`updated_at DESC`、slug/identifier 唯一索引错误、router 写权限/creator visibility 限制 |
| `ProjectStore.UpdateStatus` | `ProjectModel.updateStatus` | 只允许直接状态集；`reviewing` 守卫、`completed` 仅转 `archived`、带 `completed_review_id` 的归档只能维持 `archived`；`started_at`/`archived_at` 写点 |
| `ProjectStore.Delete` 环境释放 | `packages/database/src/models/utils/projectEnvironmentCleanup.ts` | 项目自有环境无 instance 时删除（含链接），有 instance 时改了 `<name> (<id 前 8>)/project_id=NULL` 释放 standalone；项目行硬删 + FK 级联 |
| `ProjectMemberStore` | `packages/database/src/models/projectReview.ts` `ProjectMemberModel`；`services/acceptanceReview/projectAccess.ts` | 仅活跃 workspace 成员可写覆盖；`(project_id,user_id)` upsert 只更新角色/时间；list/get join 活跃 `workspace_members`；角色 `viewer/member/admin` |
| `ProjectWorkingDirectoryStore` | `packages/database/src/models/projectWorkingDirectory.ts`；`schemas/project.ts` `projectWorkingDirectories` | 目录 row CRUD、`(project_id,device_id,path)` 唯一、每项目唯一 primary、设备 scope 校验、排序 `sort_order/created_at` |
| `ProjectEnvironmentStore` | `packages/database/src/repositories/projectEnvironment/index.ts`；`schemas/projectEnvironment.ts`；`schemas/environment.ts` | 资源双 scope 校验（environment 可见且属同 scope/非他项目自有）、`default_instance_id` 属于 environment（复合 FK/CHECK）、`is_default` 唯一并自动切换、`(project_id,environment_id)` upsert |
| `core/project_rules.go` | `buildWorkspaceWhere`（`utils/workspace.ts`）、`project.ts` zod、`projectIdentifier.ts`、`projectAccess.ts` | 无 I/O 纯规则，供 store/app/api 共用 |

### 3.1 RPC 权限与行为摘要

- **Scope 唯一来源**：`kernel.ActorContext` 的 `UserID` + 非空 `WorkspaceID`（workspace）/
  空白 `WorkspaceID`（personal）。请求消息不含可覆盖 workspace/user 的字段；`X-User-Id` /
  `X-Workspace-Id` 伪造头不影响 handler。
- **写权限**：workspace scope 需活跃成员且归一化角色非 `viewer`（owner/admin/member）；
  personal scope 仅 owner。`private` 项目仅创作者可见可写，他人按不存在处理（API
  `NotFound`）；修改 `visibility` 仅项目创作者允许；project member 覆盖管理需项目创作者或
  活跃 workspace owner/admin。
- **唯一冲突**：project id / slug / identifier、project member pair/id、工作目录 id/路径/
  primary、project environment 链接 id/pair/default 均映射 `AlreadyExists`；FK/不可见引用
  `NotFound`；CHECK/格式 `InvalidArgument`；状态守卫与 personal 项目成员管理
  `FailedPrecondition`。
- **分页/排序**：`ListProjects` 默认 50、最大 100，按 `updated_at DESC, id ASC`；目录按
  `sort_order, created_at, id`；环境链接按 `sort_order, created_at, id`；成员覆盖按
  `created_at, id`。

## 4. 真实 PG 测试矩阵

所有测试复用 `lobe_native_workspace_store_*` / `lobe_native_workspace_api_*` 临时库 harness
（PostgreSQL 17+，`TEMPLATE template0` + Goose 全量迁移，测试结束 `DROP DATABASE ... WITH
(FORCE)` 并检查同前缀残留），串行 `-p 1` 执行，不触碰 `lobechat_test_hl`。

| 测试文件 | 覆盖 |
| --- | --- |
| `store/project_store_test.go` | 项目创建默认值与显式字段、各类校验/冲突映射、workspace/personal/跨 workspace 隔离、private 可见性、列表分页/状态过滤/顺序、按 id/slug/identifier 解析、空 patch 刷新时间、状态转移与 completed/reviewing/归档 review 守卫、软删隐藏、删除级联与自有环境无实例删除/有实例释放、nil DB 与 context cancel |
| `store/project_member_store_test.go` | 默认/显式角色（viewer/member/admin）、重复 upsert 保留 id/创建者/created_at、目标非活跃成员拒绝、list/get 隐藏离开成员、更新/移除与权限边界、personal 项目需要 workspace、跨 workspace 隐藏、项目删除级联 |
| `store/project_directory_store_test.go` | 目录 CRUD、设备 scope（public/own private/跨 workspace/personal 隔离）、NULL device、路径唯一冲突、primary 原子切换、清 NULL 字段、权限/私有项目/跨 workspace 隔离、排序与级联 |
| `store/project_environment_store_test.go` | 环境链接 upsert、双 scope 与私有环境可见性、default_instance 复合约束、default/enabled CHECK、默认切换、清空字段、权限/private/跨 workspace 隔离、personal 项目、删除链接保留环境行、唯一 id/pair 冲突、nil/输入校验 |
| `store/project_scope.go` 相关 | 所有 store 的 nil DB `ErrNilDB`、context canceled 传播与无效 uuid/空字段 `ErrInvalidInput` |
| `api/project_handler_pg_test.go` | ConnectRPC 端到端：创建/默认值/校验/冲突、按 id/slug/identifier 读取、列表分页/状态过滤/隔离、更新清 NULL/visibility 权限、状态流转与守卫、删除权限/不存在、personal scope 隔离 |
| `api/project_relation_handler_pg_test.go` | 真实 PG API：project member add/get/list/update/remove、默认角色/非法枚举/非成员/权限/跨 workspace/personal FailedPrecondition；project environment add/get/list/update/remove、scope/default/instance 校验、权限/跨 workspace、personal、可空字段与清理 |
| `api/project_working_directory_handler_pg_test.go` | 真实 PG API：目录 list/get/create/update/delete、设备 scope、primary 切换、重复/非法输入/权限/private/跨 workspace/personal、项目删除级联 |
| `api/project_handler_auth_test.go` | 全部 22 个 RPC：缺失 actor 与 anonymous → `Unauthenticated`；nil DB → 固定 `Internal "internal error"` |
| `core/project_rules_test.go` | 状态枚举/可更新集/转移守卫、可见性、角色解析与成员管理判定、ID/slug/identifier/目录权限校验 |

## 5. 门禁原始输出

以下在实现提交 `ada7a09e4735a6dc58f45c9ffa299cf7e580d726` 后的 worktree 上执行：

```text
$ gofmt -l internal/domain/workspace
(无输出)
GOFMT_EXIT=0

$ go test -p 1 -count=1 ./internal/domain/workspace/...
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	32.464s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.003s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	3.504s
EXIT=0

$ go vet ./...
(无输出)
GO_VET_EXIT=0

$ golangci-lint run ./internal/domain/workspace/...
0 issues.
LINT_EXIT=0

$ go build ./...
(无输出)
GO_BUILD_EXIT=0

$ CGO_ENABLED=0 go build ./...
(无输出)
CGO0_BUILD_EXIT=0

$ make gen-check
cd proto && buf generate
sqlc generate
EXIT=0

$ cd proto && buf lint && buf breaking --against buf.baseline.bin
LINT_OK
BREAKING_OK

$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%' ORDER BY 1"
(无输出，无残留临时库)
EXIT=0
```

注：执行构建时共享主机 load average 较高，`go build` / `CGO_ENABLED=0 go build` 与测试
使用 `nice -n 10`/`nice -n 15` 降载（等价命令语义）；最终结果均 exit 0。临时库由测试 harness
在每轮测试退出时 `DROP DATABASE ... WITH (FORCE)` 并检查残留；未触碰 `lobechat_test_hl`。

## 6. 已知差异与缺口

1. **契约范围裁剪**：基线 `ProjectService` 24 procedures 与
   `ProjectWorkingDirectoryService` 20 procedures；本层实现可落地的项目/成员/环境链接/目录
   CRUD 共 22 RPC，排除 completion review（`Accept/Reject/RequestCompletion/Reopen/
   ListCompletionReviews`）、`Move/MoveTask`、project agent/knowledge base/work 关联
   （`Add/Update/RemoveAgent`、`Add/Update/RemoveKnowledgeBase`、`Add/RemoveWork`、
   `ListOverviews`、`ReplaceCoordinator`）以及 working-directory 的 topic/agent/repository/
   device-gateway/environment-auto-ensure 流程（`AssociateTopic`、`Bind`、`Relocate`、
   `MoveTopic`、`StartTopic`、`Get/UpdateEnvironment`、`SaveEnvironment`、
   `Attach/Detach/AttachRepository`、`ExecutionOrder`、`ReorderExecutionEnvironments` 等）。
2. **不自动创建项目生态**：`CreateProject` 不创建主 agent、频道、默认 team、自有
   `environments` 或 `project_agents`/`project_chat_groups` 行；`coordinator_agent_id` 仅可
   绑定 scope 内已存在可见 agent；项目成员覆盖只服务 `project_members` 表，不接 acceptance
   review 权限链路。
3. **格式校验分层**：API 层按基线 zod 校验 project ID `^prj_[0-9A-Za-z]{12}$`、slug 规则
   （小写/数字/单分隔符 ≤100）、identifier `^[A-Z][A-Z0-9]{2,5}$`；store 仅按 schema 列
   长度/非空和 identifier 3–6 归一化（与既有 workspace store 风格一致，支持历史数据/直接
   store 调用）。
4. **目录与设备**：不实现基线 `normalizeProjectDirectory` 的平台路径归一化/绝对路径校验，
   不调用 `deviceGateway.statPath`，不处理 topics 绑定/迁移/运行中冲突；目录 primary 切换
   为事务内先清后写，不依赖唯一索引异常做控制；设备 scope 只读校验 `devices` 行的
   workspace/visibility/owner，不管理设备生命周期。
5. **环境与项目删除**：不执行自动环境创建、仓库源合并、`ProjectEnvironmentRepository.ensure`
   的目录/实例迁移、`environment_instances` 迁移/删除或 S3/执行平面清理；删除项目时按
   基线释放项目自有环境（无实例删除，有实例改名 standalone），但连接其他项目共享环境的
   外键/编排未扩展。
6. **软删/回收站**：所有读取排除 `deleted_at IS NOT NULL` 或 `is_deleted IS TRUE`；`Delete`
   为硬删，不写 trash 戳、不提供 restore/purge RPC（`LOBE-764`/TrashService 负责回收站）。
7. **装配与审计**：`ProjectHandler` 尚未挂载到 `internal/edge/assembly` / `cmd/lobe-core`
   （任务明确排除 edge/cmd 装配）；不写 `workspace_audit_logs`，不发通知/邮件，也不接
   workspace audit/限流/tracing 中间件。
8. **未用字段/未覆盖模型**：`project_members` 的 `listWithDepartures` 只以
   `GetActive/List` 活跃 join 暴露；`project_sites`、`project_completion_reviews`、
   `project_works`、`project_knowledge_bases`、`project_agents`、`project_chat_groups` 未实现；
   `projects.identifier` 无独立 update RPC（对齐基线 `UpdateProjectInput` 无 identifier 字段）。
