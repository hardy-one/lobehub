# workspace/store — Workspace + WorkspaceMember 持久化（L3-27）

本目录是 `workspace` 限界上下文的 PostgreSQL 存储层，基于主线
`9b42fe3fc5a0e6f09f4a85f378b53c15ace3ee9f` 实现粗粒度基础能力：

- `WorkspaceStore`：`public.workspaces` 的创建、按 id/slug 读取、列表、更新、删除、主 owner
  转移，以及创建时同步写入的 owner membership、默认 team /team member。
- `WorkspaceMemberStore`：`public.workspace_members` 的成员列表 / 查询、添加 / 重复 upsert / 复活、
  角色更新、profile/config 更新、移除、`deleted_at` 墓碑恢复 / 清理、活跃成员角色读取与权限边界。
- `core/`：不接触 I/O 的纯规则（角色校验 / 归一化、slug 格式、默认 team identifier 推导）。

未新增 proto、API、RPC、路由或数据库迁移；未修改 identity 现有权限表查询或既有页面。

## 1. 导出 API

```go
// core
const RoleOwner, RoleAdmin, RoleMember, RoleViewer
const DefaultTeamIdentifier = "TEAM"
func IsWorkspaceSlugValid(slug string) bool
func IsAssignableMemberRole(role string) bool
func IsBuiltInRole(role string) bool
func IsManagerRole(role string) bool
func NormalizeActiveRole(role string, isPrimaryOwner bool) string
func DeriveTeamIdentifier(name string) string
func TeamIdentifierForName(name string) string

// store/workspace_store.go
type WorkspaceStoreOptions struct {
    UserID      string        // 调用者；create 作为 primary owner，list/count 按活跃成员过滤
    WorkspaceID *string       // 可选；非空时单 workspace 操作只允许该 id
    Clock       func() time.Time
}
type WorkspaceRecord struct {
    ID, Slug, Name string
    Description, Avatar *string
    PrimaryOwnerID string
    Settings map[string]any
    Frozen bool
    FrozenReason *string
    FrozenAt *time.Time
    CreatedAt, UpdatedAt time.Time
}
type UserWorkspace struct { WorkspaceRecord; Role string }
type CreateWorkspaceInput struct {
    ID, Name, Slug string
    Description, Avatar *string
    Settings map[string]any // 可选扩展；nil 按 schema 默认写 '{}'
}
type WorkspaceUpdate struct {
    Avatar, Description Optional[*string] // ClearOptional[*string]() 显式写 NULL
    Name, Slug Optional[string]
}
type TransferOwnershipResult struct {
    WorkspaceID string
    PreviousPrimaryOwnerUserID, NewPrimaryOwnerUserID string
    UpdatedAt time.Time
}

func NewWorkspaceStore(db *sql.DB, opts WorkspaceStoreOptions) *WorkspaceStore
func (s *WorkspaceStore) Create(ctx, input CreateWorkspaceInput) (*WorkspaceRecord, error)
func (s *WorkspaceStore) FindByID(ctx, id string) (*WorkspaceRecord, error)
func (s *WorkspaceStore) FindBySlug(ctx, slug string) (*WorkspaceRecord, error)
func (s *WorkspaceStore) ListOwnedWorkspaceIDs(ctx) ([]string, error)
func (s *WorkspaceStore) CountUserMemberships(ctx) (int64, error)
func (s *WorkspaceStore) ListUserWorkspaces(ctx) ([]UserWorkspace, error)
func (s *WorkspaceStore) Update(ctx, id string, patch WorkspaceUpdate) (*WorkspaceRecord, error)
func (s *WorkspaceStore) Delete(ctx, id string) (int64, error)
func (s *WorkspaceStore) TransferPrimaryOwnership(ctx, workspaceID, newOwnerID string) (*TransferOwnershipResult, error)

// store/workspace_member_store.go
type WorkspaceMemberStoreOptions struct {
    UserID      string
    WorkspaceID *string
    Clock       func() time.Time
}
type WorkspaceMemberRecord struct {
    WorkspaceID, UserID, Role string
    Title, Responsibilities *string
    Config map[string]any
    JoinedAt, UpdatedAt time.Time
    DeletedAt *time.Time
}
type AddMemberInput struct { WorkspaceID, UserID, Role string }
type MemberProfileUpdate struct {
    Title, Responsibilities Optional[*string]
    Nickname, BadgeColor Optional[*string]
}
type RemoveMemberResult struct {
    Removed bool
    TeamMembershipsRemoved int64
}

func NewWorkspaceMemberStore(db *sql.DB, opts WorkspaceMemberStoreOptions) *WorkspaceMemberStore
func (s *WorkspaceMemberStore) AddMember(ctx, input AddMemberInput) (*WorkspaceMemberRecord, error)
func (s *WorkspaceMemberStore) GetMember(ctx, workspaceID, userID string) (*WorkspaceMemberRecord, error)
func (s *WorkspaceMemberStore) ListMembers(ctx, workspaceID string, opts ListMembersOptions) ([]WorkspaceMemberRecord, error)
func (s *WorkspaceMemberStore) GetRolesInWorkspaces(ctx, workspaceIDs []string, userID string) (map[string]string, error)
func (s *WorkspaceMemberStore) GetNicknames(ctx, workspaceID string, userIDs []string) (map[string]string, error)
func (s *WorkspaceMemberStore) GetActiveMembershipRole(ctx, workspaceID, userID string) (string, error)
func (s *WorkspaceMemberStore) HasActiveMembership(ctx, workspaceID, userID string) (bool, error)
func (s *WorkspaceMemberStore) HasOwnerAccess(ctx, workspaceID, userID string) (bool, error)
func (s *WorkspaceMemberStore) HasAdminAccess(ctx, workspaceID, userID string) (bool, error)
func (s *WorkspaceMemberStore) UpdateMemberRole(ctx, workspaceID, userID, role string) (int64, error)
func (s *WorkspaceMemberStore) UpdateMemberProfile(ctx, workspaceID, userID string, patch MemberProfileUpdate) (*WorkspaceMemberRecord, error)
func (s *WorkspaceMemberStore) RemoveMember(ctx, workspaceID, userID string) (RemoveMemberResult, error)
func (s *WorkspaceMemberStore) RestoreRemovedMember(ctx, workspaceID, userID, role string) (*WorkspaceMemberRecord, error)
func (s *WorkspaceMemberStore) PurgeRemovedMember(ctx, workspaceID, userID string) (bool, error)
func (s *WorkspaceMemberStore) TransferPrimaryOwnership(ctx, workspaceID, newOwnerID string) (*TransferOwnershipResult, error)
```

`Optional[T]` 与 `knowledge/store`、`identity/store` 的 patch 约定一致：`SetOptional(v)` 写入值，
`ClearOptional[*string]()` 显式写 SQL NULL，未设置字段不进入 `UPDATE`。所有 store 构造后不可变，
可并发使用；按请求构造，避免 `UserID`/`WorkspaceID` 跨请求泄漏。

## 2. Schema 与基线 file:line

基线文件取自只读基线 `/home/hardy/Workspace/LobeHub/lobehub`（与 `9b42fe3` 在这些路径上无差异）。

| 对象                     | 真实 PG schema                                                                                                                                                                                                        | Drizzle schema / 基线模型                                                                                                                                                                                                                                                                           |
| ------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `workspaces`             | `db/schema.sql:6068-6081`（`slug varchar(100)`、`name varchar(255)`、`description`、`avatar`、`primary_owner_id`、`settings jsonb`、`frozen*`）；`workspaces_pkey` `:8445-8449`；`workspaces_slug_idx` `:16952-16955` | `packages/database/src/schemas/workspace.ts:22-52`；`WorkspaceModel` `packages/database/src/models/workspace.ts:101-401`（create `110-155`、delete `157-169`、find `171-186`、owned/list/count `188-233`、update `235-243`、transfer `289-348`）                                                    |
| `workspace_members`      | `db/schema.sql:6006-6016`（`role`、`joined_at`、`updated_at`、`deleted_at`、`title`、`responsibilities`、`config jsonb`）；复合 PK `:8408-8409`；活跃 owner 唯一部分索引 `:16878`；FK `:23938,23946`                  | `packages/database/src/schemas/workspace.ts:58-95`；`WorkspaceMemberModel` `packages/database/src/models/workspaceMember.ts:45-622`（add/get/roles/nicknames/list `56-156`、restore/purge/search `236-344`、remove `346-419`、role/profile `421-490`）；活跃角色 helper `models/workspace.ts:20-73` |
| `workspace_teams`        | `db/schema.sql:6037-6047`；`workspace_teams_workspace_identifier_unique` `:16927`；FK `:23978,23986`                                                                                                                  | `packages/database/src/schemas/workspace.ts:229-256`；创建种子 `models/workspace.ts:136-151`；`deriveTeamIdentifier` `models/workspaceTeam.ts:21-42`                                                                                                                                                |
| `workspace_team_members` | `db/schema.sql:6023-6030`；复合 FK `workspace_team_members_team_workspace_fk` `:23953-23954`；`workspace_team_members_team_user_unique` `:16892`                                                                      | `packages/database/src/schemas/workspace.ts:268-295`；成员移除级联 `models/workspaceMember.ts:399-406`                                                                                                                                                                                              |
| `users`                  | `db/schema.sql:5569-5597`（`users_pkey` `:8253-8257`）                                                                                                                                                                | `packages/database/src/schemas/user.ts:8-64`；`workspaces.primary_owner_id`/`workspace_members.user_id` FK                                                                                                                                                                                          |
| slug 规则                | 数据库仅约束 `varchar(100)`；API 合约 `packages/const/src/workspace.ts:20-33` 定义 3–32 位、`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`                                                                                         | `packages/business-server/src/lambda-routers/workspace.ts:34-40,64-73`                                                                                                                                                                                                                              |
| id 生成                  | schema 默认 `createNanoId(16)`；team/workspace 均为未加前缀的 16 位字母数字                                                                                                                                           | `packages/database/src/utils/idGenerator.ts:5-6`；`WorkspaceModel.create` 未传 id；team/team member 同理由 schema 默认生成                                                                                                                                                                          |
| nickname                 | `NULLIF(trim(config ->> 'nickname'), '')`                                                                                                                                                                             | `packages/database/src/utils/workspaceMemberNickname.ts:10-11`；`WorkspaceMemberModel.getNicknames` `:114-132`                                                                                                                                                                                      |

与元数据表相关的**关键事实**：

- `workspaces` **没有** `deleted_at` / `is_deleted` / `visibility` 列。删除是硬删并由外键
  `ON DELETE CASCADE` 清理关联行；本层不做 workspace 软删或 visibility 过滤。
- `workspace_members.deleted_at` 是成员墓碑（非回收站三值列），活跃判断一律
  `deleted_at IS NULL`；`removeMember` 写墓碑并清空 `title`/`responsibilities`/`config`。
- `workspaces.slug` 有全局唯一索引 `workspaces_slug_idx`；`workspaces.name` **没有唯一约束**。
  同一 name 可重复，只有 team 的 `(workspace_id, identifier)` 在单 workspace 内唯一。
- `workspace_members_unique_active_owner_idx` 仅允许每个 workspace 一条活跃 `role='owner'`；
  `primary_owner_id` 才是唯一 Owner 的归属锚点，未收敛的旧 `owner` 标签按 Admin 处理。

## 3. Scope、归属与权限语义

### 3.1 `WorkspaceStore`

- `UserID` 是调用者：`Create` 将其作为 `primary_owner_id` 与 owner membership；`ListOwnedWorkspaceIDs`
  按 `primary_owner_id = UserID`；`CountUserMemberships`/`ListUserWorkspaces` 只返回该用户的活跃
  membership（不会跨用户泄漏）。
- `WorkspaceID` 是可选单 workspace 边界：非空时 `FindByID`/`Update`/`Delete`/
  `TransferPrimaryOwnership` 对另一个 workspace 返回 `ErrScopeMismatch`；`FindBySlug` 仅在该
  workspace 内解析，其他 workspace 的同 slug 结果是 `(nil, nil)`。`ListUserWorkspaces` 按
  `UserID` 列出所有活跃工作区，与基线 picker 一致，不受单 workspace 限制。
- `Update` 只允许 `UserID` 是目标 workspace 的活跃 Admin/Owner（归一化后的角色）；普通
  Member/Viewer/ 非成员返回 `ErrPermissionDenied`。基线 `WorkspaceModel.update` 本身无权限检查，
  但 cloud 路由由 `wsAdminProcedure` 保护（`packages/business-server/src/lambda-routers/workspace.ts:102-111`）。
- `Delete` 使用 `WHERE id = $1 AND primary_owner_id = $2`，非 primary owner（包括 Admin）
  影响 0 行且不删除，对齐基线 `workspace.ts:166-168`；不存在也返回 0。删除后依赖 FK 级联清理
  memberships/teams/ 关联表。
- `TransferPrimaryOwnership` 在一个事务内：检查当前 `primary_owner_id == UserID`、
  目标必须是活跃成员且角色为 `admin` 或旧 `owner` 标签、比较并交换 `primary_owner_id`、
  把旧 owner 降为 `admin`、把新 owner 升为 `owner`。自传、
  非当前 owner、非成员目标、非 admin 目标等分别返回类型化错误。
- `ListUserWorkspaces` 无分页参数（基线无分页），固定
  `ORDER BY w.updated_at DESC`；本实现追加 `w.id ASC` 作为同时间戳的确定性 tie-break。
- 创建事务同时写入 workspace、owner membership、默认 team（name 同 workspace，identifier
  由 `DeriveTeamIdentifier(name)` 推导，空结果回落 `TEAM`）与 team member；任何一步失败全部回滚。
- 时间戳来自 `Clock`（默认 `time.Now`），包括 workspace `created_at`/`updated_at`、membership
  `joined_at`/`updated_at`、team 时间和删墓碑时间；基线使用 DB `now()`/`new Date()`。

### 3.2 `WorkspaceMemberStore`

- `WorkspaceID` 非空时所有 workspace 级方法只接受该 workspace（含 `GetRolesInWorkspaces` 的
  每个 id）；参数为空则使用 store 配置值，跨 workspace 请求返回 `ErrScopeMismatch`。未配置
  `WorkspaceID` 时每个调用必须给显式 workspace id。
- `ListMembers`/`GetMember`/`GetNicknames` 以及 profile 编辑要求 `UserID` 是该 workspace 的
  活跃成员；非成员（包括其他 workspace 的 owner）返回 `ErrPermissionDenied`，不能跨 workspace 读。
- `AddMember`/`UpdateMemberRole`/`RemoveMember`/`RestoreRemovedMember`/`PurgeRemovedMember`
  要求 `UserID` 是活跃 Admin 或 Owner（旧非 primary owner 标签按 Admin 处理）。Member/Viewer
  不能增删改其他成员，返回 `ErrPermissionDenied`。
- `UpdateMemberProfile` 允许成员编辑自己的 profile；编辑其他成员必须是活跃 Admin/Owner。
  只写提供的字段：`title`/`responsibilities` 支持显式清 NULL；`nickname`/`badgeColor` 在
  `config` 中按 key 合并 / 删除，其他 config key 保留。
- `role` 只接受 `admin`/`member`/`viewer`；`owner` 只能通过 `TransferPrimaryOwnership`。
  主 owner 不能被 `UpdateMemberRole` 降级（`ErrOwnerCannotBeDemoted`）或被
  `RemoveMember` 移除（`ErrOwnerCannotBeRemoved`）。
- `AddMember` 使用 `(workspace_id, user_id)` 复合 PK 的 `ON CONFLICT DO UPDATE`：重复添加更新
  role、清 `deleted_at`、刷新 `joined_at`；默认 role 为 `member`。`GetMember` 只返回活跃行；
  `ListMembers` 默认排墓碑，`IncludeDeleted: true` 才包含。`GetRolesInWorkspaces` 返回原始角色
  （不归一化），只包含活跃行；`GetActiveMembershipRole` 与 `Has*` 做 owner 锚点归一化。
- `RemoveMember` 在单事务内软删 membership、清 `title`/`responsibilities`/`config`，并删除该
  workspace 内此成员的 `workspace_team_members` 行（已移除非主 owner 时返回实际 team 数）。
  其他 workspace 的 team 行不受影响；重复移除是幂等 no-op。`RestoreRemovedMember` 只恢复
  `deleted_at IS NOT NULL` 的行并接受新 role；`PurgeRemovedMember` 只硬删墓碑，活跃成员不删。
- 活跃成员 / 角色查询使用 inner join `workspaces`，避免孤儿 membership 泄漏；`GetNicknames` 使用
  与基线相同的 `NULLIF(trim(config ->> 'nickname'), '')` 语义，空 / 空白昵称不出现在 map。

### 3.3 与基线模型的刻意差异 / 边界

1. **Store 级权限**：基线 `WorkspaceMemberModel`/`WorkspaceModel.update` 本身不做调用者角色
   检查，权限由 cloud router middleware 完成；本 store 在数据层前移了活跃成员 / Admin/Owner 与
   跨 workspace 检查，防止绕过 API 直接调用时越权。未成员 / 跨 workspace 的读取返回
   `ErrPermissionDenied`/`ErrScopeMismatch`，错误消息不含 SQL 或绑定值。
2. **空 / 非法输入**：store 对空 `UserID`（create）、空 `Name`/`Slug`（create/update）、空 member
   user id、非法 role 做 `ErrInvalidInput`/`ErrInvalidRole` 防护；基线模型把这些交给路由 schema
   / 数据库约束。slug 格式与长度校验位于 `core.IsWorkspaceSlugValid`，供 API 层使用；store 仅按
   `varchar(100)` 让数据库约束映射为 `ErrInvalidInput`，因此历史短 slug 仍可读取 / 更新。
3. **ID / 时间**：workspace 与默认 team 的自动 ID 采用与 schema 默认一致的 16 位 `kernel.NewNanoID(16)`
   （不是 `ws_` 前缀）；时间由注入 `Clock` 写入。基线由 Drizzle `$defaultFn`/DB `now()` 生成。
4. **返回形态**：`Update`/`AddMember`/`UpdateMemberProfile` 返回完整记录；基线 Drizzle 返回
   update/insert 结果对象。`Create` 可选接收 `Settings`/`ID`，属兼容的 native 扩展；未传时行为
   与基线一致（默认 `{}`/ 生成 id）。`TransferPrimaryOwnership` 返回 typed 结果而非基线对象
   中的 camelCase 字段，并用哨兵错误替代字符串错误。
5. **JSON/NULL 映射**：`Description`/`Avatar`/`FrozenReason`/`FrozenAt`/`Title`/
   `Responsibilities` 的 SQL NULL 映射为 nil；`workspaces.settings` 与
   `workspace_members.config` 是 JSONB，SQL NULL、JSON `null`、数组 / 标量等非对象值解码为 nil map；
   对象 JSON 解码为 `map[string]any`（空对象 `{}` 解码为非 nil 空 map）。
6. **跨域副作用未实现**：`removeMember` 在基线还清理 `devices`（离开成员的 private/shared-from-personal 设备）、
   `resource_permissions`（成员 grant）、`project_members` 与 `tasks.assignee_user_id`；这些跨
   identity/project/task 领域的清理应在 app/wiring 编排或后续任务实现，本 store 只负责
   `workspace_members` 与 workspace-owned `workspace_team_members`。`WorkspaceModel.delete`
   的 pending `agentHistoryJobs` 转移守卫也未在此引入（需要 agent 域协作）。
7. **剩余方法缺口**：未实现 `workspaceTeam` 完整 API（仅 create 所需的默认 team 种子与
   removeMember 的 team 清理）、邀请 / 分享链接方法
   （`createInvitation`/`findInvitationByToken`/`listPendingInvitations`/`createLinkInvitation`/
   `listLinkInvitations`/`countLinkInvitations`/`revokeLinkInvitation`/`revokeInvitation`/
   `updateInvitationStatus`）、`workspaceAuditLog`、`workspaceUserSettings`、`searchAssignableMembers`、
   `listRemovedMembers`（含 users join 与 audit log 归因）、`getSettings`/`updateSettings`/
   owner-only `downgradeToFree`/`setGracePeriod` 与 API-key/connector 设置助手。
   cloud router 的 “管理员不能通过 remove 移除自己（使用 leave）” 策略也未单独建模；本层
   `RemoveMember` 与基线模型一致，只阻止移除 primary owner，self-leave 留给后续 app/API。
8. **结果顺序**：`ListMembers` 按 `user_id ASC` 提供确定性顺序（基线未规定）；`ListUserWorkspaces`
   保留 `updated_at DESC`；`ListOwnedWorkspaceIDs` 按 `created_at ASC, id ASC`。基线未规定排序处
   只增加确定 tie-break，不改变过滤集合。

## 4. 错误语义

- 类型化数据库错误 `*store.Error`（`errors.go`）含
  `Op`、`Kind`（invalid input / conflict / missing reference / database failure）、`SQLState`、
  `Constraint` 与 `Cause()`；`Error()` **不包含** SQL 文本、绑定值或驱动原始消息。
  `errors.Is` 可匹配基础哨兵与具体哨兵：
  - `ErrConflict` → `ErrSlugConflict`（`workspaces_slug_idx`）、`ErrWorkspaceIDConflict`
    （`workspaces_pkey`）、`ErrActiveOwnerConflict`（`workspace_members_unique_active_owner_idx`）、
    `ErrMemberConflict`（`workspace_members_workspace_id_user_id_pk`）、
    `ErrTeamIdentifierConflict`（`workspace_teams_workspace_identifier_unique`）。
  - `ErrReferenceViolation`（SQLSTATE `23503`，如缺失 user/workspace FK）。
  - `ErrInvalidInput`（`23502`/`23514`/`22001` 等数据形状 / 长度 / 类型错误）。
  - `ErrDatabase`（其他数据库错误；`SQLState` 仍保留在 typed error 字段中）。
- 业务哨兵：`ErrNilDB`、`ErrInvalidInput`、`ErrNotFound`、`ErrPermissionDenied`、
  `ErrScopeMismatch`、`ErrInvalidRole`、`ErrSamePrimaryOwner`、`ErrTargetNotMember`、
  `ErrTargetNotAdmin`、`ErrOwnerCannotBeRemoved`、`ErrOwnerCannotBeDemoted`。
- `context.Canceled` / `context.DeadlineExceeded` 以 `%w` 原样传播（`errors.Is(err, context.Canceled)`
  为 true），不会伪装成 not-found 或 database failure。`nil *sql.DB`（或 nil store）在全部
  导出操作返回 `ErrNilDB`。

## 5. 真实 PG 测试

`main_test.go` 复用现有 native 临时库 harness（PostgreSQL 17+）：

1. 连接本地 `lobe-postgres`（`LOBE_NATIVE_TEST_POSTGRES_DSN` → 默认 DSN → `POSTGRES_PASSWORD`
   → docker inspect 密码），验证 `server_version_num >= 170000`。
2. 创建唯一临时库 `lobe_native_workspace_store_<pid>_<token>_main`（`TEMPLATE template0`），
   应用全部 Goose 迁移。
3. 运行测试；退出时 `DROP DATABASE ... WITH (FORCE)` 并检查同一前缀残留数据库。
   不触碰 `lobechat_test_hl`。

测试文件：

- `workspace_store_test.go`
  - `TestWorkspaceStoreCreateAndRead`：创建 / 读取 / 默认 team 种子（`Acme Labs`→`AL`、非拉丁名→
    `TEAM`）、owner membership、JSON/NULL/Frozen 映射、缺省 id、id/slug 缺失返回 nil。
  - `TestWorkspaceStoreSlugConflictAndUniqueMapping`：slug 冲突事务回滚与 `ErrSlugConflict` 映射、
    workspace PK 冲突、重复 name 允许、overlong slug→`ErrInvalidInput`、缺 user→
    `ErrReferenceViolation`，并断言错误消息不泄露 SQL / 值。
  - `TestWorkspaceStoreListUpdateDeleteScopeAndPermission`：列表 / 排序 / 角色 / 计数、owner/admin
    更新、member/outsider 权限拒绝、NULL clear、空 patch、workspace scope 隔离、owner-only
    删除与 FK 级联。
  - `TestWorkspaceStoreTransferPrimaryOwnership`：自传 / 缺失 / 非 owner / 非成员 / 非 admin 拒绝、
    成功交换 owner/roles、CAS 与旧 owner 失去转移权、旧 owner 标签作为 target 的兼容路径、
    member store 入口。
  - `TestWorkspaceStoresNilDBAndCanceledContext`：全部导出方法的 nil DB 哨兵，以及真实库上的
    context cancel 传播。
- `workspace_member_store_test.go`
  - `TestWorkspaceMemberStoreCRUDProfilesAndLifecycle`：owner 初始行、default/explicit role、
    重复 upsert / 复活、缺失 user FK、列表 / 角色 map、nickname trim、profile/config 合并与清空、
    admin/member/self profile 权限、非 owner 角色边界、primary owner 禁降级 / 禁移除、移除清
    profile/config 与 team 清理、墓碑列表 / 复活 / 恢复 / 清理。
  - `TestWorkspaceMemberStoreScopePermissionAndNormalization`：store `WorkspaceID` 隔离、
    跨 workspace 读 / 写拒绝、member/outsider 权限边界、legacy owner label→admin 归一化与
    HasOwner/HasAdmin 判定。
- `errors_internal_test.go`：SQLSTATE / 约束名到 typed error 与哨兵的映射（无需 DB），及错误
  消息不包含驱动值 / SQL。
- `fixtures_test.go`：表清理、user seed、固定 clock、membership/row 计数 helper。

运行门禁（真实 PG，串行）：

```bash
go test -p 1 -count=1 ./internal/domain/workspace/...
go vet ./internal/domain/workspace/...
golangci-lint run ./internal/domain/workspace/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 6. 未覆盖 / 后续任务

- proto/ConnectRPC/tRPC/OpenAPI handler、鉴权中间件与 API 路由（不在 L3-27 范围）。
- 团队完整模型（`workspaceTeam` list/find/create/update/delete/members）与邀请 / 分享链接、
  workspace audit log、workspace user settings、ownership 转移后的跨域资源处理。
- `searchAssignableMembers` 的 users + `messengerAccountLinks` 目录搜索；`listRemovedMembers` 的
  users join + `workspace_audit_logs` 归因（audit 域依赖）。
- `removeMember` 的跨域设备 / 权限 grant/project member/task assignee 清理，及 workspace 删除的
  pending agent-transfer 守卫；由 app/wiring 或后续领域任务编排。
- `WorkspaceStore` 的 `workspace.settings` 完整写操作（`updateSettings`、API-key/connector
  member policy、`downgradeToFree`、`setGracePeriod`）；本层已完整读映射 `settings` 并在创建时
  支持可选初始 JSON。
