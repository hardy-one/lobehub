# workspace/app — 应用层编排

- `lifecycle_service.go`：邀请接受、成员移除/离开与 workspace 删除的应用层包装（L3-C）。
- `project_service.go`（LOBE-759）：`ProjectService` 应用层门面，按 `Actor`（UserID +
  WorkspaceID）构造 per-request `ProjectStore` / `ProjectMemberStore` /
  `ProjectWorkingDirectoryStore` / `ProjectEnvironmentStore`，注入共享 clock，并暴露
  项目、成员、工作目录、环境链接的全部用例。它不把 SQL 或 Connect 错误透传给调用方；
  handler 只做协议校验/映射。`WithClock` 同时作用于 `LifecycleService` 与 `ProjectService`。
- `task_service.go`（LOBE-760）：`TaskService` 应用层门面，按 `Actor` 构造 task / label
  store，校验 actor、分页上限与 project 守卫后编排 task、label、依赖、外链、document 与
  topic 用例。
- `work_service.go`（LOBE-767）：`WorkService` 应用层门面，按 `Actor` 构造 `WorkStore` /
  `ProjectWorkStore` / `ProjectKnowledgeBaseStore`，注入共享 `WithClock`，暴露 Work、
  WorkVersion、ProjectWork 与 ProjectKnowledgeBase 全部用例；分页默认值/上限与 actor 校验
  在 app 层完成，事务、scope、可见性与权限守卫在 store 层完成。
- `project_ops_service.go`（LOBE-774）：`ProjectOpsService` 应用层门面，按 `Actor`
  构造 completion review / site / project agent / project chat group 四个 store，注入
  共享 `WithClock`，暴露 22 个 RPC 对应用例；actor 校验在 app 层，事务、项目有效角色、
  workspace/project scope、可见性、唯一冲突与级联守卫在 store 层完成。
- `audit_log_service.go`（LOBE-781）：`AuditLogService` 应用层门面，按 `Actor` 绑定
  per-request `AuditLogStore`，暴露 `AppendAuditLog` 复用写入口、`ListAuditLogs` 与
  `GetAuditLog`；workspace/actor 不接受请求覆盖，owner/admin 读取权限、SQL 过滤分页与
  metadata 清洗由 store 执行。
- `task_collab_service.go`（LOBE-789）：`TaskCollabService` 应用层门面，按 `Actor`
  绑定 `TaskCommentStore` / `TaskActivityStore`，复用 `TaskService.authorizeTaskAccess`
  完成 workspace/project/task 可见性与写权限守卫，校验必填字段、归属与分页/过滤范围
  （默认 50、上限 200），暴露评论 5 个用例与 activity 3 个用例；不把 SQL/驱动细节
  透传给 handler。
- 事务边界与权限前移保留在各 store 内（见 `../store/README.md` §7）。

## 审计埋点（LOBE-826）

`audit_emit.go` 提供 `EmitWorkspaceAudit` / `emitActorAudit`，把各域 app 写路径成功后的
事件通过 `workspace.AuditLogWriter` 端口追加到 `workspace_audit_logs`：workspace/actor
身份来自已验证 `Actor` 或显式目标 workspace，personal scope（空 workspace）为 no-op；
metadata 经 store 敏感键清洗与大小/深度限制。已接入 Task、TaskCollab、Project、
ProjectOps、Goal、Work、Lifecycle；workspace 顶层 handler 通过同一 helper 记录
workspace/member/invitation 事件。审计写入失败会向上返回错误（与基线 await 语义一致），
workspace 硬删的级联清理保持 LOBE-781 行为。
