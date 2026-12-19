# workspace API — `WorkspaceService` ConnectRPC handler（L3-29）

本目录把 `lobehub.v1.workspace.WorkspaceService` 的 16 个 unary RPC 接通到 L3-27 合入的
`store.WorkspaceStore` / `store.WorkspaceMemberStore`。本层只做协议适配：生成接口实现、请求
校验与映射、响应映射、错误码翻译、actor 注入消费。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `workspace_handler.go` | `WorkspaceHandler`：实现生成的 `WorkspaceServiceHandler` 接口、`NewWorkspaceHandler(db)`、`Handler`/`Mount`、16 个 RPC、`resolveActor`、按请求构造 scoped workspace/member store |
| `mapping.go` | `store.WorkspaceRecord` / `WorkspaceMemberRecord` / `UserWorkspace` → proto 映射；角色枚举、`Struct`、`Timestamp`、nullable 与 tri-state patch 映射 |
| `errors.go` | store 错误 → ConnectRPC code；Internal/未知错误固定通用消息，不转发 SQL/绑定值/驱动消息 |
| `workspace_handler_auth_test.go` | 全部 16 RPC：缺失 actor / anonymous → `Unauthenticated`；nil DB → 固定 `Internal "internal error"`；参数/枚举/空 ID/长度 → `InvalidArgument` |
| `workspace_handler_pg_test.go` | 真实 PG：workspace 创建/读取/按 slug/list/更新（含 NULL clear）/slug 冲突/删除级联/owner 权限边界，以及 ownership transfer 全路径 |
| `member_handler_pg_test.go` | 真实 PG：成员 list/get/add/upsert/改角色/profile 自编辑与管理员编辑/软删移除/恢复/清理；权限边界、跨 workspace 隔离、伪造请求头无效、scoped fallback |
| `main_test.go` / `fixtures_test.go` / `handler_test_support_test.go` | 临时 PG17 库 harness（`lobe_native_workspace_api_<pid>_<token>_main`，测试后 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`）与 h2c/httptest 支持 |

## 2. RPC ↔ 基线映射

基线依据：只读 `/home/hardy/Workspace/LobeHub/lobehub` 的
`packages/database/src/models/workspace.ts`、`workspaceMember.ts`、
`packages/business-server/src/lambda-routers/workspace.ts`（OSS 为 tRPC 契约 stub，cloud 同路径
覆盖实现）与 `workspaceMember.ts`，以及 `internal/domain/workspace/store/README.md`。

| Proto RPC | 请求 → store | 基线来源 | 权限 / 行为 |
| --- | --- | --- | --- |
| `CheckWorkspaceSlugAvailable` | slug → `WorkspaceStore.FindBySlug`（全局未按 workspace 收窄，匹配全局唯一索引） | `workspace.checkSlugAvailable` | 已认证即可；返回 `available` |
| `CreateWorkspace` | name/slug/description/avatar → `WorkspaceStore.Create` | `WorkspaceModel.create` / `workspace.create` | 调用者为 `primary_owner_id` + owner membership + 默认 team/team member；slug 冲突 `AlreadyExists` |
| `GetWorkspace` | id（可为空，回退 actor workspace）→ `FindByID` + `HasActiveMembership` | `workspace.getById` / `findById` | 非活跃成员/不可见/跨 scope → `NotFound` |
| `GetWorkspaceBySlug` | slug → `FindBySlug` + `HasActiveMembership` | `WorkspaceModel.findBySlug` | 同上 |
| `ListWorkspaces` | — → `ListUserWorkspaces` | `WorkspaceModel.listUserWorkspaces` / `workspace.list` | 仅调用者活跃 membership，附归一化前原始角色；`updated_at DESC, id ASC` |
| `UpdateWorkspace` | id + tri-state name/slug/description/avatar → `WorkspaceStore.Update` | `WorkspaceModel.update` / `workspace.update`（cloud `wsAdminProcedure`） | 活跃 Admin/Owner；Member/Viewer/非成员 `PermissionDenied`；缺失 `NotFound` |
| `DeleteWorkspace` | id → `FindByID` + `GetActiveMembershipRole` + `WorkspaceStore.Delete` | `WorkspaceModel.delete` | 仅 primary owner；非成员 `NotFound`、成员非 owner `PermissionDenied`；硬删 + FK 级联 |
| `TransferWorkspaceOwnership` | workspace_id + new_primary_owner_user_id → `TransferPrimaryOwnership` | `WorkspaceModel.transferPrimaryOwnership` | 仅当前 primary owner；目标须活跃 Admin / legacy owner label；事务内交换 owner/admin |
| `GetWorkspaceMember` | workspace_id + user_id → `GetMember` | `WorkspaceMemberModel.getMember` | 活跃成员可读；缺失/已移除 `NotFound` |
| `ListWorkspaceMembers` | workspace_id + include_deleted → `ListMembers` | `WorkspaceMemberModel.listMembers` / `workspaceMember.list` | 活跃成员可读；默认排墓碑，`include_deleted=true` 含 `deleted_at`；`user_id ASC` |
| `AddWorkspaceMember` | workspace_id + user_id + role（UNSPECIFIED 默认 member）→ `AddMember` | `WorkspaceMemberModel.addMember` | 活跃 Admin/Owner；`(workspace_id, user_id)` upsert / 复活；不能授予 owner；缺 user FK `NotFound` |
| `UpdateWorkspaceMemberRole` | workspace_id + user_id + role → `UpdateMemberRole` | `WorkspaceMemberModel.updateMemberRole` / `workspaceMember.updateRole` | 活跃 Admin/Owner；仅 admin/member/viewer；primary owner 降级 `FailedPrecondition`；缺失/已移除 `NotFound` |
| `UpdateWorkspaceMemberProfile` | workspace_id + user_id + title/responsibilities/nickname/badge_color tri-state → `UpdateMemberProfile` | `WorkspaceMemberModel.updateMemberProfile` / `workspaceMember.updateProfile` | 本成员可自编辑；编辑他人需 Admin/Owner；config 按 key 合并/删除，保留其他 key |
| `RemoveWorkspaceMember` | workspace_id + user_id → `RemoveMember` | `WorkspaceMemberModel.removeMember` / `workspaceMember.remove` | 活跃 Admin/Owner；写软删墓碑、清 profile/config、删 workspace team memberships；primary owner `FailedPrecondition`；重复移除幂等返回 `removed=false` |
| `RestoreWorkspaceMember` | workspace_id + user_id + role → `RestoreRemovedMember` | `WorkspaceMemberModel.restoreMember` | 活跃 Admin/Owner；仅恢复墓碑（active/missing `NotFound`）；不接受 owner |
| `PurgeWorkspaceMember` | workspace_id + user_id → `PurgeRemovedMember` | `WorkspaceMemberModel.purgeRemovedMember` | 活跃 Admin/Owner；只硬删墓碑，活跃成员不删，返回 `purged` |

角色枚举 `WorkspaceMemberRole` 与基线内置角色一致：`owner`/`admin`/`member`/`viewer`。
`Workspace` / `WorkspaceMember` 的 nullable 列（description、avatar、frozen_reason/frozen_at、
title、responsibilities、deleted_at）使用 proto3 `optional` / 可空 Timestamp 保留 SQL NULL；
未设置的 Timestamp 字段即 NULL，JSONB `settings` / `config` 映射为 `google.protobuf.Struct`
（SQL NULL 或非对象 JSON 为未设置）。

请求中的 `name` 校验非空白且 ≤255 字符，`description` ≤1000 字符（与 baseline zod schema 对齐）；
`slug` 在 create/update/checkSlugAvailable 上使用 `core.IsWorkspaceSlugValid`（3–32 位、
`[a-z0-9-]` 边界规则）。历史短 slug 仍可按 id/slug 读取，且未修改 slug 的 update 不触发格式校验。
`UpdateWorkspace` 的 description/avatar 使用 `NullableString` 三态（缺省不改、present 无 value
清 NULL、present 有 value 写入）；name/slug 使用 optional string（缺省不改、present 空值拒绝）。

## 3. Actor 来源、scope 与中间件接线

- `kernel.WithActorContext(ctx, actor)` 由认证层注入；handler 每个 RPC 先 `resolveActor(ctx)`：
  缺失 actor、anonymous、无 UserID 或非法 principal → `CodeUnauthenticated`（不触达 store）。
- **请求体不包含 caller user id**；请求中的 `workspace_id`/`id` 只是目标，不能覆盖 actor。
  `X-User-Id` / `X-Workspace-Id` 请求头对 handler 无影响（真实 PG 测试已验证伪造头无效）。
- 每请求按 actor 构造 `WorkspaceStoreOptions{UserID, WorkspaceID}` 与
  `WorkspaceMemberStoreOptions{UserID, WorkspaceID}`：
  - actor 带 `WorkspaceID()` 时 store 被 pin 到该 workspace；对另一个 workspace 的请求由
    store 返回 `ErrScopeMismatch`，handler 映射为 `NotFound`（不泄露跨 workspace 存在性）。
  - 请求省略 `workspace_id` 且 actor 带 workspace scope 时回退到 actor workspace；
    两者都为空 → `InvalidArgument`。
  - `CheckWorkspaceSlugAvailable` 为全局唯一性查询，只按 actor UserID 构造、不按 workspace
    pin，避免 actor scope 下漏判其他 workspace 已占用 slug。
  - `ListWorkspaces` 与基线 picker 一致，按调用者 userID 列出其活跃 membership，不受 actor
    单 workspace scope 收窄。
- `GetWorkspace` / `GetWorkspaceBySlug` 额外检查 `HasActiveMembership`，防止 store 的
  `FindByID`（本身不校验成员）对非成员泄露 workspace；不可见统一 `NotFound`。
- edge 路由尚未挂载本服务；后续按 identity 的挂载方式：

```go
mux := http.NewServeMux()
api.NewWorkspaceHandler(db).Mount(mux) // 挂载 /lobehub.v1.workspace.WorkspaceService/*
```

## 4. 错误码映射

| store 错误 | ConnectRPC code | 消息 |
| --- | --- | --- |
| `ErrInvalidInput`、`ErrInvalidRole`、`ErrSamePrimaryOwner` | `InvalidArgument` | 安全固定文案（如 `role must be admin, member or viewer`） |
| `ErrSlugConflict` | `AlreadyExists` | `workspace slug already exists` |
| `ErrWorkspaceIDConflict` / `ErrMemberConflict` / `ErrActiveOwnerConflict` / `ErrTeamIdentifierConflict` / `ErrConflict` | `AlreadyExists` | 对应固定文案 |
| `ErrReferenceViolation` | `NotFound` | `referenced record not found` |
| `ErrNotFound`、`ErrTargetNotMember`、`ErrScopeMismatch` | `NotFound` | 固定文案（`ErrScopeMismatch` → `workspace not found`） |
| `ErrTargetNotAdmin` | `FailedPrecondition` | `target user must be an admin` |
| `ErrOwnerCannotBeRemoved` / `ErrOwnerCannotBeDemoted` | `FailedPrecondition` | 固定文案 |
| `ErrPermissionDenied` | `PermissionDenied` | `permission denied` |
| `context.Canceled` / `context.DeadlineExceeded` | `Canceled` / `DeadlineExceeded` | 固定文案 |
| `ErrNilDB`、`ErrDatabase`、未知/非 store 错误 | `Internal` | 固定 `"internal error"`，不含 cause/SQL/绑定值 |

handler 自身的前置校验错误只使用安全消息；`connect.NewError` 仅包装 `errors.New(message)`，
不附加 store `Error.Unwrap()`/`Cause()` 或 metadata details。

## 5. 生成物与门禁

`proto/lobehub/v1/workspace/workspace.proto` 的 `WorkspaceService` 已从 Layer 0 空占位扩展为
16 个 unary RPC；`make gen` 重新生成 `gen/go`（protobuf + gRPC + ConnectRPC）、`gen/ts`
（connect-es / pb）与 `gen/rust`（prost/tonic），全部随本任务提交；`make gen-check` 零差异。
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

## 6. 差异与缺口（不在 L3-29 范围）

- 未实现团队完整模型（`workspaceTeam` list/find/create/update/delete/members）、邀请 / 分享链接、
  workspace audit log、workspace user settings、workspace 设置与统计（`getSettings`/
  `getStatistics`/`getMyStatistics`）、`ensureMarketOrganization`、subscriptions/plan tag ——
  对应 store 尚未支撑或在 store README §6 列为缺口，未在 proto 中发明字段/RPC。
- `workspace_members.deleted_at` 是成员墓碑；`workspaces` 没有 `deleted_at`/`is_deleted` 列，
  `DeleteWorkspace` 是硬删 + FK 级联，不存在 workspace 软删/回收站 RPC。
- 基线 `removeMember` 的跨域清理（devices、resource_permissions、project_members、
  tasks.assignee_user_id）、workspace 删除的 pending agent-transfer 守卫、移除自己应走 `leave`
  的策略未在本层实现（store README §3.3/§6 已记录，等待 app/wiring 或后续任务）。
- 基线 `listMembers` 的 profile join（`WorkspaceMemberSummary.user`）与 `listRemovedMembers`
  的 users/audit 归因未暴露：store 只返回 membership 行，proto 不发明 user 对象字段。
- 仅暴露 store 支撑的 `GetWorkspaceMember` / `ListWorkspaceMembers` 等核心成员操作；
  `GetRolesInWorkspaces`、`GetNicknames`、`HasOwnerAccess` 等内部 helper 未单独开 RPC。
- `AddWorkspaceMember` 的 `role` 省略默认 member；显式 `OWNER` 被拒绝，owner 只能通过
  `TransferWorkspaceOwnership` 产生。`RemoveWorkspaceMember` 对缺失/已移除成员保持 store 的
  幂等语义（`removed=false`），而 `UpdateWorkspaceMemberRole` 对缺失/已移除成员返回 `NotFound`。
- 尚未在 edge Hono/Connect 路由挂载本服务，也未实现 API key scope/限流/tracing 中间件。
