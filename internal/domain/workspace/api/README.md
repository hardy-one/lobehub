# workspace API — `WorkspaceService` ConnectRPC handler（L3-29 + L3-32）

本目录把 `lobehub.v1.workspace.WorkspaceService` 的 42 个 unary RPC 接通到 L3-27 / L3-33 合入的
`store.WorkspaceStore`、`store.WorkspaceMemberStore`、`store.WorkspaceTeamStore`、
`store.WorkspaceUserSettingsStore` 与 `store.WorkspaceInvitationStore`。本层只做协议适配：
生成接口实现、请求校验与映射、响应映射、错误码翻译、actor 注入消费；不修改 store 语义。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `workspace_handler.go` | `WorkspaceHandler`：实现生成的 `WorkspaceServiceHandler` 接口、`NewWorkspaceHandler(db)`、`Handler`/`Mount`、17 个 workspace/member RPC（含 `LeaveWorkspace`）、`resolveActor`、`effectiveWorkspaceID`、按请求构造各 scoped store；已在 `internal/edge/assembly` 挂载 |
| `mapping.go` | `store.WorkspaceRecord` / `WorkspaceMemberRecord` / `UserWorkspace` → proto 映射；角色枚举、`Struct`、`Timestamp`、nullable 与 tri-state patch 映射 |
| `team_handler.go` / `team_mapping.go` | 11 个 Team / TeamMember RPC、name/identifier/description 校验、`WorkspaceTeam*` proto 映射 |
| `user_settings_handler.go` / `user_settings_mapping.go` | 4 个用户工作区偏好 RPC（读取 / 替换 / 合并 / 删除）与 `WorkspaceUserSettings` 映射 |
| `invitation_handler.go` / `invitation_mapping.go` | 10 个 Invitation / 分享链接 / 接受 RPC、email/status/timestamp 校验、`WorkspaceInvitation*` proto 映射 |
| `../app/lifecycle_service.go` | `LifecycleService`：邀请接受（不 pin workspace，store 事务内校验并加入 membership）、成员移除、`LeaveWorkspace` 与 `DeleteWorkspace` 的 app 编排包装 |
| `errors.go` | store 错误 → ConnectRPC code；Internal/未知错误固定通用消息，不转发 SQL/绑定值/驱动消息 |
| `workspace_handler_auth_test.go` | 全部 42 个 RPC：缺失 actor / anonymous → `Unauthenticated`；nil DB → 固定 `Internal "internal error"`；原有资源参数校验 |
| `workspace_resources_validation_test.go` | L3-32 新增 RPC 的请求校验与 scoped fallback |
| `workspace_handler_pg_test.go` | 真实 PG：workspace 创建/读取/按 slug/list/更新（含 NULL clear）/slug 冲突/删除级联/owner 权限边界，ownership transfer 全路径 |
| `member_handler_pg_test.go` | 真实 PG：成员 list/get/add/upsert/改角色/profile、软删移除/恢复/清理、权限边界、跨 workspace 隔离、伪造请求头无效、scoped fallback |
| `team_handler_pg_test.go` | 真实 PG：team CRUD、标识符冲突/检查、成员批量添加幂等、成员角色更新/移除、团队删除级联、角色限制、跨 workspace 隔离、伪造请求头无效 |
| `user_settings_handler_pg_test.go` | 真实 PG：空默认、深层合并、整包替换、按用户/工作区隔离、非成员拒绝、跨 scope `NotFound`、删除幂等 |
| `invitation_handler_pg_test.go` | 真实 PG：单次邀请/分享链接创建、待处理/有效链接列表与计数、权限边界、token 查找、接受/重复接受/过期/撤销状态流转、接受后 membership 创建/复用、跨 workspace 隔离、伪造请求头无效 |
| `lifecycle_handler_pg_test.go` | 真实 PG：邀请接受落库（邮箱不匹配/过期/撤销拒绝、角色写入、链接复用幂等）、成员 leave/remove 跨域清理（devices/resource_permissions/project_members/team_members/tasks）、owner 守卫、跨 workspace 越权、真实事务回滚、pending agent-transfer 删除守卫 |
| `main_test.go` / `fixtures_test.go` / `handler_test_support_test.go` | 临时 PG17 库 harness（`lobe_native_workspace_api_<pid>_<token>_main`，测试后 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`）与 h2c/httptest 支持 |

## 2. RPC ↔ 基线映射

基线依据：只读 `/home/hardy/Workspace/LobeHub/lobehub` 的
`packages/database/src/models/workspace.ts`、`workspaceMember.ts`、`workspaceTeam.ts`、
`workspaceUserSettings.ts`，`packages/business-server/src/lambda-routers/workspace.ts`、
`workspaceMember.ts`、`workspaceTeam.ts`，`apps/server/src/routers/lambda/workspaceUserSettings.ts`，
以及 `internal/domain/workspace/store/README.md`。

### 2.1 Workspace / Member（L3-29/L3-C 的 17 个 RPC）

| Proto RPC | 请求 → store | 基线来源 | 权限 / 行为 |
| --- | --- | --- | --- |
| `CheckWorkspaceSlugAvailable` | slug → `WorkspaceStore.FindBySlug`（全局未按 workspace 收窄，匹配全局唯一索引） | `workspace.checkSlugAvailable` | 已认证即可；返回 `available` |
| `CreateWorkspace` | name/slug/description/avatar → `WorkspaceStore.Create` | `WorkspaceModel.create` / `workspace.create` | 调用者为 `primary_owner_id` + owner membership + 默认 team/team member；slug 冲突 `AlreadyExists` |
| `GetWorkspace` | id（可为空，回退 actor workspace）→ `FindByID` + `HasActiveMembership` | `workspace.getById` / `findById` | 非活跃成员/不可见/跨 scope → `NotFound` |
| `GetWorkspaceBySlug` | slug → `FindBySlug` + `HasActiveMembership` | `WorkspaceModel.findBySlug` | 同上 |
| `ListWorkspaces` | — → `ListUserWorkspaces` | `WorkspaceModel.listUserWorkspaces` / `workspace.list` | 仅调用者活跃 membership，附归一化前原始角色；`updated_at DESC, id ASC` |
| `UpdateWorkspace` | id + tri-state name/slug/description/avatar → `WorkspaceStore.Update` | `WorkspaceModel.update` / `workspace.update`（cloud `wsAdminProcedure`） | 活跃 Admin/Owner；Member/Viewer/非成员 `PermissionDenied`；缺失 `NotFound` |
| `DeleteWorkspace` | id → `FindByID` + `GetActiveMembershipRole` + `WorkspaceStore.Delete` | `WorkspaceModel.delete` | 仅 primary owner；非成员 `NotFound`、成员非 owner `PermissionDenied`；存在 pending `transfer` 类型 `agent_history_jobs`（source/target 指向该 workspace）时 `FailedPrecondition`；硬删 + FK 级联 |
| `TransferWorkspaceOwnership` | workspace_id + new_primary_owner_user_id → `TransferPrimaryOwnership` | `WorkspaceModel.transferPrimaryOwnership` | 仅当前 primary owner；目标须活跃 Admin / legacy owner label；事务内交换 owner/admin |
| `GetWorkspaceMember` | workspace_id + user_id → `GetMember` | `WorkspaceMemberModel.getMember` | 活跃成员可读；缺失/已移除 `NotFound` |
| `ListWorkspaceMembers` | workspace_id + include_deleted → `ListMembers` | `WorkspaceMemberModel.listMembers` / `workspaceMember.list` | 活跃成员可读；默认排墓碑，`include_deleted=true` 含 `deleted_at`；`user_id ASC` |
| `AddWorkspaceMember` | workspace_id + user_id + role（UNSPECIFIED 默认 member）→ `AddMember` | `WorkspaceMemberModel.addMember` | 活跃 Admin/Owner；`(workspace_id, user_id)` upsert / 复活；不能授予 owner；缺 user FK `NotFound` |
| `UpdateWorkspaceMemberRole` | workspace_id + user_id + role → `UpdateMemberRole` | `WorkspaceMemberModel.updateMemberRole` / `workspaceMember.updateRole` | 活跃 Admin/Owner；仅 admin/member/viewer；primary owner 降级 `FailedPrecondition`；降级为 viewer 时同事务清空该成员在本 workspace 的 tasks.assignee_user_id；缺失/已移除 `NotFound` |
| `UpdateWorkspaceMemberProfile` | workspace_id + user_id + title/responsibilities/nickname/badge_color tri-state → `UpdateMemberProfile` | `WorkspaceMemberModel.updateMemberProfile` / `workspaceMember.updateProfile` | 本成员可自编辑；编辑他人需 Admin/Owner；config 按 key 合并/删除，保留其他 key |
| `RemoveWorkspaceMember` | workspace_id + user_id → `RemoveMember` | `WorkspaceMemberModel.removeMember` / `workspaceMember.remove` | 活跃 Admin/Owner；单事务写软删墓碑、清 profile/config，清理本 workspace 内该成员的 devices（private 或 shared_from_device_id 非空）、resource_permissions、project_members、workspace_team_members，并清空 tasks.assignee_user_id；primary owner 或移除自己 `FailedPrecondition`；重复移除幂等返回 `removed=false` |
| `LeaveWorkspace` | workspace_id（可空回退 actor scope）+ actor → `LeaveWorkspace` | cloud `workspaceMember.remove` 附注“use leave”策略 | 本人离开且需为活跃成员；同 `RemoveWorkspaceMember` 的跨域清理；primary owner `FailedPrecondition`；非成员 `PermissionDenied`；跨 scope `NotFound`；重复离开幂等返回 `left=false` |
| `RestoreWorkspaceMember` | workspace_id + user_id + role → `RestoreRemovedMember` | `WorkspaceMemberModel.restoreMember` | 活跃 Admin/Owner；仅恢复墓碑（active/missing `NotFound`）；不接受 owner |
| `PurgeWorkspaceMember` | workspace_id + user_id → `PurgeRemovedMember` | `WorkspaceMemberModel.purgeRemovedMember` | 活跃 Admin/Owner；只硬删墓碑，活跃成员不删，返回 `purged` |

### 2.2 Team / TeamMember（L3-32）

| Proto RPC | 请求 → store | 基线来源 | 权限 / 行为 |
| --- | --- | --- | --- |
| `ListWorkspaceTeams` | workspace_id → `WorkspaceTeamStore.List` | `WorkspaceTeamModel.list` | 活跃成员可读；返回 `WorkspaceTeamSummary{team, member_count}`；`name ASC, id ASC` |
| `GetWorkspaceTeam` | workspace_id + team_id → `FindByID` | `WorkspaceTeamModel.findById` | 活跃成员可读；缺失/跨 workspace `NotFound` |
| `CreateWorkspaceTeam` | workspace_id + name/identifier/description/avatar + member_user_ids → `Create` | `WorkspaceTeamModel.create` | 活跃 Admin/Owner；`created_by` 由 actor 写入，不接收请求覆盖；成员列表过滤为活跃 workspace 成员并去重；identifier 冲突 `AlreadyExists` |
| `UpdateWorkspaceTeam` | workspace_id + team_id + name/identifier/description/avatar → `Update` | `WorkspaceTeamModel.update` | 活跃 Admin/Owner；description/avatar 用 `NullableString` 三态；缺失 `NotFound`；identifier 冲突 `AlreadyExists` |
| `DeleteWorkspaceTeam` | workspace_id + team_id → `Delete` | `WorkspaceTeamModel.delete` | 活跃 Admin/Owner；硬删并由 FK 级联清理 `workspace_team_members`；缺失 `NotFound` |
| `CheckWorkspaceTeamIdentifierAvailable` | workspace_id + identifier + exclude_team_id → `IsIdentifierTaken` | `WorkspaceTeamModel.isIdentifierTaken` | 活跃成员可读；返回 `available` |
| `ListWorkspaceTeamMembers` | workspace_id + team_id → `ListMembers` | `WorkspaceTeamModel.listMembers` | 活跃成员可读；按 `created_at ASC, user_id ASC`；未知/跨 workspace team 返回空列表 |
| `GetWorkspaceTeamMember` | workspace_id + team_id + user_id → `GetMember` | `WorkspaceTeamModel.getMember`（native 扩展） | 活跃成员可读；缺失 `NotFound` |
| `AddWorkspaceTeamMembers` | workspace_id + team_id + user_ids → `AddMembers` | `WorkspaceTeamModel.addMembers` | 活跃 Admin/Owner；仅添加活跃 workspace 成员、幂等跳过已存在项，返回本次新增 user id；未知/跨 workspace team 返回空列表 |
| `RemoveWorkspaceTeamMember` | workspace_id + team_id + user_id → `RemoveMember` | `WorkspaceTeamModel.removeMember` | 活跃 Admin/Owner；缺失/不在团队幂等返回 `removed=false` |
| `UpdateWorkspaceTeamMemberRole` | workspace_id + team_id + user_id + role → `UpdateMemberRole` | `workspace_team_members.role` 预留列的 native 扩展 | 活跃 Admin/Owner；仅 admin/member/viewer；缺失成员 `NotFound` |

### 2.3 WorkspaceUserSettings（L3-32）

| Proto RPC | 请求 → store | 基线来源 | 权限 / 行为 |
| --- | --- | --- | --- |
| `GetWorkspaceUserPreference` | workspace_id → `GetPreference` | `WorkspaceUserSettingsModel.getPreference` / `workspaceUserSettings.getPreference` | 活跃成员可读自己；无行/非对象值回落空 `Struct{}` |
| `UpsertWorkspaceUserPreference` | workspace_id + preference → `Upsert` | `WorkspaceUserSettingsModel.upsert` | 活跃成员可写自己；整包替换并懒建行，保留 row id/`created_at` |
| `UpdateWorkspaceUserPreference` | workspace_id + patch → `UpdatePreference` | `WorkspaceUserSettingsModel.updatePreference` / `workspaceUserSettings.updatePreference` | 活跃成员可写自己；事务内懒建 + `FOR UPDATE` 读→合并→写，合并规则与 store 一致 |
| `DeleteWorkspaceUserSettings` | workspace_id → `Delete` | store native 扩展（基线依赖 FK 级联） | 活跃成员可删自己；返回是否存在被删行 |

### 2.4 Invitation / ShareLink（L3-32）

| Proto RPC | 请求 → store | 基线来源 | 权限 / 行为 |
| --- | --- | --- | --- |
| `CreateWorkspaceInvitation` | workspace_id + email + role → `CreateInvitation` | `WorkspaceMemberModel.createInvitation` / `workspaceMember.invite` | 活跃 Admin/Owner；写 `inviter_id=actor`、`reusable=false`、`status=pending`、7 天后过期；id/token 自动生成；role 默认 member，仅 admin/member/viewer |
| `CreateWorkspaceLinkInvitation` | workspace_id + role + expires_at → `CreateLinkInvitation` | `WorkspaceMemberModel.createLinkInvitation` | 活跃 Admin/Owner；写 `reusable=true`、`email=NULL`；缺省 `expires_at` 表示永不过期 |
| `FindWorkspaceInvitationByToken` | token → `FindByToken` | `WorkspaceMemberModel.findInvitationByToken` | 已认证即可；不要求成员身份；token 是全局 secret；缺失 `NotFound` |
| `ListWorkspacePendingInvitations` | workspace_id → `ListPendingInvitations` | `WorkspaceMemberModel.listPendingInvitations` / `workspaceMember.listInvitations` | 活跃 Admin/Owner；仅 pending 且 `reusable=false`；`created_at ASC, id ASC` |
| `ListWorkspaceLinkInvitations` | workspace_id → `ListLinkInvitations` | `WorkspaceMemberModel.listLinkInvitations` | 活跃 Admin/Owner；仅 live reusable pending 链接；`created_at DESC, id ASC` |
| `CountWorkspaceLinkInvitations` | workspace_id → `CountLinkInvitations` | `WorkspaceMemberModel.countLinkInvitations` | 活跃 Admin/Owner；与 live 链接列表同谓词 |
| `RevokeWorkspaceInvitation` | workspace_id + id → `RevokeInvitation` | `WorkspaceMemberModel.revokeInvitation` / `workspaceMember.revokeInvitation` | 活跃 Admin/Owner；workspace 作用域内把任意邀请置 `revoked`；缺失 `NotFound` |
| `RevokeWorkspaceLinkInvitation` | workspace_id + id → `RevokeLinkInvitation` | `WorkspaceMemberModel.revokeLinkInvitation` | 活跃 Admin/Owner；只撤销 pending reusable 链接并刷新 `updated_at`；幂等返回 `revoked` |
| `UpdateWorkspaceInvitationStatus` | workspace_id + id + status → `UpdateInvitationStatus` | `WorkspaceMemberModel.updateInvitationStatus` | 活跃 Admin/Owner；仅接受 `ACCEPTED`/`EXPIRED`/`REVOKED`，只改 status 不改 `updated_at`；缺失 `NotFound` |
| `AcceptWorkspaceInvitation` | token → `AcceptInvitation` | store native 接受状态机（基线模型无接受流程） | 已认证即可；事务内锁邀请并校验 status/过期/邮箱归属（有 email 的邀请仅匹配 `users.email` 忽略大小写，不匹配 `PermissionDenied`）；原子创建/复活/复用 caller 的 workspace membership（保留已有活跃角色），单次邀请 pending→accepted，可复用链接保持 pending；重复/非 pending/过期 `FailedPrecondition`；缺失 `NotFound`；失败整体回滚 |

角色枚举 `WorkspaceMemberRole` 与基线内置角色一致：`owner`/`admin`/`member`/`viewer`；团队与
邀请写入只接受 `admin`/`member`/`viewer`（`OWNER` 被拒绝）。邀请状态枚举
`WorkspaceInvitationStatus` 对应 `pending`/`accepted`/`expired`/`revoked`。

`Workspace` / `WorkspaceMember` / `WorkspaceTeam` / `WorkspaceInvitation` 的 nullable 列使用
proto3 `optional` / 可空 Timestamp 保留 SQL NULL；未设置的 Timestamp 字段即 NULL。JSONB
`settings` / `config` / `preference` 映射为 `google.protobuf.Struct`。

请求校验：

- workspace：`name` 非空白且 ≤255 字符，`description` ≤1000 字符，`slug` 使用
  `core.IsWorkspaceSlugValid`（3–32 位、`[a-z0-9-]` 边界规则）。
- team：`name` 非空白且 ≤255 字符，`identifier` 非空白且 ≤16 字符，`description` ≤1000 字符；
  `UpdateWorkspaceTeam` 的 description/avatar 使用 `NullableString` 三态。
- invitation：提供的 `email` 必须为合法地址；`role` 仅 admin/member/viewer；`expires_at` 必须是
  合法 Timestamp；`status` 更新仅接受 accepted/expired/revoked。
- `UpdateWorkspace`、`UpdateWorkspaceTeam`、`UpdateWorkspaceMemberProfile` 的 nullable/tri-state
  语义保持一致：缺省不改、present 无 value 清 NULL 或删除 config key、present 有 value 写入。

## 3. Actor 来源、scope 与中间件接线

- `kernel.WithActorContext(ctx, actor)` 由认证层注入；handler 每个 RPC 先 `resolveActor(ctx)`：
  缺失 actor、anonymous、无 UserID 或非法 principal → `CodeUnauthenticated`（不触达 store）。
- **请求体不包含 caller user id**；请求中的 `workspace_id`/`id` 只是目标，不能覆盖 actor。
  `X-User-Id` / `X-Workspace-Id` 请求头对 handler 无影响（真实 PG 测试已验证伪造头无效）。
- 每请求按 actor 构造 scoped stores：
  - workspace/member/team/user-settings/invitation-admin store 使用
    `UserID: actor.UserID()` + `WorkspaceID: actor.WorkspaceID()`（如存在）。
  - actor 带 `WorkspaceID()` 时 store 被 pin 到该 workspace；对另一个 workspace 的请求由
    store 返回 `ErrScopeMismatch`，handler 映射为 `NotFound`（不泄露跨 workspace 存在性）。
  - 请求省略 `workspace_id` 且 actor 带 workspace scope 时回退到 actor workspace；
    两者都为空 → `InvalidArgument`。
  - `CheckWorkspaceSlugAvailable` 为全局唯一性查询，只按 actor UserID 构造、不按 workspace
    pin，避免 actor scope 下漏判其他 workspace 已占用 slug。
  - `ListWorkspaces` 与基线 picker 一致，按调用者 userID 列出其活跃 membership，不受 actor
    单 workspace scope 收窄。
  - `FindWorkspaceInvitationByToken` 与 `AcceptWorkspaceInvitation` 使用**不 pin workspace** 的
    invitation store：受邀人尚未成为成员，token 本身是全局 secret 能力；管理员类邀请操作仍
    严格按 workspace 作用域与 Admin/Owner 权限校验。
- `GetWorkspace` / `GetWorkspaceBySlug` 额外检查 `HasActiveMembership`，防止 store 的
  `FindByID`（本身不校验成员）对非成员泄露 workspace；不可见统一 `NotFound`。
- 本服务已由 `internal/edge/assembly/runtime.go` 挂载到 edge ConnectRPC 路由；独立挂载方式示例：

```go
mux := http.NewServeMux()
api.NewWorkspaceHandler(db).Mount(mux) // 挂载 /lobehub.v1.workspace.WorkspaceService/*
```

## 4. 错误码映射

| store 错误 | ConnectRPC code | 消息 |
| --- | --- | --- |
| `ErrInvalidInput`、`ErrInvalidRole`、`ErrSamePrimaryOwner`、`ErrInvalidInvitationStatus` | `InvalidArgument` | 安全固定文案（如 `role must be admin, member or viewer`） |
| `ErrSlugConflict` | `AlreadyExists` | `workspace slug already exists` |
| `ErrWorkspaceIDConflict` / `ErrMemberConflict` / `ErrActiveOwnerConflict` / `ErrTeamIdentifierConflict` / `ErrTeamIDConflict` / `ErrTeamMemberConflict` | `AlreadyExists` | 对应固定文案 |
| `ErrInvitationIDConflict` / `ErrInvitationTokenConflict` / `ErrUserSettingsIDConflict` / `ErrUserSettingsConflict` / `ErrConflict` | `AlreadyExists` | 对应固定文案 |
| `ErrReferenceViolation` | `NotFound` | `referenced record not found` |
| `ErrNotFound`、`ErrTargetNotMember`、`ErrScopeMismatch` | `NotFound` | 固定文案（`ErrScopeMismatch` → `workspace not found`） |
| `ErrTargetNotAdmin`、`ErrOwnerCannotBeRemoved`、`ErrOwnerCannotLeave`、`ErrOwnerCannotBeDemoted`、`ErrCannotRemoveSelf`、`ErrPendingAgentTransfer` | `FailedPrecondition` | 固定文案（primary owner leave/remove、self-remove、pending agent transfer） |
| `ErrInvitationNotPending` / `ErrInvitationExpired` | `FailedPrecondition` | `workspace invitation is not pending` / `has expired` |
| `ErrInvitationEmailMismatch` | `PermissionDenied` | `invitation is not addressed to this user` |
| `ErrPermissionDenied` | `PermissionDenied` | `permission denied` |
| `context.Canceled` / `context.DeadlineExceeded` | `Canceled` / `DeadlineExceeded` | 固定文案 |
| `ErrNilDB`、`ErrDatabase`、未知/非 store 错误 | `Internal` | 固定 `"internal error"`，不含 cause/SQL/绑定值 |

handler 自身的前置校验错误只使用安全消息；`connect.NewError` 仅包装 `errors.New(message)`，
不附加 store `Error.Unwrap()`/`Cause()` 或 metadata details。

## 5. 生成物与门禁

`proto/lobehub/v1/workspace/workspace.proto` 的 `WorkspaceService` 从 16 个 RPC 扩展为 42 个
unary RPC；`make gen` 重新生成 `gen/go`（protobuf + gRPC + ConnectRPC）、`gen/ts`（connect-es / pb）
与 `gen/rust`（prost/tonic），全部随本任务提交；`make gen-check` 零差异。
`buf lint` / `buf breaking --against buf.baseline.bin` 通过。其它域 proto 与 RPC 未改动。

真实 PG 门禁（`SQLSTATE 53200` 时串行 `-p 1`）：

```bash
go test -p 1 -count=1 ./internal/domain/workspace/...
go vet ./internal/domain/workspace/...
golangci-lint run ./internal/domain/workspace/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 6. 差异与缺口

- `AcceptWorkspaceInvitation` 已在同一事务内完成邀请状态流转与 membership 创建/复活/复用，
  但不写 workspace audit log、不发/重发邮件、不推通知，也不触发限流。
- `FindWorkspaceInvitationByToken` / `AcceptWorkspaceInvitation` 不按 actor workspace pin，原因见
  §3；管理员邀请管理 RPC 仍按 workspace 作用域 + Admin/Owner 权限校验。
- 邀请无分页/搜索/按 email 过滤 RPC：store 未提供相应查询；`ListPendingInvitations` /
  `ListLinkInvitations` 按 store 语义返回全部匹配行。邀请 id/token 在创建时由 store 自动生成，
  API 不接受显式 id/token；单次邀请过期时间固定为 store 的 7 天，API 不覆盖。
- `RevokeWorkspaceInvitation` 与 `UpdateWorkspaceInvitationStatus` 对缺失/跨 workspace id 返回
  `NotFound`；`RevokeWorkspaceLinkInvitation` 保持 store 幂等布尔语义（已撤销/非链接/不存在均
  `revoked=false`）。`RevokeWorkspaceInvitation` / `UpdateWorkspaceInvitationStatus` 只改 status，
  不刷新 `updated_at`（对齐基线模型）；`RevokeLinkInvitation` 刷新 `updated_at`。
- Team 的 store helper `FindByIDs` / `ListMemberUserIDs` 未单独开 RPC；`member_count` 只在
  `ListWorkspaceTeams` 的 summary 中返回。`CreateWorkspaceTeam` 的 `created_by` 固定为 actor，
  不接收请求字段；`AddWorkspaceTeamMembers` 返回本次新插入的 user id，未知/跨 workspace team
  返回空列表；`RemoveWorkspaceTeamMember` 幂等返回 `removed`；
  `UpdateWorkspaceTeamMemberRole` 是对 schema 预留 `workspace_team_members.role` 列的 native 扩展。
- User settings 的 `GetJoinedAt` 未单独开 RPC；`GetWorkspaceUserPreference` 走
  `GetPreference` 的 `{}` 默认回落；`UpdateWorkspaceUserPreference` 完整复用 store 的合并语义
  （top-level 替换、agent override / sidebar override 深一层、notification channel/items/im
  platform 按 store 实现合并），未在 API 层改变规则。
- 未实现 workspace audit log、workspace 级设置/统计（`getSettings` / `getStatistics` /
  `getMyStatistics`）、`ensureMarketOrganization`、subscriptions/plan tag —— 对应 store 尚未支撑，
  未在 proto 中发明字段/RPC。
- `workspace_members.deleted_at` 是成员墓碑；`workspaces` 没有 `deleted_at`/`is_deleted` 列，
  `DeleteWorkspace` 是硬删 + FK 级联，不存在 workspace 软删/回收站 RPC。
- `RemoveWorkspaceMember` / `LeaveWorkspace` 已在 store 事务内完成 workspace-owned 关联清理
  （devices、resource_permissions、project_members、workspace_team_members、tasks.assignee_user_id），
  但不会向 gateway/unenroll 在线 socket，也不清理其他 workspace 的成员关系/偏好/审计日志。
  `DeleteWorkspace` 的 pending agent-transfer 守卫只覆盖 `agent_history_jobs` 表中
  `status='pending' AND type='transfer'` 的行（source 或 target）；非 transfer/copy 任务不阻塞。
- 基线 `listMembers` 的 profile join（`WorkspaceMemberSummary.user`）与 `listRemovedMembers`
  的 users/audit 归因未暴露：store 只返回 membership 行，proto 不发明 user 对象字段。
- 仅暴露 store 支撑的 `GetWorkspaceMember` / `ListWorkspaceMembers` 等核心成员操作；
  `GetRolesInWorkspaces`、`GetNicknames`、`HasOwnerAccess` 等内部 helper 未单独开 RPC。
- 本服务已由 `internal/edge/assembly` 挂载到 Connect 路由；API key scope/限流/tracing 中间件由 `internal/edge/middleware` 与 assembly 统一提供。

## 7. L3 workspace 域 E：ProjectService / ProjectWorkingDirectoryService（LOBE-759）

新增 `proto/lobehub/v1/workspace/project.proto`（独立文件，导入 `workspace.proto` 复用
`NullableString`），定义两个 ConnectRPC 服务：

- `lobehub.v1.workspace.ProjectService`（17 个 unary RPC）：
  `CheckProjectIdentifierAvailable`、`CreateProject`、`GetProject`、`ListProjects`、
  `UpdateProject`、`UpdateProjectStatus`、`DeleteProject`、`GetProjectMember`、
  `ListProjectMembers`、`AddProjectMember`、`UpdateProjectMemberRole`、
  `RemoveProjectMember`、`GetProjectEnvironment`、`ListProjectEnvironments`、
  `AddProjectEnvironment`、`UpdateProjectEnvironment`、`RemoveProjectEnvironment`。
- `lobehub.v1.workspace.ProjectWorkingDirectoryService`（5 个 unary RPC）：
  `ListProjectWorkingDirectories`、`GetProjectWorkingDirectory`、
  `CreateProjectWorkingDirectory`、`UpdateProjectWorkingDirectory`、
  `DeleteProjectWorkingDirectory`。

实现文件：`project_handler.go`（`ProjectHandler` 同时实现两个生成接口；`NewProjectHandler(db,
opts...)`；`Handler` / `WorkingDirectoryHandler` / `Mount` 注册 `/lobehub.v1.workspace.ProjectService/`
与 `/lobehub.v1.workspace.ProjectWorkingDirectoryService/`）、`project_mapping.go`（记录 →
proto、状态/可见性/角色/权限枚举与可空字段）、`app/project_service.go`（按 actor 构造
四个 store 的应用层门面）。

### 7.1 RPC → store 映射与行为

| RPC | 请求 → store | 权限 / 行为 |
| --- | --- | --- |
| `CheckProjectIdentifierAvailable` | identifier + exclude_project_id → `ProjectStore.CheckIdentifierAvailable` | 活跃成员/personal owner；identifier 需合法格式；包含软删行（唯一索引口径）；返回 `available` |
| `CreateProject` | id/name/slug/description/avatar/identifier/visibility/coordinator_agent_id → `Create` | workspace 写者（owner/admin/member）；personal owner；校验 id `prj_` 12 位、slug、identifier、visibility；slug/id/identifier 冲突 `AlreadyExists`；coordinator 缺失/不可见 `NotFound` |
| `GetProject` | reference(id/slug/identifier) → `FindByReference` | 活跃成员/personal owner；private 他人/跨 scope/软删/缺失 `NotFound` |
| `ListProjects` | limit/offset/statuses → `List` | 默认 50，limit 1–100；状态过滤；`updated_at DESC, id ASC`；隐藏 private 他人与软删 |
| `UpdateProject` | id + patch(name/slug/description/avatar/visibility) → `Update` | 项目写者；visibility 仅创作者可改；`NullableString` 清 NULL；slug 冲突 `AlreadyExists`；不可见/缺失 `NotFound` |
| `UpdateProjectStatus` | id + status → `UpdateStatus` | 写者；仅 backlog/active/paused/canceled/archived；reviewing/completed/unspecified `InvalidArgument`；completed→非 archived 或带 review 的归档→非 archived `FailedPrecondition` |
| `DeleteProject` | id → `Delete` | 写者；硬删+项目级联；自有环境按规则删除/释放；缺失 `NotFound` |
| `GetProjectMember` | project_id + user_id → `GetActive` | 可见项目活跃成员；仅活跃 workspace 成员覆盖；缺失/private 他人/跨 scope `NotFound` |
| `ListProjectMembers` | project_id → `List` | 同上；按 `created_at ASC, id ASC`；Personal 项目返回空列表（非 nil） |
| `AddProjectMember` | project_id + user_id + role(缺省 member) → `Add` | 创作者或 workspace owner/admin；目标须活跃 workspace 成员；personal 项目 `FailedPrecondition`；非法 role `InvalidArgument`；upsert 保留 id/created/added_by |
| `UpdateProjectMemberRole` | project_id + user_id + role → `UpdateRole` | 同上；role 必填 viewer/member/admin；缺失 `NotFound` |
| `RemoveProjectMember` | project_id + user_id → `Remove` | 同上；删覆盖行，缺失 `NotFound` |
| `GetProjectEnvironment` / `ListProjectEnvironments` | project_id (+ id) → `Get`/`List` | 可见项目活跃成员；按 `sort_order ASC, created_at ASC, id ASC`；missing/跨 scope/private 他人 `NotFound` |
| `AddProjectEnvironment` | project_id + environment_id + optional default_instance_id/enabled/is_default/sort_order → `Add` | 写者；environment 必须可见且同 scope/非他项目自有；default_instance 属于该 environment；`is_default && !enabled` `InvalidArgument`；`(project,environment)` upsert / 清旧默认 |
| `UpdateProjectEnvironment` | project_id + id + NullableString default_instance_id/optional enabled/is_default/sort_order → `Update` | 写者；清/设默认实例、默认与启用约束；缺失 `NotFound` |
| `RemoveProjectEnvironment` | project_id + id → `Remove` | 写者；只删链接，保留 environment 行；缺失 `NotFound` |
| `ListProjectWorkingDirectories` / `GetProjectWorkingDirectory` | project_id (+ id) → `List`/`Get` | 可见项目活跃成员；按 `sort_order ASC, created_at ASC, id ASC`；缺失/private 他人/跨 scope `NotFound` |
| `CreateProjectWorkingDirectory` | project_id + device_id + path/name/permission/is_primary/sort_order → `Create` | 项目写者；device 需在 scope 可见，否则 `NotFound`；非法 path/name/permission/device uuid `InvalidArgument`；重复 `(project,device,path)` `AlreadyExists`；primary 切换 |
| `UpdateProjectWorkingDirectory` | project_id + id + patch → `Update` | 项目写者；NullableString 清 device；同上校验；缺失 `NotFound` |
| `DeleteProjectWorkingDirectory` | project_id + id → `Delete` | 项目写者；缺失/跨 scope `NotFound` |

枚举：`ProjectStatus`、`ProjectVisibility`、`ProjectMemberRole`、`ProjectWorkingDirectoryPermission`；
空值/未知值在 API 校验为 `InvalidArgument`（创建时 visibility UNSPECIFIED 取 schema 默认
public、角色 UNSPECIFIED 取默认 member、目录 permission UNSPECIFIED 取默认 readWrite）。

### 7.2 Scope、错误映射与测试

- scope 来自 `kernel.ActorContext`：空 `WorkspaceID` 为 personal，非空 pin 到该 workspace；
  请求不带 workspace/user 覆盖字段，伪造 `X-User-Id` / `X-Workspace-Id` 不影响结果。
- `errors.go` 扩展映射：`ErrProjectSlugConflict` / `ErrProjectIdentifierConflict` /
  `ErrProjectIDConflict` / `ErrProjectMemberConflict` / `ErrProjectMemberIDConflict` /
  `ErrProjectWorkingDirectoryIDConflict` / `ErrProjectWorkingDirectoryConflict` /
  `ErrProjectWorkingDirectoryPrimaryConflict` / `ErrProjectEnvironmentIDConflict` /
  `ErrProjectEnvironmentConflict` / `ErrProjectEnvironmentDefaultConflict` → `AlreadyExists`；
  `ErrInvalidProjectStatus` → `InvalidArgument`；`ErrProjectStatusTransition` /
  `ErrProjectMemberRequiresWorkspace` → `FailedPrecondition`；`ErrInvalidRole` →
  `InvalidArgument`；`ErrTargetNotMember`/`ErrReferenceViolation`/`ErrNotFound`/隐藏项目 →
  `NotFound`；`ErrPermissionDenied` → `PermissionDenied`；nil DB/未知错误固定 `Internal
  "internal error"`，不泄露 SQL/绑定值；context cancel/deadline 原样传播。
- 真实 PG 测试：`project_handler_pg_test.go`（项目 CRUD/列表分页过滤/引用解析/更新/状态/
  删除/软删隐藏/scope 隔离）、`project_relation_handler_pg_test.go`（项目成员 upsert/角色/
  离开成员/权限/跨 workspace，环境链接 scope/默认切换/实例校验/清理）、
  `project_working_directory_handler_pg_test.go`（目录 CRUD/设备 scope/primary 切换/唯一冲突/
  级联/隔离）、`project_handler_auth_test.go`（两服务全部 22 个 RPC 缺失 actor / anonymous →
  `Unauthenticated`，nil DB → 通用 `Internal`）。测试使用临时库
  `lobe_native_workspace_api_*`，结束时 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰
  `lobechat_test_hl`。

### 7.3 差异与缺口

- 当前已由 `internal/edge/assembly/runtime.go` 挂载（workspace 域 13/13 服务），`ProjectHandler.Mount` 仍可供独立使用。
- 契约映射中的 24 + 20 个基线 procedure 只实现上述可落地 22 个 RPC；`AcceptCompletion` /
  `RejectCompletion` / `RequestCompletion` / `Reopen` / `ListCompletionReviews` / `Move` /
  `MoveTask` / `Add/Update/RemoveAgent` / `Add/Update/RemoveKnowledgeBase` / `Add/RemoveWork` /
  `ReplaceCoordinator` / `ListOverviews`，以及 working-directory 的 topic/agent/repository/
  device-gateway/environment-auto-ensure 流程（`AssociateTopic`、`Bind`、`StartTopic` 等）均
  按任务范围排除。
- API/Store 尚未实现项目 slug 随机词生成、`project_agents`/`chat_groups`/`knowledge_bases`/
  `works`/`sites`/`completion_reviews` 关联、工作目录路径平台归一化、topics 绑定与设备
  gateway 校验、环境仓库配置合并/实例创建、审计日志与回收站（TrashService）。
## 8. TaskService（LOBE-760）

新增独立 `api/task_handler.go`、`task_label_handler.go`、`task_relation_handler.go`、
`task_mapping.go`、`task_errors.go`，实现 `proto/lobehub/v1/workspace/task.proto` 的
`TaskService` 共 29 个 RPC：

- Task：`CreateTask`、`GetTask`、`FindTask`、`ListTasks`、`UpdateTask`、`DeleteTask`、
  `ArchiveTask`、`RestoreTask`。
- Label：`ListTaskLabels`、`CreateTaskLabel`、`UpdateTaskLabel`、`DeleteTaskLabel`、
  `AttachTaskLabels`、`DetachTaskLabels`、`SetTaskLabels`、`GetTaskLabels`。
- 关联：`ListTaskDependencies` / `AddTaskDependency` / `RemoveTaskDependency`；
  `GetTaskExternalLink` / `CreateTaskExternalLink` / `UpdateTaskExternalLink` /
  `DeleteTaskExternalLink`；`ListTaskDocuments` / `PinTaskDocument` / `UnpinTaskDocument`；
  `ListTaskTopics` / `AddTaskTopic` / `RemoveTaskTopic`。

Actor 与 workspace scope 只来自 `resolveTaskActor(ctx)`（`kernel.ActorContext`）；请求体无
caller user/workspace id。每请求构造 `app.TaskService`，由 app 执行 workspace member/editor
与 project/member 守卫、分页默认/上限、状态/枚举校验后再调用 store。proto 字段严格对应
冻结 schema 列：`tasks` 全部列（含 archive/recycle-bin 列只读映射）、`task_labels`、
`task_label_links`、`task_dependencies`、`task_external_links`、`task_documents`、
`task_topics`；JSONB 用 `Struct`/`Value`，nullable 列用 proto3 `optional`/`TaskNullable*`
三态 patch。`TaskLabel.usage_count` 是由 `task_label_links` + 可见未归档 task 计算的只读
计数（对齐 `TaskLabelModel.query`），不是新存储列。

错误映射：task/label/dependency/link/document/topic/project 缺失 → `NotFound`；唯一冲突 →
`AlreadyExists`；archive 被运行/调度守卫拒绝、依赖成环 → `FailedPrecondition`；非法输入、
非法枚举、自依赖/跨 project 依赖、group 规则 → `InvalidArgument`；viewer/非成员/项目
viewer → `PermissionDenied`；`context` 取消/超时映射 `Canceled`/`DeadlineExceeded`；其余
数据库/未知错误 → 固定 `Internal`，不泄露 cause/SQL/绑定值。

`TaskService` 已由 `internal/edge/assembly/runtime.go` 挂载（LOBE-763/771 装配完成），
不影响既有 `WorkspaceService` 的 42 个 RPC 行为。真实 PG 测试：
`task_handler_pg_test.go`、`task_relation_handler_pg_test.go` + `task_test_support_test.go`，
使用临时库 `lobe_native_workspace_api_*` 并在 `TestMain` 清理。

## 9. GoalService（LOBE-766）

`proto/lobehub/v1/workspace/goal.proto` 新增独立 `GoalService`（31 个 unary RPC），
生成 Go（pb/grpc/connect）、TypeScript（pb/connect-es）与 Rust（prost/tonic）产物；
不修改既有 `WorkspaceService`/`ProjectService`/`TaskService` 行为。`api/goal_handler.go`
实现生成接口，`api/goal_mapping.go` 做记录/枚举/Struct/Value/Timestamp/Nullable 三态
映射，`api/goal_errors.go` 统一错误码；每请求构造 `app.GoalService`（薄编排 + actor
校验），所有 scope 只来自 `resolveGoalActor(ctx)`。

RPC 分组：

- Goal：`CreateGoal`、`GetGoal`、`ListGoals`、`UpdateGoal`、`UpdateGoalStatus`、
  `DeleteGoal`、`ArchiveGoal`、`RestoreGoal`。
- Graph：`GetGoalGraph`、`CreateGoalNode`、`UpdateGoalNode`、`DeleteGoalNode`、
  `CreateGoalEdge`、`DeleteGoalEdge`、`AttachGoalNodeWorkVersion`、
  `CreateGoalDecision`、`ResolveGoalDecision`、`CancelGoalDecision`、`ListGoalEvents`。
- Share：`CreateGoalShare`、`GetGoalShare`、`UpdateGoalShareVisibility`、
  `DeleteGoalShare`、`GetSharedGoal`（允许匿名/无 actor 读取 link share，owner 判定
  按可选 actor user id）。
- Subscription：`ListGoalSubscriptions`、`BindGoalSubscription`、
  `UpdateGoalSubscription`。
- Trace：`GetGoalTrace`、`ListGoalTraces`、`UpsertGoalTrace`。

错误映射：goal/node/edge/decision/work-version/share/subscription/source/trace 缺失
与不可见 → `NotFound`；唯一/重复 → `AlreadyExists`；`ErrGoalArchived`、草稿删改
阻断、subscription revision 变化 → `FailedPrecondition`；归档非终态（对齐基线
BAD_REQUEST）、输入/枚举/容器边/决策参数错误 → `InvalidArgument`；share private
与权限/项目 viewer 拒绝 → `PermissionDenied`；`context` 取消/超时 →
`Canceled`/`DeadlineExceeded`；未知数据库错误 → 固定 `Internal`（不透传 SQL/驱动
消息/绑定值）。`ListGoalEvents` 使用 `<RFC3339Nano>|<id>` 不透明 cursor 并在 API
层编解码。

真实 PG 测试：`goal_handler_pg_test.go`、
`goal_graph_share_subscription_handler_pg_test.go`、`goal_test_support_test.go`，
临时库 `lobe_native_workspace_api_*`，`TestMain` 结束 `DROP DATABASE ... WITH
(FORCE)` 并检查残留，不触碰 `lobechat_test_hl`。Goal 服务已由 `internal/edge/assembly/runtime.go` 挂载。

## 10. WorkService（LOBE-767）

新增 `api/work_handler.go`、`work_mapping.go`、`work_errors.go`，实现
`proto/lobehub/v1/workspace/work.proto` 的 `WorkService` 共 21 个 unary RPC：

- Work：`CreateWork`、`GetWork`、`ListWorks`、`UpdateWork`、`UpdateWorkStatus`、
  `DeleteWork`（软删）、`RestoreWork`、`PurgeWork`。
- WorkVersion：`CreateWorkVersion`、`GetWorkVersion`、`ListWorkVersions`、
  `PublishWorkVersion`、`DeleteWorkVersion`。
- ProjectWork：`ListProjectWorks`、`AddProjectWork`、`UpdateProjectWork`、
  `RemoveProjectWork`。
- ProjectKnowledgeBase：`ListProjectKnowledgeBases`、`AddProjectKnowledgeBase`、
  `UpdateProjectKnowledgeBase`、`RemoveProjectKnowledgeBase`。

Actor 与 workspace scope 只来自 `kernel.ActorContext`（`resolveActor` →
`workspaceapp.Actor`），请求体不含 caller user/workspace 字段；每请求构造
`app.WorkService`（共享 `WithClock`）。Proto 字段严格对应冻结 schema 列：`Works` 的
nullable 列用 proto3 `optional`，`Null string` 三态 patch 复用 `NullableString`，
metadata 用 `WorkNullableStruct` + `Struct`，`cumulative_cost` 用 decimal string；
`WorkVisibility` / `WorkVersionChangeType` 枚举分别映射 `private|public` 与
`created|updated`（create 时 UNSPECIFIED 取默认值，list 时 UNSPECIFIED 表示不过滤）。
`ListWorks` 返回 opaque `next_cursor`（`updated_at|id`），`ListWorkVersions` /
`ListProjectWorks` / `ListProjectKnowledgeBases` 使用 offset/limit + total（默认 50、
上限 100）；`ListWorks` 默认 30、上限 100。

错误映射（`mapWorkStoreError`）：`ErrWorkNotFound` / `ErrWorkVersionNotFound` /
`ErrWorkProjectNotFound` / `ErrWorkKnowledgeBaseNotFound` / `ErrProjectWorkNotFound` /
`ErrProjectKnowledgeBaseNotFound` / `ErrReferenceViolation` → `NotFound`；唯一冲突
（`ErrWorkIDConflict` / `ErrWorkResourceConflict` / `ErrWorkVersionConflict` /
`ErrProjectWorkConflict` / `ErrProjectKnowledgeBaseConflict` / `ErrConflict`）→
`AlreadyExists`；`ErrWorkVersionCurrent` → `FailedPrecondition`；`ErrInvalidInput` /
`ErrWorkSharedResource` / 枚举与必填参数校验 → `InvalidArgument`；`ErrPermissionDenied`
→ `PermissionDenied`；context cancel/deadline → `Canceled`/`DeadlineExceeded`；nil DB 与
未知数据库错误 → 固定 `Internal "internal error"`，不泄露 SQL/绑定值。

真实 PG 测试（临时库 `lobe_native_workspace_api_*`，结束时清理）：
`work_handler_pg_test.go`（Work 创建/默认值/冲突/scope/private/更新/状态/软删恢复彻底删除、
版本创建/幂等去重/查询/历史分页/发布/当前版本删除守卫/列表过滤与 keyset 分页）、
`work_relation_handler_pg_test.go`（ProjectWork 关联/upsert/权限/排序/解绑/跨 scope/分页；
ProjectKnowledgeBase 关联/默认值/upsert/共享项目可见性/专用库与回收站过滤/权限/分页/解绑；
personal scope 隔离）、`work_handler_auth_test.go`（全部 21 个 RPC：缺失 actor 与 anonymous
→ `Unauthenticated`，nil DB → 通用 `Internal`）。

差异/缺口：`WorkService` 已由 `internal/edge/assembly/runtime.go` 挂载；未实现 Work 类型 opt-in 读门禁（`includeFileWorks` 等）、资源实时存在性过滤、
provider 归一化/注册编排、canvas/artboard 发布副作用、goal/delivery 引用守卫与回收站登记；
`DeleteWork` 为软删（写 `is_deleted`/`deleted_at`），`PurgeWork` 才硬删级联。后续 RPC 不改
既有 `WorkspaceService` / `ProjectService` / `TaskService` 行为。

## 11. Project 运营服务（LOBE-774）

新增 `api/project_ops_handler.go`、`project_site_handler.go`、
`project_binding_handler.go`、`project_ops_mapping.go`、`project_ops_errors.go`；
`ProjectOpsHandler` 同时实现四个生成的 ConnectRPC 接口，`Mount` 注册四个服务路径：

- `ProjectReviewService`（6 RPC）：`RequestProjectCompletion`、
  `AcceptProjectCompletion`、`RejectProjectCompletion`、`ReopenProject`、
  `GetProjectCompletionReview`、`ListProjectCompletionReviews`。
- `ProjectSiteService`（6 RPC）：`ListProjectSites`、`GetProjectSite`、
  `CreateProjectSite`、`UpdateProjectSite`、`TouchProjectSite`、`DeleteProjectSite`。
- `ProjectAgentService`（5 RPC）：`ListProjectAgents`、`GetProjectAgent`、
  `AddProjectAgent`、`UpdateProjectAgent`、`RemoveProjectAgent`。
- `ProjectChatGroupService`（5 RPC）：`ListProjectChatGroups`、`GetProjectChatGroup`、
  `AddProjectChatGroup`、`UpdateProjectChatGroup`、`RemoveProjectChatGroup`。

actor/workspace scope 只来自 `resolveActor` → `appActor`（`kernel.ActorContext`）；
请求不含 caller user/workspace 字段。API 层校验必填字段、site name/原生 origins
数量（1..20）与长度（≤512）、可选 site id 格式（`psite_<12>`）、binding role/
responsibility 上限（100/1000），三态字段用 `NullableString` / proto3 `optional`；
domain 校验错误统一映射 Connect 状态码，`InvalidSiteOriginError` 保留
`invalidOrigin:<index>:<reason>`。`ListProjectSites` 支持 search/acceptance 过滤与
offset 分页；completion review 支持 decision/reviewer 过滤；agent/chat group 支持
enabled/role/search 过滤与 offset 分页；所有 list 默认 50、上限 100。

错误映射（`mapProjectOpsStoreError`）：项目/review/site/agent/chat group 绑定缺失及
不可见引用 → `NotFound`；唯一冲突 → `AlreadyExists`；completion 状态守卫与 coordinator
绑定守卫 → `FailedPrecondition`；非法输入/枚举/origin/共享项目私有资源 →
`InvalidArgument`；viewer/非创建者/非管理员 → `PermissionDenied`；context cancel/
deadline → `Canceled`/`DeadlineExceeded`；nil DB 与未知错误 → 固定 `Internal
"internal error"`，不泄露 SQL/绑定值。

真实 PG 测试：`project_review_handler_pg_test.go`、
`project_site_handler_pg_test.go`、`project_binding_handler_pg_test.go`、
`project_ops_handler_auth_test.go`（全部 22 个 RPC 的 missing actor/anonymous/
nil DB 矩阵 + `project_ops_test_support_test.go`）。服务已由 `internal/edge/assembly/runtime.go` 挂载；完整差异与缺口见交付报告。

## 12. WorkspaceAuditService（LOBE-781）

新增 `api/audit_log_handler.go`、`audit_log_mapping.go`、`audit_log_errors.go` 与
`audit_log_pg_test.go`；`AuditLogHandler` 实现生成接口并通过 `Mount` 注册独立
`WorkspaceAuditService`，不修改既有 `WorkspaceService`：

- `ListAuditLogs`（只读）：请求支持 `action`、`resource_type`、`resource_id`、
  `user_ids`、`start_time`/`end_time`、`q`、`cursor`、`limit`；响应为
  `WorkspaceAuditLog` 列表 + optional `next_cursor`。
- `GetAuditLog`（只读）：按 id 读取当前 workspace 记录；缺失/跨 workspace 返回
  `NotFound`。
- actor/workspace 只来自 `kernel.ActorContext`；请求不含 workspace id/user id。
  owner/admin 可读，member/viewer/非成员 `PermissionDenied`；无 workspace scope
  `FailedPrecondition`；未认证 `Unauthenticated`。
- API 校验 `limit` 为 0..200、timestamp 合法；store 校验 cursor 与 start≤end。
  `ErrInvalidInput` → `InvalidArgument`，`ErrAuditLogConflict` → `AlreadyExists`，
  `ErrWorkspaceScopeRequired` → `FailedPrecondition`，其余沿用 workspace 错误映射
  （SQL/驱动细节绝不透传）。
- metadata 映射为 `google.protobuf.Struct`，来源已由 store 写入/读取双重清洗；API
  测试额外验证 proto 列表与详情响应不含 token/secret/authorization/apiKey/cookie 或
  其值。
- 真实 PG 测试：`audit_log_pg_test.go` 覆盖列表/详情、时间/actor/resource/action 与
  组合过滤、空结果、四页 keyset 分页、limit 0/负数/201、非法 cursor/时间范围、
  owner/admin 与 member/viewer/非成员/无 workspace/匿名权限矩阵、跨 workspace 隔离、
  历史敏感 metadata 响应清洗，以及 protoreflect 断言服务仅含两个只读 RPC。
- 缺口：不提供对外追加 RPC（只允许内部 writer/store）；服务已由 `internal/edge/assembly/runtime.go` 挂载；不实现导出/归档/SIEM。

## 13. TaskCommentService / TaskActivityService（LOBE-789）

新增 `api/task_comment_handler.go`、`task_activity_handler.go`、
`task_collab_mapping.go`、`task_collab_errors.go` 与真实 PG/契约测试；
`TaskCommentHandler` / `TaskActivityHandler` 各自实现生成的 ConnectRPC 接口并通过
`Handler` / `Mount` 暴露独立服务路径，不修改既有 Task/Project/Goal RPC。

- `TaskCommentService`（5 RPC）：`CreateTaskComment`、`GetTaskComment`、
  `ListTaskComments`、`UpdateTaskComment`、`DeleteTaskComment`。请求/响应字段按冻结
  `task_comments` 列映射：nullable 用 proto3 `optional`，`editor_data` 用
  `google.protobuf.Value`，`visibility` 复用 `TaskVisibility`；Update 省略
  `editor_data` 清空存储值（基线 REST 语义）；Delete 返回 `deleted=true`，重复删除映射
  `NotFound`。
- `TaskActivityService`（3 RPC，append-only）：`AppendTaskActivity`、
  `GetTaskActivity`、`ListTaskActivities`；无 update/delete RPC。
  `ListTaskActivitiesRequest` 支持 `types`（OR）、`user_id`、`actor_user_id`、
  `actor_agent_id`、`created_after`（含）/`created_before`（不含）、`limit`/`offset`。
- actor/workspace 仅来自 `resolveTaskActor`（`kernel.ActorContext`）；请求不含 caller
  user/workspace 字段。API 校验必填 task/comment/activity id、content/type、limit
  0..200、offset≥0、timestamp 合法；JSONB 用 `structpb.Value` 往返。
- 错误映射（`mapTaskCollabStoreError`）：`ErrTaskCommentNotFound` /
  `ErrTaskActivityNotFound` / `ErrTaskNotFound` / `ErrTaskProjectNotFound` /
  `ErrTaskAgentNotFound` / `ErrTaskBriefNotFound` / `ErrTaskTopicNotFound` →
  `NotFound`；`ErrTaskCommentConflict` / `ErrTaskActivityConflict` → `AlreadyExists`；
  `ErrInvalidInput` → `InvalidArgument`；`ErrPermissionDenied` → `PermissionDenied`；
  context cancel/deadline → `Canceled`/`DeadlineExceeded`；未知数据库/nil DB → 固定
  `Internal "internal error"`（不泄露 SQL/绑定值）。
- 真实 PG 测试：`task_comment_handler_pg_test.go`、`task_activity_handler_pg_test.go`
  覆盖评论 CRUD/分页/硬删/归属/manager/project viewer/跨 scope/private/级联；activity
  追加/查询/组合过滤/分页/actor 防伪/跨 scope/级联；`task_collab_proto_test.go` 以
  protoreflect 断言 5+3 个 RPC 名称、字段顺序及 activity 无更新/删除 RPC；所有 RPC
  缺失 actor/匿名 → `Unauthenticated`。
- 缺口：服务已由 `internal/edge/assembly/runtime.go` 挂载；
  评论通知/@mention/实时协作/附件不在范围；评论删除为硬删（冻结表无软删列）。

## 14. Task/Project/Goal/Work 深度 RPC 与审计（LOBE-826）

新增/扩展 RPC（`make gen` 重新生成 Go/TS/Rust；既有 RPC 保持向后兼容）：

- **TaskService**（29 → 34 RPC）：`UpdateTask` 的 `context`/`config` 改为深合并；
  新增 `MoveTaskTreeToProject`、`UpdateTaskSubtreeVisibility`、`BatchUpdateTasks`、
  `BatchArchiveTasks`、`BatchDeleteTasks`。批量结果以 `BatchTaskOutcome`
  （`updated`/`skipped` + reason）逐项返回。错误映射补充
  `ErrTaskAssigneeNotFound` → `NotFound`，`ErrTaskTreeMoveInvalid` →
  `InvalidArgument`，`ErrTaskTakeoverHiddenSubtasks`/`ErrTaskTakeoverRunning` →
  `FailedPrecondition`。
- **GoalService**（30 RPC）：`GoalListSummary` 增加 `total_run_cost` /
  `total_run_duration`；`GoalWorkVersionLink` 增加 Work/version 展示快照字段；
  `GetSharedGoal` 对非 owner 返回脱敏 `graph` 并置 `redacted=true`。
- **WorkService**（21 RPC）：`ListWorksRequest` 增加 `include_file_works` /
  `include_artboard_works` / `include_live_report_works`；`PurgeWork` 引用守卫返回
  `FailedPrecondition`。
- **ProjectService**（17 → 20 RPC）：`MoveProject`、`ListProjectOverviews`、
  `MoveProjectTask`（保留基线 `FailedPrecondition` 禁用契约）。
- **ProjectWorkingDirectoryService**（5 → 10 RPC）：`ResolveProjectWorkingDirectory`、
  `ListProjectWorkingDirectoryTopics`、`AssociateProjectTopic`、
  `GetProjectExecutionOrder`、`ReorderProjectExecutionEnvironments`。
- **WorkspaceService**（42 → 44 RPC）：`ListWorkspaceRemovedMembers`（owner/admin，
  带 profile 与 audit 归因）、`SearchWorkspaceAssignableMembers`（活跃非 viewer 成员）。

**审计埋点**：`app/audit_emit.go` 通过顶层 `workspace.AuditLogWriter` 端口写入
`workspace_audit_logs`；personal scope（空 workspace）自动 no-op。接入的 app 写路径覆盖：
Task（create/update/delete/archive/restore/label/dependency/external link/document/topic/
tree move/visibility/batch）、TaskCollab（comment/activity）、Project（create/update/
status/delete/move/member/environment/directory/topic associate/execution order）、
ProjectOps（completion review/site/agent/chat group）、Goal（CRUD/status/archive/restore/
node/edge/work attach/decision/share/subscription/trace）、Work（CRUD/status/restore/purge/
version create/publish/delete/project work & KB binding）、Lifecycle（invitation accept/
member remove/leave）以及 workspace handler（workspace create/update/ownership transfer/
member add/role/profile/restore/purge、invitation create/link/revoke/status）。
`workspace` 硬删仍按冻结 FK 级联清理审计行，因此删除本身不写可存留事件（与
LOBE-781 口径一致）。

真实 PG/API 测试：`api/deep_semantics_pg_test.go` 覆盖 Task 深合并/子树/整树/批量、
Goal config merge/共享脱敏/graph hydration、Work opt-in 读门禁/Purge 引用守卫、
Project move/overview/directory-topic/execution order、成员 removed/assignable 查询、
以及 workspace/project/task/goal/work 审计事件落库断言。

明确延后（属 gateway/AgentRuntime/外部服务）：WorkingDirectory 的 device
`statPath` 绑定/重定位/startTopic、environment auto-ensure/instance 与仓库配置、
Project 主 agent/default channel/coordinator replace、项目 review 自动部署与通知、
Task Share/Acceptance/ChatGroup/自动调度、Goal tab 运行/LLM 评审、Work provider
registration/发布副作用/对象存储、成员在线 socket 反注册/邮件通知/限流、审计导出/
保留清理/SIEM，以及 `searchAssignableMembers` 的 messenger 身份匹配。
