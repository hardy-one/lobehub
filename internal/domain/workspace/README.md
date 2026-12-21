# workspace 域

本目录是 LobeHub native 后端的 `workspace` 限界上下文，覆盖 workspace / 成员 / 团队 /
用户偏好 / 邀请，以及 LOBE-760 新增的 Task 聚合（`tasks`、`task_labels` /
`task_label_links`、`task_dependencies`、`task_external_links`、`task_documents`、
`task_topics`）、LOBE-767 新增的 Work 聚合（`works`、`work_versions`、`project_works`、
`project_knowledge_bases`）与 LOBE-774 新增的项目运营实体（`project_completion_reviews`、
`project_sites`、`project_agents`、`project_chat_groups`）。所有持久化均基于共享冻结
schema `db/schema.sql`，不新增迁移或表。

## 分层

| 层 | 目录 | 职责 |
| --- | --- | --- |
| core | `core/` | 不接触 I/O 的纯规则：role 归一化、slug/team identifier、task 状态/优先级/依赖类型、归档守卫、label 名称与颜色、分页默认值与上限 |
| store | `store/` | 真实 PostgreSQL：workspace / member / team / invitation / user-settings，以及 `TaskStore`、`TaskLabelStore`、`WorkStore`、`ProjectWorkStore`、`ProjectKnowledgeBaseStore`、`ProjectCompletionReviewStore`、`ProjectSiteStore`、`ProjectAgentStore`、`ProjectChatGroupStore` 与关联表；负责作用域、可见性、权限、唯一/冲突、事务与 FK 级联 |
| app | `app/` | `TaskService`、`WorkService`、`ProjectOpsService` 与 `LifecycleService`：从 `Actor` 组装作用域，校验输入/分页，执行 workspace 成员、editor、project/member 守卫后编排 store |
| api | `api/` | ConnectRPC handler：从 `kernel.ActorContext` 取 actor，校验请求，映射 store/app 错误为 Connect 状态码，并将行映射为 proto（不含 SQL/驱动细节） |

## Task 聚合（LOBE-760）

- Proto：`proto/lobehub/v1/workspace/task.proto` 定义独立 `TaskService`（29 个 unary RPC），
  不修改既有 `WorkspaceService` 的 RPC 行为。生成物覆盖 Go（protobuf/gRPC/Connect）、
  TypeScript（pb/connect-es）与 Rust（prost/tonic）。
- 能力：task create/get/find/list（过滤 + offset 分页）/update/delete、archive/restore；
  label registry CRUD 与 task 挂解/set/get；task dependency add/list/remove；task external
  link get/create/update/delete；task document list/pin/unpin；task topic list/add/remove。
- 作用域与权限：
  - actor/workspace 仅来自 `kernel.ActorContext`，请求不携带 caller user id / workspace id。
  - workspace 模式读需活跃成员（含 viewer），写需 owner/admin/member（拒绝 viewer）；personal
    模式（无 workspace）按 `user_id` 隔离，不依赖 workspace 成员表。
  - task 读按 workspace/user + task visibility（public 对成员可见，private 仅创建者可见）
    + 非回收站过滤；写要求可见 task 且为 editor。
  - project 绑定校验：project 必须在同一作用域可见（public、创建者或 `project_members`），
    写路径拒绝 project viewer；task 继承父 task 的 project，跨 project 父子创建/依赖被拒绝。
  - label registry 在 workspace 内共享、personal 内按用户隔离；写需 editor；group 不可挂到
    task、不可嵌套，task 每个 group 至多一个 label（挂入新兄弟会替换旧的）。
- 关键不变量：
  - `identifier` 前缀取 project.identifier（缺省 `T`），`seq` 在 workspace/personal scope 内
    最大值 +1；唯一冲突重试最多 5 次；`tasks_identifier_*` 冲突映射为 `AlreadyExists`。
  - 归档保留 `status`，running 或仍有可触发 heartbeat/schedule（paused schedule 除外）时
    拒绝（`FailedPrecondition`）；恢复清空 `archived_at`。
  - dependency 拒绝自依赖、重复（`AlreadyExists`）、递归成环（`FailedPrecondition`）与跨
    project（`InvalidArgument`）。
  - external link 每 task 至多一条、同 scope 外链 id 唯一、URL 仅允许绝对 http(s)。
  - document / topic 关联写入前校验目标在调用者作用域可见；document 关联镜像 task 可见性；
    topic add 幂等并维护 `tasks.total_topics`，remove 递减。
  - 删除 task 走 FK 级联清理 dependency/external link/document/label link/topic，子 task 的
    `parent_task_id` 置空。
- 错误映射：`ErrTaskNotFound` / 各类关联 NotFound → `NotFound`；各类唯一冲突 →
  `AlreadyExists`；`ErrTaskArchiveBlocked` / `ErrTaskDependencyCycle` → `FailedPrecondition`；
  输入/label/依赖参数错误 → `InvalidArgument`；权限拒绝 → `PermissionDenied`；
  `ErrNilDB` / 未知数据库错误 → 固定 `Internal`（不泄露 SQL/参数）。

## Work 聚合（LOBE-767）

- Proto：`proto/lobehub/v1/workspace/work.proto` 定义独立 `WorkService`（21 个 unary RPC），
  不修改既有 `WorkspaceService` / `TaskService` / `ProjectService` 行为。生成物覆盖 Go
  （protobuf/gRPC/Connect）、TypeScript（pb/connect-es）与 Rust（prost/tonic）。
- 能力：Work create/get/list（过滤 + keyset 分页）/update/status/软删/恢复/彻底删除；
  WorkVersion create/get/list/publish/delete（版本唯一、`tool_call_id` 幂等去重、发布切换
  current 投影）；`project_works` 关联 list/add(upsert)/update/remove；
  `project_knowledge_bases` 关联 list/add(upsert)/update/remove。
- 作用域与权限：
  - actor/workspace 仅来自 `kernel.ActorContext`，请求不携带 caller user id / workspace id。
  - workspace 读需活跃成员，写需非 viewer（owner/admin/member）；personal 模式（空
    workspace）按 `user_id` 隔离。Work 读按 `visibility`（public 对成员可见，private 仅
    所有者可见）并排除回收站（`is_deleted IS NOT TRUE AND deleted_at IS NULL`）。
  - 项目关联校验 project 可见（public / 创建者 / 活跃 `project_members`）并拒绝 project
    viewer 与 workspace viewer 写入；绑定写入要求 Work 或用户知识库在同一 scope 可见。
- 关键不变量：
  - Work 创建默认 private；`(resource_type, resource_id, scope)` 与 share-topic 组成唯一
    身份，冲突 `AlreadyExists`；空 id 生成 `wk_` 前缀。
  - WorkVersion 版本号在 Work 行锁内 `max(version)+1` 分配，插入与 `works` 当前投影更新
    同事务；相同 `tool_call_id` 重放返回已有版本（`created=false`）；版本/工具调用唯一冲突
    重试最多 5 次；`change_type` 仅 `created`/`updated`。
  - 发布历史版本切换 `works.current_version_id` 与 title/description/identifier/status/url
    投影，不重写不可变版本行；当前版本不可删除（`FailedPrecondition`）。
  - 软删保留版本与项目关联（恢复后原样回来）；彻底删除由 FK 级联 `work_versions`、
    `project_works` 等。
  - 共享 workspace 项目（public）只能绑定 public 知识库（对齐 baseline
    `assertSharedResource`）；ProjectWork 无该限制（对齐 baseline `addWork`）。
  - 项目/知识库关联 upsert 只更新可变字段，保留 id/added_by/created_at/workspace_id。
- 错误映射：work/work version/project/binding/knowledge base 缺失 → `NotFound`；各类唯一
  冲突 → `AlreadyExists`；当前版本删除 → `FailedPrecondition`；非法枚举/参数/共享项目私有
  资源 → `InvalidArgument`；权限拒绝 → `PermissionDenied`；`ErrNilDB` / 未知数据库错误 →
  固定 `Internal`（不泄露 SQL/参数）。
- 测试：`store/work_store_test.go`、`store/work_version_store_test.go`、
  `store/project_work_store_test.go`、`store/project_knowledge_base_store_test.go`、
  `api/work_handler_pg_test.go`、`api/work_relation_handler_pg_test.go`、
  `api/work_handler_auth_test.go`、`core/work_test.go`。

## Goal 聚合（LOBE-766）

- Proto：`proto/lobehub/v1/workspace/goal.proto` 定义独立 `GoalService`（31 个 unary
  RPC），覆盖 goal CRUD/list（分页 + status/agent/project/topic/archived 过滤）、
  status 流转、archive/restore、graph nodes/edges/decisions/events/work-version links、
  草稿节点/边删除、share（含公开 `GetSharedGoal`）、subscription bind/update/list、
  trace get/list/upsert；生成物同步提交 Go/TS/Rust。
- 层：`core/goal.go`（词表校验、分页/事件上限、confidence 归一化、状态事件映射、
  container edge 规则）、`store/goal_*.go`（真实 PG 作用域/事务/级联/冲突）、
  `app/goal_service.go`（actor 校验与编排）、`api/goal_handler.go` + `goal_mapping.go`
  + `goal_errors.go`（ConnectRPC 适配）。
- 作用域与权限：actor/workspace 仅来自 `kernel.ActorContext`；workspace 读需 active
  member（含 viewer），可见 public + 自己 private；写需 non-viewer editor，行级管理
  类操作（update/status/delete/archive/restore/share/subscription update/trace
  upsert）要求 creator 或 workspace owner（对齐 `assertWorkspaceRowManageable`）；
  personal 模式按 user 隔离；goal.project_id 复用 project 可见性 + project viewer
  守卫；`GetSharedGoal` link share 可匿名访问，private 仅 share owner，非 owner 读
  自增 view count，回收站 goal 不可见。
- 关键不变量：`CreateGoal` 同事务种子根 problem 节点；`UpdateGoal` 改名同步根
  problem 节点；`UpdateGoalStatus` 写 started/completed 时间戳、归档 goal 冻结状态
  （FailedPrecondition）、追加 goal 事件；`ArchiveGoal` 仅 achieved/canceled，保留
  首次 archived_at；`DeleteGoal` FK 级联 graph/events/shares/subscriptions/traces，
  graph Task 保留；`CreateGoalEdge` 校验自环/重复/缺失/容器边规则且拒绝 writable
  之外的 revises；draft-only 节点/边删除；decision 唯一 per node、resolve/cancel
  联动节点状态并结算 briefs；`ListGoalEvents` 毫秒级 keyset cursor。
- 错误映射：缺失/不可见 → `NotFound`；唯一/冲突 → `AlreadyExists`；归档冻结/草稿
  删改/revision → `FailedPrecondition`；归档非终态/参数/容器规则 → `InvalidArgument`；
  权限/private share → `PermissionDenied`；未知 DB → 固定 `Internal`。
- 测试与报告：真实 PG 测试见 store/api 同名 `goal_*_test.go`；完整基线映射、差异、
  缺口与门禁原始输出见 [`GOAL_G_REPORT.md`](./GOAL_G_REPORT.md)。

## Project 运营聚合（LOBE-774）

- Proto：`proto/lobehub/v1/workspace/project_ops.proto` 定义四个独立服务：
  - `ProjectReviewService`（6 RPC）：`RequestProjectCompletion`、
    `AcceptProjectCompletion`、`RejectProjectCompletion`、`ReopenProject`、
    `GetProjectCompletionReview`、`ListProjectCompletionReviews`。
  - `ProjectSiteService`（6 RPC）：`ListProjectSites`、`GetProjectSite`、
    `CreateProjectSite`、`UpdateProjectSite`、`TouchProjectSite`、`DeleteProjectSite`。
  - `ProjectAgentService`（5 RPC）：`ListProjectAgents`、`GetProjectAgent`、
    `AddProjectAgent`、`UpdateProjectAgent`、`RemoveProjectAgent`。
  - `ProjectChatGroupService`（5 RPC）：`ListProjectChatGroups`、`GetProjectChatGroup`、
    `AddProjectChatGroup`、`UpdateProjectChatGroup`、`RemoveProjectChatGroup`。
  生成物覆盖 Go、TypeScript 与 Rust；不修改既有 `ProjectService`/`TaskService`/
  `GoalService`/`WorkService`/`WorkspaceService` 的 RPC。
- Core：`core/site_origin.go` 逐条移植 `packages/utils/src/siteOrigin.ts` 的 origin
  归一化/通配符规则（含 x/net/publicsuffix 私有后缀判定）；`core/project_ops_rules.go`
  提供 completion decision、request/reopen 状态守卫、项目内容写/绑定管理角色判定、
  site id 校验与 role/responsibility 上限。
- 作用域与权限：actor/workspace 只来自 `kernel.ActorContext`；workspace 读需活跃成员
  （viewer 可读），personal 按 user id 隔离；有效项目角色由活跃 workspace 角色叠加
  `project_members` 覆盖（override 优先）得到。站点与 review 写要求有效角色
  `admin`/`member`；agent/chat-group 绑定管理要求有效角色 `admin` 或非 viewer 的项目
  创建者；public workspace 项目只接受 public agent/chat group。
- 关键不变量：
  - completion review 状态机：仅 active/paused 可 `RequestProjectCompletion` 进入
    `reviewing`；仅 `reviewing` 可接受/拒绝；accept 置 `completed` + `completed_at` +
    `completed_review_id`，reject 回到 `active` 并清空完成标记；round 在项目行锁内
    `max(round)+1`；reject 必须带非空 comment；review 不可单独更新/删除，随项目删除级联。
  - site：缺省生成 `psite_<12>`；name trim 后 1..255；origins 1..20、每条 ≤512、按基线
    归一化并去重；`acceptance_id` 只能链接同 scope 可见且属于同一项目（或未绑定项目）的
    acceptance；`TouchProjectSite` 仅在 `last_seen_at` 为空或超过 1 小时时写入；删除站点
    只删除 `subject_type='site' AND subject_id=site.id` 的自有 acceptance，其余 acceptance
    保留，`acceptance_reviews` 由 FK 级联。
  - project agent/chat group：绑定按 `(project_id, agent_id/chat_group_id)` upsert，保留
    id/creator/workspace/created_at/accessed_at；列表 join 可见且未删除的 agent/chat group，
    分别按 coordinator 优先 + sort_order/created_at/id 与 sort_order/created_at/id 排序；
    项目 coordinator 绑定不可通过该服务增改删；agent/chat group 删除与项目删除级联绑定。
- 错误映射：项目缺失/不可见、review/site/binding 缺失、被引用 agent/chat group/acceptance
  不可见 → `NotFound`；唯一冲突 → `AlreadyExists`；completion 状态守卫与 coordinator
  绑定守卫 → `FailedPrecondition`；非法输入/枚举/origin（保留 `invalidOrigin:<i>:<reason>`）
  与共享项目私有资源 → `InvalidArgument`；viewer/非创建者/非管理员 → `PermissionDenied`；
  上下文取消/超时保持 `Canceled`/`DeadlineExceeded`；未知数据库错误 → 固定 `Internal`。
- 测试与报告：真实 PG 测试见 `store/project_{completion_review,site,agent,chat_group}_store_test.go`
  与 `api/project_{review,site,binding}_handler_pg_test.go`、`api/project_ops_handler_auth_test.go`；
  完整基线映射、差异、缺口与门禁原始输出见
  [`docs/development/native-layer3-workspace-project-i-report.md`](../../../docs/development/native-layer3-workspace-project-i-report.md)。

## 测试与门禁

真实 PostgreSQL 测试使用临时库 `lobe_native_workspace_store_*` / `lobe_native_workspace_api_*`，
`TestMain` 结束时 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留，不触碰
`lobechat_test_hl`。完整门禁命令与 LOBE-760 运行原始输出见
[`TASK_REPORT.md`](./TASK_REPORT.md)；LOBE-767 映射、差异、缺口与原始输出见
[`docs/development/native-layer3-workspace-work-h-report.md`](../../../docs/development/native-layer3-workspace-work-h-report.md)；
LOBE-766 映射、差异、缺口与门禁原始输出见
[`GOAL_G_REPORT.md`](./GOAL_G_REPORT.md)；LOBE-774 映射、差异、缺口与门禁原始输出见
[`docs/development/native-layer3-workspace-project-i-report.md`](../../../docs/development/native-layer3-workspace-project-i-report.md)；
store/api 细则见 `store/README.md` 与 `api/README.md`。
