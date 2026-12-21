# L3 workspace 域 C 交付报告：邀请接受落库 + 成员离开/移除清理与角色守卫（LOBE-748）

## 1. 基线与隔离

- 基线主仓：`/home/hardy/Workspace/LobeHub/lobehub`（只读基线，未改动）
- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 SHA：`2d31a0f26ad5fedc5074e122c8bdb5b3cf0d1ebc`
- 本任务 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-workspace-lifecycle-c`
- 本任务分支：`refactor/native-layer3-workspace-lifecycle-c`
- 实现提交 SHA：`d3c7e2bc884e24f9fc9817deca034bc33104fba0`
  （`✨ feat(workspace): join membership on invitation accept and clean up member departures (LOBE-748)`）
- 本报告提交：`📝 docs(workspace): add LOBE-748 delivery report`（紧随实现提交，未 push）

## 2. 交付范围与文件

在既有 L3-29 / L3-32 workspace store、API 与 proto 之上补齐 workspace 生命周期缺口：

- `proto/lobehub/v1/workspace/workspace.proto`：新增 `LeaveWorkspace` RPC 与
  `LeaveWorkspaceRequest/Response`；更新 `RemoveWorkspaceMember` 与
  `AcceptWorkspaceInvitation` 行为注释。
- `gen/go/**`、`gen/ts/**`、`gen/rust/**`：随 proto 重新生成
  (`workspace.pb.go`、`workspace_grpc.pb.go`、`workspacev1connect/workspace.connect.go`、
  `workspace_pb.ts`、`workspace_connect.ts`、rust prost/tonic)。
- `internal/domain/workspace/app/lifecycle_service.go`：新增 `LifecycleService`，封装
  `AcceptInvitation`（不 pin workspace）、`RemoveMember`、`LeaveWorkspace`、`DeleteWorkspace`。
- `internal/domain/workspace/api/workspace_handler.go` / `invitation_handler.go`：接入
  `LifecycleService`，实现 `LeaveWorkspace` RPC，保持原有 RPC 行为并修复已记录缺口。
- `internal/domain/workspace/api/errors.go`：新增哨兵映射
  (`ErrOwnerCannotLeave` / `ErrCannotRemoveSelf` / `ErrInvitationEmailMismatch` /
  `ErrPendingAgentTransfer`)。
- `internal/domain/workspace/store/workspace_invitation_store.go`：`AcceptInvitation`
  在同一事务内校验邀请并创建/复活/复用 membership。
- `internal/domain/workspace/store/workspace_member_store.go`：`RemoveMember` 跨域清理与
  self-remove 守卫；新增 `LeaveWorkspace`（owner leave 守卫）；`UpdateMemberRole`
  降级 viewer 时清空任务 assignee。
- `internal/domain/workspace/store/workspace_store.go`：`Delete` 增加 pending
  `agent_history_jobs` transfer 守卫（与删除同一事务）。
- `internal/domain/workspace/store/records.go` / `errors.go`：扩展 `RemoveMemberResult`
  清理计数/设备 id，新增业务哨兵。
- 测试：`store/workspace_lifecycle_test.go`、`api/lifecycle_handler_pg_test.go`，并更新
  `api/invitation_handler_pg_test.go`、fixtures、auth/validation 测试。
- README：`internal/domain/workspace/api/README.md`（42 个 RPC、映射、错误码、缺口）、
  `internal/domain/workspace/store/README.md`（store API/语义/测试/缺口）。

## 3. 行为映射

| 能力 | store / app / API 行为 |
| --- | --- |
| 邀请接受 | `AcceptInvitation` 在单事务内 `FOR UPDATE` 锁邀请；非 pending → `ErrInvitationNotPending`；过期 → `ErrInvitationExpired`；有 email 邀请比对 `users.email`（忽略大小写，缺失/不匹配 → `ErrInvitationEmailMismatch`，不改状态）。校验通过后缺 membership 插入邀请角色、墓碑复活并写入角色/时间、已活跃 membership 原样复用（不降级角色）；单次邀请置 `accepted`，reusable 链接保持 `pending`；任何步骤失败整体回滚。API `AcceptWorkspaceInvitation` 经 `LifecycleService` 调用。 |
| 成员移除 | `RemoveMember` 要求活跃 Admin/Owner，primary owner → `ErrOwnerCannotBeRemoved`，移除自己 → `ErrCannotRemoveSelf`；同一事务软删 membership、清 `title/responsibilities/config`，清理该 workspace 内该成员的 `devices`（仅 private 或 `shared_from_device_id IS NOT NULL`）、`resource_permissions`、`project_members`、`workspace_team_members`，清空 `tasks.assignee_user_id`（刷新 `updated_at`）；重复移除幂等 `removed=false`。其他 workspace/成员/workspace-wide 数据不受影响。 |
| 成员离开 | 新增 `LeaveWorkspace` RPC / store 方法：以 actor 自身为目标，同移除清理；primary owner → `ErrOwnerCannotLeave`（须先 transfer ownership）；非活跃成员 → `ErrPermissionDenied`；跨 workspace scope → `ErrScopeMismatch` / API `NotFound`；已离开幂等 `left=false`。 |
| 角色降级清理 | `UpdateMemberRole` 降级到 viewer 时同事务清空该成员本 workspace 的 `tasks.assignee_user_id`（对齐基线 `canWorkspaceRoleBeTaskAssignee`）。 |
| workspace 删除守卫 | `Delete` 在事务内锁 workspace 并检查存在 `agent_history_jobs` 中 `status='pending' AND type='transfer'` 且 `source_workspace_id`/`target_workspace_id` 指向该 workspace 的记录，命中返回 `ErrPendingAgentTransfer`（API `FailedPrecondition`）；completed transfer 与 pending copy 不阻塞。 |

## 4. 真实 PG 测试覆盖

- `store/workspace_lifecycle_test.go`
  - 邀请接受：邮箱大小写匹配、非目标用户拒绝且无 membership/状态不变、单次邀请创建角色与
    时间戳、重复接受 `ErrInvitationNotPending`、reusable 链接多次接受幂等且已有活跃角色不变、
    过期/撤销/未知 token、缺失 user FK 回滚、状态更新失败触发整个事务回滚。
  - 成员生命周期：self-remove/owner remove/owner leave/非成员 leave/跨 scope 拒绝、viewer
    降级任务清理、remove/leave 跨域清理（devices 过滤、resource_permissions、project_members、
    workspace_team_members、tasks）与其他 workspace 隔离、幂等重复、注入 trigger 失败验证全部
    清理与 membership 回滚、转移所有权后旧 owner 可 leave 且新 owner 受保护。
  - 删除守卫：source/target pending transfer 阻塞、非 owner 影响 0 行、completed transfer /
    pending copy 不阻塞。
- `api/lifecycle_handler_pg_test.go`
  - 通过真实 ConnectRPC/HTTP/PostgreSQL 验证邀请接受落库/拒绝/幂等/链接复用/跨 workspace、
    leave/remove RPC 清理与 owner/角色/scope 守卫、删除 pending transfer 守卫。
- `api/invitation_handler_pg_test.go`
  - 既有邀请 API 全流程补齐 membership 创建与复用断言。
- 所有临时库使用既有 `lobe_native_workspace_*` harness，测试后 `DROP DATABASE ... WITH
  (FORCE)` 并检查残留；未触碰 `lobechat_test_hl`。

## 5. 门禁与原始输出

测试/静态检查/构建/proto 检查在实现提交内容上运行：

```text
=== gofmt ===
(no output)

=== go test ===
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/api	8.399s
?   	github.com/hardy-one/lobehub-native/internal/domain/workspace/app	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/core	0.002s
ok  	github.com/hardy-one/lobehub-native/internal/domain/workspace/store	5.406s
go_test_exit=0

=== go vet ===
go_vet_exit=0

=== golangci-lint ===
0 issues.
golangci_lint_exit=0

=== go build ===
go_build_exit=0

=== CGO_ENABLED=0 go build ===
cgo0_build_exit=0

=== buf lint ===
buf_lint_exit=0

=== buf breaking ===
buf_breaking_exit=0
```

生成物一致性（在实现提交后运行，工作树保持干净）：

```text
=== make gen-check ===
cd proto && buf generate
sqlc generate
make_gen_check_exit=0
```

临时库清理核对（`lobe_native_workspace_*` 无残留，未触碰 `lobechat_test_hl`）：

```text
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_workspace_%' ORDER BY 1"
(0 rows)
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

## 6. 差异与剩余缺口

- 邀请接受已完成 membership 事务写入，但未写 `workspace_audit_logs`、未发送/重发邀请邮件、
  未推送通知、未接入限流。
- 成员离开/移除完成 store 侧跨域清理与事务回滚，但未向 gateway 执行在线 socket 反注册，
  不清理其他 workspace 的成员关系/偏好/审计日志。
- `DeleteWorkspace` 的 pending transfer 守卫只覆盖 `agent_history_jobs` 的
  `status='pending' AND type='transfer'`；不阻塞 copy 或其他类型任务。
- `listMembers` 的 profile join / `listRemovedMembers` 的 users+audit 归因、`workspace_audit_log`
  模型、`searchAssignableMembers`、workspace settings/plan 写操作与 API key/connector 设置助手
  仍未实现；不在本任务范围。
- 未实现完整 RBAC 管理 UI/edge 路由挂载（由既有 `internal/edge/assembly` 复用本 handler）、
  限流/tracing 中间件、完整 agent-transfer 定时任务与审计平台。
- 未 push；工作树提交后保持干净。
