# workspace 域

本目录是 LobeHub native 后端的 `workspace` 限界上下文，覆盖 workspace / 成员 / 团队 /
用户偏好 / 邀请，以及 LOBE-760 新增的 Task 聚合（`tasks`、`task_labels` /
`task_label_links`、`task_dependencies`、`task_external_links`、`task_documents`、
`task_topics`）、LOBE-767 新增的 Work 聚合（`works`、`work_versions`、`project_works`、
`project_knowledge_bases`）与 LOBE-774 新增的项目运营实体（`project_completion_reviews`、
`project_sites`、`project_agents`、`project_chat_groups`），以及 LOBE-781 新增的不可变
workspace 审计日志（`workspace_audit_logs`）与 LOBE-789 新增的 Task 协作实体
（`task_comments`、`task_activities`）。所有持久化均基于共享冻结 schema
`db/schema.sql`；审计日志不改表字段，仅通过 Goose `00021` 增加 append-only 触发器。

## 分层

| 层 | 目录 | 职责 |
| --- | --- | --- |
| core | `core/` | 不接触 I/O 的纯规则：role 归一化、slug/team identifier、task 状态/优先级/依赖类型、归档守卫、label 名称与颜色、task 协作分页默认值与上限 |
| store | `store/` | 真实 PostgreSQL：workspace / member / team / invitation / user-settings，以及 `TaskStore`、`TaskLabelStore`、`TaskCommentStore`、`TaskActivityStore`、`WorkStore`、`ProjectWorkStore`、`ProjectKnowledgeBaseStore`、`ProjectCompletionReviewStore`、`ProjectSiteStore`、`ProjectAgentStore`、`ProjectChatGroupStore`、`AuditLogStore` 与关联表；负责作用域、可见性、权限、唯一/冲突、事务与 FK 级联 |
| app | `app/` | `TaskService`、`TaskCollabService`、`WorkService`、`ProjectOpsService`、`AuditLogService` 与 `LifecycleService`：从 `Actor` 组装作用域，校验输入/分页，执行 workspace 成员、editor、project/member 守卫后编排 store |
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

## Audit Log 聚合（LOBE-781）

- Proto：新增独立 `proto/lobehub/v1/workspace/workspace_audit.proto`，定义
  `WorkspaceAuditService` 的 `ListAuditLogs` / `GetAuditLog` 两个只读 RPC；不修改既有
  `WorkspaceService` / `ProjectService` / `TaskService` / `GoalService` / `WorkService`
  契约。生成物覆盖 Go（protobuf/gRPC/Connect）、TypeScript（pb/connect-es）与 Rust
  （prost/tonic）；Rust 包级聚合文件仅追加新消息与新服务。
- 层级：`store/audit_log_store.go` 提供 `Append` / `Get` / `List` 与可复用
  `AppendAuditLog` 端口实现；`store/audit_log_metadata.go` 负责递归敏感键清洗与安全 JSON
  序列化；`app/audit_log_service.go` 将 `Actor` 绑定到 per-request store；
  `api/audit_log_handler.go` + `audit_log_mapping.go` + `audit_log_errors.go` 完成
  ConnectRPC 适配。
- 作用域与权限：actor/workspace 只来自 `kernel.ActorContext`；请求不携带 workspace id
  或 caller user id。追加写入绑定 store 的 workspace 与 actor；列表/详情要求活跃
  owner/admin 成员，member/viewer/非成员返回 `PermissionDenied`。所有查询强制
  `workspace_id = scoped workspace`，跨 workspace 的 `Get` 统一返回 `NotFound`，列表永远
  只返回当前 workspace。
- 过滤与分页：SQL 层参数化支持 `action`、`resource_type`、`resource_id`、`user_ids`、
  `start_time`/`end_time`（闭区间）、`q`（匹配 action/resource/ip 的 ILIKE 关键字）及
  组合条件；按 `(created_at DESC, id DESC)` 排序，使用 opaque keyset cursor。`limit=0`
  默认 50，负数或 >200 返回 `InvalidArgument`；空结果返回空列表且无 cursor。
- 安全与不可变：`metadata` 写入前经 JSON 规范化、64 KiB/深度 16/节点 4096 限制，并递归
  剔除 token/secret/password/authorization/cookie/apiKey/credential/session 等敏感键；
  读取时再次清洗，防止历史或直接写入的敏感字段泄露。`AuditLogStore` 不暴露 update/delete
  方法；Goose `00021_workspace_audit_append_only.sql` 安装 `BEFORE UPDATE OR DELETE`
  触发器，直接 UPDATE/DELETE 以 SQLSTATE 55000 拒绝，同时保留基线
  `workspaces ON DELETE CASCADE` 的父级删除级联。
- 错误映射：`ErrWorkspaceScopeRequired` → `FailedPrecondition`；权限拒绝 →
  `PermissionDenied`；缺失/跨 workspace → `NotFound`；非法 limit/cursor/时间范围 →
  `InvalidArgument`；重复审计 id → `AlreadyExists`；未知数据库错误 → 固定 `Internal`。
- 测试与报告：真实 PG 测试见 `store/audit_log_store_test.go` 与
  `api/audit_log_pg_test.go`；完整映射、差异、缺口与门禁原始输出见
  [`docs/development/native-layer3-workspace-audit-j-report.md`](../../../docs/development/native-layer3-workspace-audit-j-report.md)。

## Task 评论 / 活动聚合（LOBE-789）

- Proto：新增独立 `proto/lobehub/v1/workspace/task_collab.proto`，定义
  `TaskCommentService`（5 个 unary RPC：Create/Get/List/Update/Delete）与
  `TaskActivityService`（3 个 unary RPC：Append/Get/List），不修改既有
  Task/Project/Goal/Work/WorkspaceService 契约。生成物覆盖 Go（protobuf/gRPC/Connect）、
  TypeScript（pb/connect-es）与 Rust（prost/tonic）。
- 能力：评论创建/查询/列表（offset 分页，oldest-first）/更新/删除；activity
  追加/查询/列表（type/user/actor/时间过滤 + offset 分页，oldest-first），无
  update/delete RPC。
- 作用域与权限：actor/workspace 仅来自 `kernel.ActorContext`；请求不携带 caller
  user id / workspace id。workspace 读需活跃成员（含 viewer），写需 owner/admin/member
  （拒绝 viewer）；personal 模式按 `user_id` 隔离。所有操作先要求父 task 在调用者
  scope 可见（public 或创建者、非回收站），并复用 task project 守卫（project 可见 +
  写拒绝 project viewer）。
- 评论归属与编辑权限：评论 `user_id` 记录发起成员（agent 评论也归其 owner），
  `author_user_id` 与 `author_agent_id` 按是否指定 agent 二选一；`author_agent_id`
  必须是调用者可用 agent（同 workspace public 或本人，personal 仅本人），`topic_id`
  校验可见 topic，`brief_id` 校验调用者本人 brief；更新/删除仅评论归属成员或 workspace
  owner/admin 可执行（对齐 baseline `assertRowManageable` + `AGENT_UPDATE:all`）。
- 删除语义：冻结 `task_comments` 表无 `deleted_at`/`is_deleted` 列，按基线
  `TaskModel.deleteComment` 执行硬删；重复/缺失删除返回 `NotFound`。task/workspace/user
  删除由 FK 级联清理评论。
- 活动不可变：`task_activities` 按基线 append-only；store 不提供 update/delete 方法，
  proto 无更新/删除 RPC；行仅随 task/workspace 的 FK 级联移除。`actor_user_id` 默认
  为认证调用者且不可伪造为他人，`actor_agent_id` 二选一并校验可用 agent；`user_id`
  记录调用成员，`workspace_id`/`visibility` 绑定 scope 与父 task 镜像。
- 列表与分页：评论按 `created_at ASC, id ASC`；活动按同样稳定顺序，支持 `types`（OR）、
  `user_id`、`actor_user_id`、`actor_agent_id`、`created_after`（含）与
  `created_before`（不含）及组合过滤；默认 limit 50、上限 200，负数或越界
  `InvalidArgument`，时间区间倒置 `InvalidArgument`。
- 错误映射：缺失/不可见 task、comment、activity、agent、brief、topic、project →
  `NotFound`；重复 comment/activity id → `AlreadyExists`；输入/结构错误 →
  `InvalidArgument`；viewer/非归属/非 manager/project viewer/伪造 actor →
  `PermissionDenied`；未知数据库错误 → 固定 `Internal`。
- 测试与报告：真实 PG 测试见 `store/task_comment_store_test.go`、
  `store/task_activity_store_test.go`、`api/task_comment_handler_pg_test.go`、
  `api/task_activity_handler_pg_test.go`、`api/task_collab_proto_test.go`；其中
  `TestTaskActivityStoreIsAppendOnly` 与 proto 反射测试断言无更新/删除面。
  完整映射、差异、缺口与门禁原始输出见
  [`docs/development/native-layer3-workspace-task-collab-k-report.md`](../../../docs/development/native-layer3-workspace-task-collab-k-report.md)。

## 深度语义与审计埋点（LOBE-826）

- **Task**：`UpdateTask` 的 `context`/`config` 深合并（嵌套对象合并、数组替换、`null`
  删键）；assignee agent/user 可见性与角色校验、assignee 切换清除 stale repos；
  `MoveTaskTreeToProject`、`UpdateTaskSubtreeVisibility`（task/dependency/document 镜像、
  降级清 assignee + 子表 visibility 级联、takeover 守卫）、`BatchUpdateTasks` /
  `BatchArchiveTasks` / `BatchDeleteTasks` 逐项结果。
- **Goal**：`UpdateGoal` config 保留 runtime 键与 `rollout.spec`；`ListGoals` 增加
  `totalRunCost`/`totalRunDuration`（递归 task 子树）；`GetGoalGraph` hydrate Work/version
  展示快照；`GetSharedGoal` 对非 owner 脱敏并返回 `redacted=true`。
- **Work**：`ListWorks` opt-in 类型门禁（有/无 `includeFileWorks`、
  `includeArtboardWorks`、`includeLiveReportWorks`）+ `resourceLiveFilter`；`PurgeWork`
  在 goal/delivery 引用存在时拒绝（`FailedPrecondition`）。
- **Project / WorkingDirectory / Member**：`MoveProject`、`ListProjectOverviews`、
  `MoveProjectTask`（维持基线禁用 → `FailedPrecondition`）；目录 resolve/topics/
  associate/execution order/reorder；`ListWorkspaceRemovedMembers`（profile + audit 归因）
  与 `SearchWorkspaceAssignableMembers`。
- **审计埋点**：`AuditLogWriter` 端口接入 Task/TaskCollab/Project/ProjectOps/Goal/Work/
  Lifecycle 与 workspace handler 写路径；personal scope no-op；workspace 硬删仍按 FK
  级联清理审计行。
- **测试**：真实 PG/API 回归见 `store/{task,goal,work_gate,project}_deep_store_test.go`、
  `api/deep_semantics_pg_test.go`；完整基线/HEAD 映射、门禁原始输出与明确延后项见
  [`docs/development/native-layer3-workspace-deep-aj-report.md`](../../../docs/development/native-layer3-workspace-deep-aj-report.md)。

## 测试与门禁

真实 PostgreSQL 测试使用临时库 `lobe_native_workspace_store_*` / `lobe_native_workspace_api_*`，
`TestMain` 结束时 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留，不触碰
`lobechat_test_hl`。完整门禁命令与 LOBE-760 运行原始输出见
[`TASK_REPORT.md`](./TASK_REPORT.md)；LOBE-767 映射、差异、缺口与原始输出见
[`docs/development/native-layer3-workspace-work-h-report.md`](../../../docs/development/native-layer3-workspace-work-h-report.md)；
LOBE-766 映射、差异、缺口与门禁原始输出见
[`GOAL_G_REPORT.md`](./GOAL_G_REPORT.md)；LOBE-774 映射、差异、缺口与门禁原始输出见
[`docs/development/native-layer3-workspace-project-i-report.md`](../../../docs/development/native-layer3-workspace-project-i-report.md)；
LOBE-781 审计日志映射、差异、缺口与门禁原始输出见
[`docs/development/native-layer3-workspace-audit-j-report.md`](../../../docs/development/native-layer3-workspace-audit-j-report.md)；
LOBE-789 评论/活动映射、差异、缺口与门禁原始输出见
[`docs/development/native-layer3-workspace-task-collab-k-report.md`](../../../docs/development/native-layer3-workspace-task-collab-k-report.md)；
store/api 细则见 `store/README.md` 与 `api/README.md`。
