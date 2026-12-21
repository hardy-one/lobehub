# workspace/store — Workspace / Member / Team / UserSettings / Invitation 持久化（L3-27 + L3-33 + L3-C）

本目录是 `workspace` 限界上下文的 PostgreSQL 存储层，基于主线
`c95004a08d3`（既有能力由 L3-27 基于 `9b42fe3fc5a0e6f09f4a85f378b53c15ace3ee9f` 合入）实现粗粒度基础能力：

- `WorkspaceStore`：`public.workspaces` 的创建、按 id/slug 读取、列表、更新、删除、主 owner
  转移，以及创建时同步写入的 owner membership、默认 team /team member。
- `WorkspaceMemberStore`：`public.workspace_members` 的成员列表 / 查询、添加 / 重复 upsert / 复活、
  角色更新（viewer 降级清任务）、profile/config 更新、移除/离开、`deleted_at` 墓碑恢复 / 清理、活跃成员角色读取与权限边界。
- `WorkspaceTeamStore`（L3-33）：`public.workspace_teams` / `public.workspace_team_members` 的
  团队 CRUD、标识符唯一、成员添加 / 移除 / 角色、成员计数列表、workspace 作用域隔离与级联清理。
- `WorkspaceUserSettingsStore`（L3-33）：`public.workspace_user_settings` 按
  `(workspace_id, user_id)` 作用域的读取、默认值回落、upsert、基线语义的 read→merge→write
  更新（含 JSONB 深层合并）、删除与 `joined_at` 查询。
- `WorkspaceInvitationStore`（L3-33）：`public.workspace_invitations` 的邀请 / 分享链接创建、
  token 查询、待处理列表、live 链接列表与计数、撤销、状态流转与接受时的事务内 membership 创建/复活/复用。
- `core/`：不接触 I/O 的纯规则（角色校验 / 归一化、slug 格式、默认 team identifier 推导）。

基础 store 阶段未新增 proto、API、RPC、路由或数据库迁移；未修改 identity 现有权限表
查询或既有页面。后续按任务追加的章节单独记录各自差异；LOBE-781 审计日志仅新增
`00021` append-only 触发器迁移，不改变 `workspace_audit_logs` 冻结列。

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
type RemoveMemberResult struct {
    Removed                    bool
    TeamMembershipsRemoved     int64
    RemovedDeviceIDs           []string
    ResourcePermissionsRemoved int64
    ProjectMembersRemoved      int64
    TaskAssignmentsCleared     int64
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
func (s *WorkspaceMemberStore) LeaveWorkspace(ctx, workspaceID string) (RemoveMemberResult, error)
func (s *WorkspaceMemberStore) RestoreRemovedMember(ctx, workspaceID, userID, role string) (*WorkspaceMemberRecord, error)
func (s *WorkspaceMemberStore) PurgeRemovedMember(ctx, workspaceID, userID string) (bool, error)
func (s *WorkspaceMemberStore) TransferPrimaryOwnership(ctx, workspaceID, newOwnerID string) (*TransferOwnershipResult, error)
```

L3-33 新增导出 API：

```go
// store/workspace_team_store.go
type WorkspaceTeamStoreOptions struct {
    UserID      string      // 调用者；读需活跃成员，写需活跃 Admin/Owner；Create 的默认 created_by
    WorkspaceID *string     // 可选；非空时所有操作只允许该 workspace
    Clock       func() time.Time
}
type WorkspaceTeamRecord struct {
    ID, WorkspaceID, Name, Identifier string
    Description, Avatar, CreatedBy    *string
    CreatedAt, UpdatedAt              time.Time
}
type WorkspaceTeamWithMemberCount struct { WorkspaceTeamRecord; MemberCount int64 }
type WorkspaceTeamMemberRecord struct {
    ID, TeamID, WorkspaceID, UserID, Role string
    CreatedAt                             time.Time
}
type CreateWorkspaceTeamInput struct {
    ID, WorkspaceID, Name, Identifier string
    Description, Avatar               *string
    CreatedBy                         string   // 空则取 store UserID
    MemberUserIDs                     []string // 仅保留活跃 workspace 成员
}
type WorkspaceTeamUpdate struct {
    Avatar, Description Optional[*string]
    Identifier, Name    Optional[string]
}

func NewWorkspaceTeamStore(db *sql.DB, opts WorkspaceTeamStoreOptions) *WorkspaceTeamStore
func (s *WorkspaceTeamStore) List(ctx, workspaceID string) ([]WorkspaceTeamWithMemberCount, error)
func (s *WorkspaceTeamStore) FindByID(ctx, workspaceID, teamID string) (*WorkspaceTeamRecord, error)
func (s *WorkspaceTeamStore) FindByIDs(ctx, workspaceID string, teamIDs []string) ([]WorkspaceTeamRecord, error)
func (s *WorkspaceTeamStore) IsIdentifierTaken(ctx, workspaceID, identifier, excludeTeamID string) (bool, error)
func (s *WorkspaceTeamStore) Create(ctx, input CreateWorkspaceTeamInput) (*WorkspaceTeamRecord, error)
func (s *WorkspaceTeamStore) Update(ctx, workspaceID, teamID string, patch WorkspaceTeamUpdate) (*WorkspaceTeamRecord, error)
func (s *WorkspaceTeamStore) Delete(ctx, workspaceID, teamID string) (*WorkspaceTeamRecord, error)
func (s *WorkspaceTeamStore) ListMembers(ctx, workspaceID, teamID string) ([]WorkspaceTeamMemberRecord, error)
func (s *WorkspaceTeamStore) ListMemberUserIDs(ctx, workspaceID, teamID string) ([]string, error)
func (s *WorkspaceTeamStore) GetMember(ctx, workspaceID, teamID, userID string) (*WorkspaceTeamMemberRecord, error)
func (s *WorkspaceTeamStore) AddMembers(ctx, workspaceID, teamID string, userIDs []string) ([]string, error)
func (s *WorkspaceTeamStore) RemoveMember(ctx, workspaceID, teamID, userID string) (bool, error)
func (s *WorkspaceTeamStore) UpdateMemberRole(ctx, workspaceID, teamID, userID, role string) (int64, error)

// store/workspace_user_settings_store.go
type WorkspaceUserSettingsStoreOptions struct {
    UserID      string      // 调用者；必须是 workspace 活跃成员
    WorkspaceID *string
    Clock       func() time.Time
}
type WorkspaceUserSettingsRecord struct {
    ID, WorkspaceID, UserID string
    Preference              map[string]any
    CreatedAt, UpdatedAt    time.Time
}

func NewWorkspaceUserSettingsStore(db *sql.DB, opts WorkspaceUserSettingsStoreOptions) *WorkspaceUserSettingsStore
func (s *WorkspaceUserSettingsStore) Get(ctx, workspaceID string) (*WorkspaceUserSettingsRecord, error)
func (s *WorkspaceUserSettingsStore) GetPreference(ctx, workspaceID string) (map[string]any, error)
func (s *WorkspaceUserSettingsStore) Upsert(ctx, workspaceID string, preference map[string]any) (*WorkspaceUserSettingsRecord, error)
func (s *WorkspaceUserSettingsStore) UpdatePreference(ctx, workspaceID string, patch map[string]any) (*WorkspaceUserSettingsRecord, error)
func (s *WorkspaceUserSettingsStore) Delete(ctx, workspaceID string) (bool, error)
func (s *WorkspaceUserSettingsStore) GetJoinedAt(ctx, workspaceID string) (*time.Time, error)

// store/workspace_invitation_store.go
const InvitationStatusPending, InvitationStatusAccepted, InvitationStatusExpired, InvitationStatusRevoked
const InvitationExpiryDays = 7
const InvitationTokenLength = 32
func IsInvitationStatus(status string) bool
func IsInvitationTransitionStatus(status string) bool

type WorkspaceInvitationStoreOptions struct {
    UserID      string      // 调用者 / inviter_id；管理类操作需活跃 Admin/Owner
    WorkspaceID *string
    Clock       func() time.Time
}
type WorkspaceInvitationRecord struct {
    ID, WorkspaceID, InviterID string
    Email                      *string
    Role, Token, Status        string
    Reusable                   bool
    ExpiresAt                  *time.Time
    CreatedAt, UpdatedAt       time.Time
}
type CreateInvitationInput struct {
    ID, WorkspaceID string
    Email           *string
    Role, Token     string
    ExpiresAt       *time.Time // nil 默认 Clock + 7 天
}
type CreateLinkInvitationInput struct {
    ID, WorkspaceID string
    Role, Token     string
    ExpiresAt       *time.Time // nil 表示永不过期（仅 reusable 允许）
}

func NewWorkspaceInvitationStore(db *sql.DB, opts WorkspaceInvitationStoreOptions) *WorkspaceInvitationStore
func (s *WorkspaceInvitationStore) CreateInvitation(ctx, input CreateInvitationInput) (*WorkspaceInvitationRecord, error)
func (s *WorkspaceInvitationStore) CreateLinkInvitation(ctx, input CreateLinkInvitationInput) (*WorkspaceInvitationRecord, error)
func (s *WorkspaceInvitationStore) FindByToken(ctx, token string) (*WorkspaceInvitationRecord, error)
func (s *WorkspaceInvitationStore) ListPendingInvitations(ctx, workspaceID string) ([]WorkspaceInvitationRecord, error)
func (s *WorkspaceInvitationStore) ListLinkInvitations(ctx, workspaceID string) ([]WorkspaceInvitationRecord, error)
func (s *WorkspaceInvitationStore) CountLinkInvitations(ctx, workspaceID string) (int64, error)
func (s *WorkspaceInvitationStore) RevokeLinkInvitation(ctx, workspaceID, id string) (bool, error)
func (s *WorkspaceInvitationStore) RevokeInvitation(ctx, workspaceID, id string) (*WorkspaceInvitationRecord, error)
func (s *WorkspaceInvitationStore) UpdateInvitationStatus(ctx, workspaceID, id, status string) (*WorkspaceInvitationRecord, error)
func (s *WorkspaceInvitationStore) AcceptInvitation(ctx, token string) (*WorkspaceInvitationRecord, error)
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
| `workspace_teams`        | `db/schema.sql:6037-6047`；`workspace_teams_pkey` `:8429-8433`；`workspace_teams_id_workspace_unique` `:8421-8425`；`workspace_teams_workspace_identifier_unique` `:16924-16927`；FK `created_by`→`users` `SET NULL` `:23974-23978`、`workspace_id` `CASCADE` `:23982-23986` | `packages/database/src/schemas/workspace.ts:229-257`；创建种子 `models/workspace.ts:136-151`；`deriveTeamIdentifier` `models/workspaceTeam.ts:21-42`；`WorkspaceTeamModel` `models/workspaceTeam.ts:48-269`                                                                                          |
| `workspace_team_members` | `db/schema.sql:6023-6030`；`workspace_team_members_pkey` `:8413-8417`；复合 FK `workspace_team_members_team_workspace_fk` `:23950-23954`；`user_id` FK `:23958-23962`；`workspace_id` FK `:23966-23970`；`workspace_team_members_team_user_unique` `:16889-16892` | `packages/database/src/schemas/workspace.ts:268-297`；`WorkspaceTeamModel` 成员方法 `models/workspaceTeam.ts:204-269`；成员移除级联 `models/workspaceMember.ts:399-406`                                                                                                                         |
| `workspace_user_settings` | `db/schema.sql:6054-6061`（`id uuid default gen_random_uuid()`、`preference jsonb NOT NULL DEFAULT '{}'`）；`workspace_user_settings_pkey` `:8437-8441`；`workspace_user_settings_workspace_id_user_id_unique` `:16938-16941`；FK `user_id`/`workspace_id` `CASCADE` `:23990-24002` | `packages/database/src/schemas/workspace.ts:186-216`；`WorkspaceUserSettingsModel` `models/workspaceUserSettings.ts:108-300`（`get` `125`、`getPreference` `139`、`updatePreference` `156`、`getJoinedAt` `204`、`mutatePreference` `269`）；`mergePreferencePatch` `:20-80`；通知合并 `packages/utils/src/mergeNotificationSettings.ts:12-109` |
| `workspace_invitations`  | `db/schema.sql:5986-5999`（`reusable boolean DEFAULT false`、`expires_at timestamptz`、`status DEFAULT 'pending'`）；`workspace_invitations_pkey` `:8389-8393`；`workspace_invitations_token_unique` `:8397-8401`；`workspace_invitations_expiry_required` CHECK `:5998`；索引 `:16847-16871`；FK `inviter_id`/`workspace_id` `CASCADE` `:23918-23930` | `packages/database/src/schemas/workspace.ts:99-137`；`WorkspaceMemberModel` 邀请方法 `models/workspaceMember.ts:493-621`（create `495`、findByToken `513`、listPending `520`、listLink `536`、countLink `549`、createLink `568`、revokeLink `593`、revoke `609`、updateStatus `616`）；`INVITATION_EXPIRY_DAYS = 7` `packages/const/src/workspace.ts:10` |
| `users`                  | `db/schema.sql:5569-5597`（`users_pkey` `:8253-8257`）                                                                                                                                                                | `packages/database/src/schemas/user.ts:8-64`；`workspaces.primary_owner_id`/`workspace_members.user_id` FK                                                                                                                                                                                          |
| slug 规则                | 数据库仅约束 `varchar(100)`；API 合约 `packages/const/src/workspace.ts:20-33` 定义 3–32 位、`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`                                                                                         | `packages/business-server/src/lambda-routers/workspace.ts:34-40,64-73`                                                                                                                                                                                                                              |
| id 生成                  | schema 默认 `createNanoId(16)`；workspace/team/invitation 均生成未加前缀的 16 位字母数字；`workspace_user_settings.id` / `workspace_team_members.id` 为 `uuid DEFAULT gen_random_uuid()`；邀请 token 为 32 位 NanoID | `packages/database/src/utils/idGenerator.ts:5-6`；`WorkspaceModel.create` 未传 id；team/invitation 同理由 schema 默认生成；token `workspaceMember.ts:502,581`                                                                                                                                      |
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
- `workspace_teams` 的 `identifier` 仅在单 workspace 内唯一（`(workspace_id, identifier)`），
  `(id, workspace_id)` 唯一供 `workspace_team_members` 的复合 FK 使用；`created_by` 指向 `users`
  且 `ON DELETE SET NULL`。`workspace_team_members` 的 `(team_id, workspace_id)` 复合 FK 钉住
  成员的 workspace 必须等于 team 的 workspace，删除 team 或 workspace 级联删除团队关系；
  `(team_id, user_id)` 唯一。
- `workspace_user_settings` 业务唯一性是 `(workspace_id, user_id)` 唯一索引（不是复合主键），
  `preference` 为 `NOT NULL DEFAULT '{}'` 的整个 JSONB 偏好包；FK 分别级联到 `workspaces` 与
  `users`，**不**依赖 `workspace_members` 行，因此成员离开后旧偏好仍在，由成员校验在读路径拦截。
- `workspace_invitations` 的 `token` 全局唯一；普通邀请 `reusable=false` 且必须有 `expires_at`
  （CHECK `workspace_invitations_expiry_required`），分享链接 `reusable=true` 允许
  `expires_at IS NULL` 表示永不过期；`status` 默认 `'pending'`，接受过的普通邀请为
  `'accepted'`，链接接受后保持 `'pending'`。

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
- `Delete` 使用 `WHERE id = $1 AND primary_owner_id = $2`，非 primary owner（包括 Admin）
  影响 0 行且不删除，对齐基线 `workspace.ts:166-168`；不存在也返回 0。事务内先锁
  workspace 行并检查 `agent_history_jobs` 中 `status='pending' AND type='transfer'` 且
  source/target workspace 为该 id 的行，命中返回 `ErrPendingAgentTransfer`（copy 不阻塞）。
  删除后依赖 FK 级联清理 memberships/teams/ 关联表，提交失败整体回滚。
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
  `RemoveMember` 移除（`ErrOwnerCannotBeRemoved`）；`RemoveMember` 也不能移除自己
  （`ErrCannotRemoveSelf`）。`UpdateMemberRole` 降级为 `viewer` 时同事务删除该成员在
  任务上的 assignee 归属（`tasks.assignee_user_id = NULL`，刷新 `updated_at`）。
- `AddMember` 使用 `(workspace_id, user_id)` 复合 PK 的 `ON CONFLICT DO UPDATE`：重复添加更新
  role、清 `deleted_at`、刷新 `joined_at`；默认 role 为 `member`。`GetMember` 只返回活跃行；
  `ListMembers` 默认排墓碑，`IncludeDeleted: true` 才包含。`GetRolesInWorkspaces` 返回原始角色
  （不归一化），只包含活跃行；`GetActiveMembershipRole` 与 `Has*` 做 owner 锚点归一化。
- `RemoveMember` 在单事务内软删 membership、清 `title`/`responsibilities`/`config`，并按
  workspace 作用域清理该成员的跨域关联：`devices`（仅 `visibility='private'` 或
  `shared_from_device_id IS NOT NULL` 的行，public 直接登记设备保留）、
  `resource_permissions`（`user_id` 为该成员，workspace-wide 行保留）、
  `project_members`、`workspace_team_members`，以及清空 `tasks.assignee_user_id`
  （并刷新 `updated_at`）。其他 workspace 的关联行、其他成员行与 workspace-wide 行不受影响。
  返回实际清理计数/设备 id；重复移除是幂等 no-op。`RestoreRemovedMember` 只恢复
  `deleted_at IS NOT NULL` 的行并接受新 role；`PurgeRemovedMember` 只硬删墓碑，活跃成员不删。
- `LeaveWorkspace` 以 store 自身 `UserID` 为离开对象，复用同一事务清理与 owner 守卫：
  primary owner 返回 `ErrOwnerCannotLeave`（须先转移所有权），非活跃成员返回
  `ErrPermissionDenied`，已离开成员幂等返回 `Removed=false`；`WorkspaceID` pin 跨 workspace
  仍返回 `ErrScopeMismatch`。
- 活跃成员 / 角色查询使用 inner join `workspaces`，避免孤儿 membership 泄漏；`GetNicknames` 使用
  与基线相同的 `NULLIF(trim(config ->> 'nickname'), '')` 语义，空 / 空白昵称不出现在 map。

### 3.3 `WorkspaceTeamStore`

- 读操作（`List`/`FindByID`/`FindByIDs`/`IsIdentifierTaken`/`ListMembers`/`ListMemberUserIDs`/
  `GetMember`）要求 `UserID` 是目标 workspace 的活跃成员；写操作（`Create`/`Update`/`Delete`/
  `AddMembers`/`RemoveMember`/`UpdateMemberRole`）要求活跃 Admin 或 Owner，未成员 / 越权返回
  `ErrPermissionDenied`。
- 所有方法先经 `WorkspaceID` pin 解析：pin 非空时显式传入其他 workspace 返回
  `ErrScopeMismatch`，传空串则使用 pin；未 pin 且 workspace id 为空返回 `ErrInvalidInput`。
- `List` 与基线一致返回每个团队及成员计数，按 `name ASC`；追加 `id ASC` 作为同名的确定性
  tie-break。`FindByIDs` 去重并按 `id ASC` 返回；`ListMembers` 按 `created_at ASC`，追加
  `user_id ASC` tie-break。跨 workspace 的 team id 在 `FindByID`/`Update`/`Delete`/
  `GetMember` 返回 `(nil, nil)`，在 `ListMembers`/`AddMembers`/`RemoveMember`/`UpdateMemberRole`
  返回空结果 / 0 行，不泄漏存在性。
- `Create` 在一个事务内插入团队并批量加入 `MemberUserIDs`：先对 `workspace_members` 活跃行
  加 `FOR SHARE` 锁，过滤空值 / 重复 / 非活跃 / 非成员（与基线 `lockActiveMemberIds` 一致），再
  `ON CONFLICT (team_id, user_id) DO NOTHING` 插入，role 默认 `'member'`。`CreatedBy` 为空时
  取 store `UserID`；若显式 `CreatedBy` 指向不存在的 user，FK 映射为 `ErrReferenceViolation`。
- `Update` 为部分更新并始终刷新 `updated_at`（基线 `update` 同样写 `updatedAt`）；`Description`/
  `Avatar` 支持 `ClearOptional[*string]()` 写 SQL NULL。`Delete` 返回被删除行并由
  `workspace_team_members_team_workspace_fk` 级联清理团队关系；workspace 删除级联团队与成员。
- `AddMembers` 保持输入顺序返回“本次新插入”的 user id（幂等）；先验证 team 属于该 workspace，
  再锁活跃成员。`RemoveMember` 返回是否真的删除了行。`UpdateMemberRole` 是 native 扩展：基线
  schema 预留 `role` 列但无写 API（默认均为 `'member'`），本层接受可分配的
  `admin`/`member`/`viewer`（非法返回 `ErrInvalidRole`）并返回影响行数。

### 3.4 `WorkspaceUserSettingsStore`

- 作用域固定为 store 的 `UserID` + 目标 `WorkspaceID` 的 `(workspace_id, user_id)` 对，查询永不带
  其他用户 / 其他 workspace 的行。除 `GetJoinedAt` 外，所有读写都要求调用者是该 workspace 的
  活跃成员（与 schema 注释的“离开后孤儿行由成员守卫拦截”一致）；`GetJoinedAt` 只读自身活跃
  membership，非成员 / 已移除 / 其他 workspace 返回 `(nil, nil)`。
- `Get` 在无行或已删除时返回 `(nil, nil)`；`GetPreference` 对齐基线 `row?.preference ?? {}`，
  miss / JSON null / 非对象值统一回落为非 nil 空 map `{}`。`Upsert` 整包替换（`nil` 写 `{}`），
  创建时 `created_at = updated_at = Clock`，冲突更新只改 `preference` 与 `updated_at`，保留
  `created_at`。
- `UpdatePreference` 复刻基线 `mutatePreference` 的事务语义：先
  `INSERT ... ON CONFLICT DO NOTHING` 懒建行，再 `SELECT ... FOR UPDATE` 锁行，读→合并→写，
  因此首次并发写不会互相覆盖。合并规则与 `mergePreferencePatch` 一致：顶层 key 替换；
  `agentDeviceOverrides`、`agentModelOverrides`、`agentModeOverrides`、
  `sidebarAgentVisibilityOverrides`、`sidebarGroupAssignments`、`sidebarPinnedOverrides` 深一层合并；
  `notification` 按 channel / `items[category]` / `im.platforms[platform]` 逐层合并（对齐
  `mergeNotificationSettings`）；显式 `nil` 值按 JSON null 写入。
- `Delete` 硬删调用者自己的偏好行，返回是否删除了行；workspace / user 删除均由 FK
  `ON DELETE CASCADE` 清理。`GetJoinedAt` 返回 `workspace_members.joined_at`。

### 3.5 `WorkspaceInvitationStore`

- 管理类操作（`CreateInvitation`/`CreateLinkInvitation`/`ListPendingInvitations`/
  `ListLinkInvitations`/`CountLinkInvitations`/`RevokeLinkInvitation`/`RevokeInvitation`/
  `UpdateInvitationStatus`）要求 `UserID` 是目标 workspace 的活跃 Admin 或 Owner（对齐基线
  `wsCompatAdminProcedure`）。`FindByToken` 与 `AcceptInvitation` 不要求成员身份（受邀人尚未加入），
  但 `token` 是全局 secret：未 pin 时按 token 全局查找，pin 非空时其他 workspace 的 token 返回
  `(nil, nil)`。
- `CreateInvitation` 写 `reusable=false`、`status='pending'`、`inviter_id=UserID`，role 默认
  `'member'`（仅允许 `admin`/`member`/`viewer`），`expires_at` 默认 `Clock + 7*24h`
  （`INVITATION_EXPIRY_DAYS = 7`），生成 16 位 id 与 32 位 token。`CreateLinkInvitation` 写
  `reusable=true`、`email=NULL`，`ExpiresAt == nil` 表示永不过期（满足
  `workspace_invitations_expiry_required`）。`ID`/`Token` 为可选 native 扩展字段，用于确定性
  调用与冲突测试；留空时按 schema 默认生成。
- `ListPendingInvitations` 仅返回 `status='pending' AND reusable=false` 的单次邀请（按
  `created_at ASC, id ASC`）；`ListLinkInvitations` / `CountLinkInvitations` 只认
  `reusable=true AND status='pending' AND (expires_at IS NULL OR expires_at > Clock)`，列表按
  `created_at DESC, id ASC`。`RevokeLinkInvitation` 只撤销本 workspace 的 pending reusable 链接
  并刷新 `updated_at`，返回是否命中；`RevokeInvitation` 按 workspace 作用域把任意邀请置为
  `revoked`；`UpdateInvitationStatus` 仅接受 `accepted`/`expired`/`revoked`。后两者与基线
  `revokeInvitation`/`updateInvitationStatus` 一致，只改 `status` 不改 `updated_at`。
- `AcceptInvitation` 在事务中按 token 锁定行：`status != 'pending'` 返回
  `ErrInvitationNotPending`（覆盖重复接受、已撤销、已过期状态）；`expires_at != nil && now >=
  expires_at` 返回 `ErrInvitationExpired`（与 SQL 的 `expires_at > now` 严格边界一致）；
  有 email 的邀请在事务内读取 `users.email` 并忽略大小写比对，不匹配（含用户无 email 或
  用户不存在）返回 `ErrInvitationEmailMismatch` 且不改状态。校验通过后在同一事务内加入
  workspace：缺 membership 插入邀请角色、`deleted_at IS NOT NULL` 墓碑复活并写入邀请角色
  （刷新 `joined_at`/`updated_at`）、已活跃 membership 原样复用（不降级既有角色）。单次邀请
  原子置为 `accepted`，可复用链接保持 `pending` 并可被多次接受；未知 token 返回 `(nil, nil)`。
  任一步失败整体回滚（含 membership 与状态）。审计日志、通知与邮件发送不在 store 内，见 §6。

### 3.6 与基线模型的刻意差异 / 边界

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
6. **跨域清理已落 store 事务**：`removeMember` / `leaveMember` 的 devices、
   resource_permissions、project_members、workspace_team_members、tasks.assignee_user_id 清理
   与 `WorkspaceModel.delete` 的 pending agent-transfer 守卫均已在 store 内与 membership 写同一
   事务实现（基线 devices 删除在事务外，本层收紧为事务内回滚；`agent_history_jobs` 仅阻塞
   `status='pending' AND type='transfer'`）。审计日志、邮件、在线 gateway socket 反注册与
   其他领域副作用仍未在 store 内实现。
7. **剩余方法缺口**：未实现 `workspaceAuditLog`、`searchAssignableMembers`、
   `listRemovedMembers`（含 users join 与 audit log 归因）、`getSettings`/`updateSettings`/
   owner-only `downgradeToFree`/`setGracePeriod` 与 API-key/connector 设置助手。邀请接受
   已接入 membership 写入，但 audit log / 邮件 / 通知 / 限流等跨域编排仍由 app/wiring 或后续
   任务补齐。
8. **结果顺序**：`ListMembers` 按 `user_id ASC` 提供确定性顺序（基线未规定）；`ListUserWorkspaces`
   保留 `updated_at DESC`；`ListOwnedWorkspaceIDs` 按 `created_at ASC, id ASC`。基线未规定排序处
   只增加确定 tie-break，不改变过滤集合。
9. **Team / Settings / Invitation 权限前移**：基线 `WorkspaceTeamModel`、
   `WorkspaceUserSettingsModel` 与邀请方法本身不做角色或成员检查（由 cloud router 负责）；本层
   store 统一在数据层前移活跃成员 / Admin-Owner 守卫，防止绕过 API 直接越权。基线
   `revokeInvitation(id)` / `updateInvitationStatus(id, status)` 不限定 workspace，本层改为按
   workspace 作用域更新并返回更新后的行（`(nil, nil)` 表示不存在或不在该 workspace）。
10. **Invitation 接受语义**：基线 `WorkspaceMemberModel` 只提供状态写方法，没有接受流程；本层
    `AcceptInvitation` 把 schema 注释的“单次邀请接受后 `accepted`、分享链接保持 `pending`”与
    过期边界、邮箱归属校验、membership 创建/复活/复用固化为单个事务。`CreateInvitation` 使用
    crypto/rand 的 `kernel.NewNanoID(32)` 生成 token（基线普通邀请用非安全 `nanoid(32)`、链接用
    安全 `secureNanoid(32)`）；`expiresAt` 用精确 `+7*24h` 而非 JS `setDate(getDate()+7)` 的本地
    日历日。基线 `revokeInvitation` / `updateInvitationStatus` / 接受状态写均不改 `updated_at`；
    本层保持该行为，仅 `RevokeLinkInvitation` 写 `updated_at`（与基线一致）。
11. **UserSettings 合并与默认值**：`UpdatePreference` 逐层复刻基线合并（顶层替换、override map
    深一层、notification 逐 channel/category/platform 合并），但 Go 的 `map[string]any` 无
    JS `undefined`，因此“key 不存在”与“显式 nil（JSON null）”由调用方区分；`GetPreference` 对
    非对象 JSON（数组 / 标量 / null）统一返回 `{}`，基线在运行时会原样返回非对象值（TS 类型
    假定 object）。`Delete` 是 native 扩展（基线仅靠 FK 级联）。
12. **Team native 扩展**：`CreateWorkspaceTeamInput.ID`、`GetMember`、`UpdateMemberRole` 为
    native 扩展；基线 `WorkspaceTeamModel` 的 `create` 始终由 schema 默认生成 id，且没有成员
    角色写方法（schema 预留 `role` 列，默认 `'member'`）。团队标识符的 `varchar(16)` / 团队名
    `varchar(255)` 长度约束由数据库报错映射为 `ErrInvalidInput`，本层不额外强制大写或格式。

## 4. 错误语义

- 类型化数据库错误 `*store.Error`（`errors.go`）含
  `Op`、`Kind`（invalid input / conflict / missing reference / database failure）、`SQLState`、
  `Constraint` 与 `Cause()`；`Error()` **不包含** SQL 文本、绑定值或驱动原始消息。
  `errors.Is` 可匹配基础哨兵与具体哨兵：
  - `ErrConflict` → `ErrSlugConflict`（`workspaces_slug_idx`）、`ErrWorkspaceIDConflict`
    （`workspaces_pkey`）、`ErrActiveOwnerConflict`（`workspace_members_unique_active_owner_idx`）、
    `ErrMemberConflict`（`workspace_members_workspace_id_user_id_pk`）、
    `ErrTeamIdentifierConflict`（`workspace_teams_workspace_identifier_unique`）、
    `ErrTeamIDConflict`（`workspace_teams_pkey`、`workspace_teams_id_workspace_unique`）、
    `ErrTeamMemberConflict`（`workspace_team_members_pkey`、
    `workspace_team_members_team_user_unique`）、`ErrInvitationIDConflict`
    （`workspace_invitations_pkey`）、`ErrInvitationTokenConflict`
    （`workspace_invitations_token_unique`）、`ErrUserSettingsIDConflict`
    （`workspace_user_settings_pkey`）、`ErrUserSettingsConflict`
    （`workspace_user_settings_workspace_id_user_id_unique`）。
  - `ErrReferenceViolation`（SQLSTATE `23503`，如缺失 user/workspace FK）。
  - `ErrInvalidInput`（`23502`/`23514`/`22001` 等数据形状 / 长度 / 类型错误，含
    `workspace_invitations_expiry_required` CHECK）。
  - `ErrDatabase`（其他数据库错误；`SQLState` 仍保留在 typed error 字段中）。
- 业务哨兵：`ErrNilDB`、`ErrInvalidInput`、`ErrNotFound`、`ErrPermissionDenied`、
  `ErrScopeMismatch`、`ErrInvalidRole`、`ErrSamePrimaryOwner`、`ErrTargetNotMember`、
  `ErrTargetNotAdmin`、`ErrOwnerCannotBeRemoved`、`ErrOwnerCannotLeave`、`ErrOwnerCannotBeDemoted`、
  `ErrCannotRemoveSelf`、`ErrPendingAgentTransfer`、`ErrInvitationNotPending`、
  `ErrInvitationExpired`、`ErrInvitationEmailMismatch`、`ErrInvalidInvitationStatus`。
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
- `workspace_team_store_test.go`（L3-33）
  - `TestWorkspaceTeamStoreCreateListFindAndScope`：默认 / 显式字段与 NULL 映射、初始成员过滤
    （只留活跃成员、去重）、成员计数列表与排序、按 id/ids 查询、identifier 查重 / 排除、
    跨 workspace 隔离与 `WorkspaceID` pin 的 `ErrScopeMismatch`。
  - `TestWorkspaceTeamStoreUpdateDeleteCleanupAndConstraints`：部分更新 / 清 NULL / 空 patch
    刷新 `updated_at`、缺失与跨 workspace no-op、重名与重复 id / 超长字段 / 缺失 creator 的约束
    映射、删除 team 级联 team members、creator user 删除置空 `created_by`、workspace 删除级联。
  - `TestWorkspaceTeamStoreMembersPermissionsAndCleanup`：member/viewer/outsider 读权限与写拒绝、
    admin 幂等添加成员（忽略非成员 / 跨 workspace）、成员角色更新、移除成员、workspace 成员
    移除时清理全部 team memberships。
  - `TestWorkspaceTeamStoreNilDBAndCanceledContext`：全部导出方法 nil DB 哨兵、context cancel
    传播、未 pin 空 workspace 的 `ErrInvalidInput`。
- `workspace_user_settings_store_test.go`（L3-33）
  - `TestWorkspaceUserSettingsStoreReadUpsertDefaultsAndScope`：缺行默认值、upsert 往返 /
    整包替换、schema 默认 `'{}'`、JSON null / 数组 / 标量 / 空对象的 JSONB 映射、user+workspace
    双向隔离、删除只影响自身行、非成员权限拒绝、`GetJoinedAt` 与移除成员、workspace 删除级联、
    `WorkspaceID` pin。
  - `TestWorkspaceUserSettingsStoreUpdatePreferenceMerge`：懒建行、六个 override map 的一层深合并、
    notification 的 channel / items category / im platform 逐层合并、顶层替换与显式 null、
    空 patch 刷新 `updated_at`、两个 store 串行与 6 个并发 `UpdatePreference` 不丢 key。
  - `TestWorkspaceUserSettingsStoreNilDBAndCanceledContext`：nil DB、context cancel、未 pin 空
    workspace。
- `workspace_invitation_store_test.go`（L3-33）
  - `TestWorkspaceInvitationStoreCreateAndFind`：默认 invite 字段（16 位 id、32 位 token、
    7 天过期）、显式字段、token / id 唯一冲突与角色校验、manager 权限、token 查询（全局 /
    pin 隔离）、admin 创建。
  - `TestWorkspaceInvitationStoreLinkLifecycle`：永不过期 / 带过期链接创建、live 列表排序与计数、
    过期与边界（`expires_at == now`）排除、跨 workspace / 单次邀请隔离、撤销链接（作用域 / 幂等 /
    `updated_at` 刷新）、pending 单次邀请列表排序与过滤、非 manager 权限、workspace 删除级联。
  - `TestWorkspaceInvitationStoreStatusTransitionsAndAccept`：`UpdateInvitationStatus` 合法状态 /
    非法状态 / 缺失 / 跨 workspace、`RevokeInvitation` 作用域与幂等、单次邀请首次接受与重复接受
    `ErrInvitationNotPending`、reusable 链接多次接受保持 pending、过期边界 `ErrInvitationExpired`
    （单次与链接、`expires_at == now`）、已撤销 / 已过期状态接受拒绝、pin 跨 workspace 不泄漏。
  - `TestWorkspaceInvitationStoreNilDBAndCanceledContext`：全部导出方法 nil DB、context cancel、
    未 pin 空 workspace、pin 冲突、`workspace_invitations_expiry_required` 真实 CHECK 23514。
- `workspace_lifecycle_test.go`（L3-C）
  - `TestWorkspaceInvitationStoreAcceptJoinsWorkspaceAndGuards`：邮箱大小写匹配 / 不匹配拒绝且
    邀请保持 pending、单次邀请接受创建 membership 与角色/时间、重复接受 `ErrInvitationNotPending`、
    reusable 链接复用已有活跃角色不变并幂等加入新成员、过期/撤销/未知 token 拒绝且无 membership、
    缺失 user 触发 FK 回滚、状态更新失败触发整个事务回滚（membership 不残留）。
  - `TestWorkspaceMemberStoreLeaveRemoveCrossDomainCleanupAndGuards`：self-remove / owner remove /
    owner leave / 非成员 leave / 跨 scope 拒绝、viewer 降级清任务、remove/leave 清 devices
    （仅 private/shared）、resource_permissions、project_members、workspace_team_members、
    tasks 并保留其他 workspace 与其他成员数据、幂等重复操作、强失败触发跨域清理与 membership
    全量回滚、所有权转移后旧 owner 可 leave 而新 owner 受保护。
  - `TestWorkspaceStoreDeletePendingAgentTransferGuard`：source/target pending transfer 阻塞删除、
    非 owner 删除影响 0 行、completed transfer 与 pending copy 不阻塞、删除后 workspace 消失。
- `errors_internal_test.go`：SQLSTATE / 约束名到 typed error 与哨兵的映射（无需 DB），及错误
  消息不包含驱动值 / SQL。
- `fixtures_test.go`：表清理（含 settings / invitations / audit / project / task / device /
  agent_history_jobs）、user seed（含带 email）、直接 workspace/member seed、固定 clock、
  membership/row 计数 helper。

运行门禁（真实 PG，串行）：

```bash
go test -p 1 -count=1 ./internal/domain/workspace/...
go vet ./internal/domain/workspace/...
golangci-lint run ./internal/domain/workspace/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

若并发压力下出现 `SQLSTATE 53200`（out of memory，测试库连接竞争常见），使用上面的
`go test -p 1 -count=1` 串行复跑确认。

## 6. 未覆盖 / 后续任务

- proto/ConnectRPC/tRPC/OpenAPI handler、鉴权中间件与 API 路由接线（不在 store 任务范围；
  L3-33 未新增 proto/RPC）。
- **邀请跨域编排缺口**：`AcceptInvitation` 已在事务内加入 membership，但 `workspace_audit_logs`
  （`member.joined` / `invitation.revoked` 等）、发送/重发邀请邮件、通知与限流仍由 app/wiring 或
  后续任务实现。`listPendingInvitations` 的邀请人展示、链接接受次数统计
  （`countJoinsByInvitation` 依赖 audit log）同样未在 store 内实现。
- **UserSettings 缺口**：基线中的便捷写 helper（`setWorktreeModeDir`、
  `setHeteroPlanModeDir`、`setHeteroPermissionModeDir`、`initializeSidebar`）未单独暴露，调用方可
  通过 `UpdatePreference` 传入已合并的键值实现；settings 页面 / 读取缓存接线不在本层。
- **Team 缺口**：团队仍无 proto/API/路由；`workspace_team_members.role` 的权限语义尚未在
  其他域消费（schema 注释仍为预留列）；团队 / 成员操作未写审计日志。
- `workspace_audit_log` 模型、`searchAssignableMembers` 的 users + `messengerAccountLinks` 目录
  搜索、`listRemovedMembers` 的 users join + audit log 归因（audit 域依赖）未实现。
- `removeMember` / `leaveWorkspace` 的跨域设备 / 权限 grant / project member / task assignee
  清理及 workspace 删除的 pending agent-transfer 守卫已在 store 事务内实现；在线 gateway
  socket 反注册与其他领域审计/通知仍由后续 wiring 补齐。
- `WorkspaceStore` 的 `workspace.settings` 完整写操作（`updateSettings`、API-key/connector
  member policy、`downgradeToFree`、`setGracePeriod`）；本层已完整读映射 `settings` 并在创建时
  支持可选初始 JSON。
- ownership 转移后的跨域资源处理（订阅 / 支付 / 资源归属）不在 store 范围。

## 7. L3 workspace 域 E：Project / WorkingDirectory / Environment / Member（LOBE-759）

新增四个 PostgreSQL store，作用于冻结 schema 的 `projects`、`project_members`、
`project_working_directories`、`project_environments`（并只读校验其直接引用
`agents`/`devices`/`environments`/`environment_instances` 的 scope）。所有 store 构造后
不可变、按请求注入 actor 与 clock；`WorkspaceID` 非空选中 workspace scope（要求活跃
workspace 成员），为空/空白选中 personal scope（`workspace_id IS NULL AND user_id = actor`）。

### 7.1 导出 API

```go
// project_store.go
type ProjectStoreOptions struct { UserID string; WorkspaceID *string; Clock func() time.Time }
type ProjectRecord struct {
    ID string; Slug *string; Name string; Description, Avatar *string
    Status string; SortOrder *int32; UserID string; WorkspaceID *string
    Visibility string; CoordinatorAgentID *string; CompletedReviewID *string
    StartedAt, CompletedAt, ArchivedAt *time.Time
    AccessedAt, CreatedAt, UpdatedAt time.Time
    DeletedAt *time.Time; IsDeleted *bool; Identifier *string
}
type CreateProjectInput struct {
    ID string; Slug *string; Name string; Description, Avatar *string
    Identifier *string; Visibility string; CoordinatorAgentID *string
}
type ProjectUpdate struct {
    Name Optional[string]; Slug Optional[*string]; Description Optional[*string]
    Avatar Optional[*string]; Visibility Optional[string]
}
type ListProjectsOptions struct { Limit, Offset int32; Statuses []string }
type ProjectDeleteResult struct { Deleted bool; ProjectID string }

func NewProjectStore(db *sql.DB, opts ProjectStoreOptions) *ProjectStore
func (s *ProjectStore) CheckIdentifierAvailable(ctx, identifier, excludeProjectID string) (bool, error)
func (s *ProjectStore) Create(ctx, input CreateProjectInput) (*ProjectRecord, error)
func (s *ProjectStore) FindByReference(ctx, reference string) (*ProjectRecord, error)
func (s *ProjectStore) List(ctx, options ListProjectsOptions) ([]ProjectRecord, error)
func (s *ProjectStore) Update(ctx, id string, patch ProjectUpdate) (*ProjectRecord, error)
func (s *ProjectStore) UpdateStatus(ctx, id, status string) (*ProjectRecord, error)
func (s *ProjectStore) Delete(ctx, id string) (ProjectDeleteResult, error)

// project_member_store.go
type ProjectMemberStoreOptions struct { UserID string; WorkspaceID *string; Clock func() time.Time }
type ProjectMemberRecord struct {
    ID, ProjectID, WorkspaceID, UserID string; AddedByUserID *string
    Role string; AccessedAt, CreatedAt, UpdatedAt time.Time
}
type AddProjectMemberInput struct { ID, ProjectID, UserID, Role string }
func NewProjectMemberStore(db *sql.DB, opts ProjectMemberStoreOptions) *ProjectMemberStore
func (s *ProjectMemberStore) GetActive(ctx, projectID, userID string) (*ProjectMemberRecord, error)
func (s *ProjectMemberStore) List(ctx, projectID string) ([]ProjectMemberRecord, error)
func (s *ProjectMemberStore) Add(ctx, input AddProjectMemberInput) (*ProjectMemberRecord, error)
func (s *ProjectMemberStore) UpdateRole(ctx, projectID, userID, role string) (*ProjectMemberRecord, error)
func (s *ProjectMemberStore) Remove(ctx, projectID, userID string) (bool, error)

// project_working_directory_store.go
type ProjectWorkingDirectoryStoreOptions struct { UserID string; WorkspaceID *string; Clock func() time.Time }
type ProjectWorkingDirectoryRecord struct {
    ID, ProjectID string; DeviceID *string; WorkspaceID, AddedByUserID *string
    Path, Name, Permission string; IsPrimary bool; SortOrder int32
    AccessedAt, CreatedAt, UpdatedAt time.Time
}
type CreateProjectWorkingDirectoryInput struct {
    ID, ProjectID string; DeviceID *string; Path, Name, Permission string
    IsPrimary bool; SortOrder int32
}
type ProjectWorkingDirectoryUpdate struct {
    DeviceID Optional[*string]; Path, Name, Permission Optional[string]
    IsPrimary Optional[bool]; SortOrder Optional[int32]
}
func NewProjectWorkingDirectoryStore(...) *ProjectWorkingDirectoryStore
func (s *ProjectWorkingDirectoryStore) List(ctx, projectID string) ([]ProjectWorkingDirectoryRecord, error)
func (s *ProjectWorkingDirectoryStore) Get(ctx, projectID, directoryID string) (*ProjectWorkingDirectoryRecord, error)
func (s *ProjectWorkingDirectoryStore) Create(ctx, input CreateProjectWorkingDirectoryInput) (*ProjectWorkingDirectoryRecord, error)
func (s *ProjectWorkingDirectoryStore) Update(ctx, projectID, directoryID string, patch ProjectWorkingDirectoryUpdate) (*ProjectWorkingDirectoryRecord, error)
func (s *ProjectWorkingDirectoryStore) Delete(ctx, projectID, directoryID string) (bool, error)

// project_environment_store.go
type ProjectEnvironmentStoreOptions struct { UserID string; WorkspaceID *string; Clock func() time.Time }
type ProjectEnvironmentRecord struct {
    ID, ProjectID, EnvironmentID string; WorkspaceID, AddedByUserID *string
    DefaultInstanceID *string; Enabled, IsDefault bool; SortOrder int32
    AccessedAt, CreatedAt, UpdatedAt time.Time
}
type AddProjectEnvironmentInput struct {
    ID, ProjectID, EnvironmentID string; DefaultInstanceID *string
    Enabled, IsDefault *bool; SortOrder *int32
}
type UpdateProjectEnvironmentInput struct {
    DefaultInstanceID Optional[*string]; Enabled, IsDefault Optional[bool]; SortOrder Optional[int32]
}
func NewProjectEnvironmentStore(...) *ProjectEnvironmentStore
func (s *ProjectEnvironmentStore) List(ctx, projectID string) ([]ProjectEnvironmentRecord, error)
func (s *ProjectEnvironmentStore) Get(ctx, projectID, linkID string) (*ProjectEnvironmentRecord, error)
func (s *ProjectEnvironmentStore) Add(ctx, input AddProjectEnvironmentInput) (*ProjectEnvironmentRecord, error)
func (s *ProjectEnvironmentStore) Update(ctx, projectID, linkID string, patch UpdateProjectEnvironmentInput) (*ProjectEnvironmentRecord, error)
func (s *ProjectEnvironmentStore) Remove(ctx, projectID, linkID string) (bool, error)
```

### 7.2 行为与基线映射

- **Scope / 权限前移**：`ProjectStore` 读取要求 workspace 活跃成员或 personal owner；写
  操作额外要求归一化 workspace 角色非 viewer（`core.CanEditProjects`），与
  `projectWriteProcedure` 的 `agent:update` 门禁对齐。`private` 项目仅创作者可读；其他成员
  的 private 项目在 `Find/List/Update/...` 中按不存在处理（不泄露存在性）。跨 workspace /
  personal 与 workspace 互不可见。更新 `visibility` 仅创作者允许（基线 router 检查）。
- **创建**：空 ID 生成 `prj_` + 12 位 `kernel.NewNanoID`；缺省 slug 生成 12 位小写
  NanoID；identifier trim + 大写，空转 NULL；visibility 缺省 `public`；status 缺省
  `backlog`；`coordinator_agent_id` 可选但需 visibility/workspace scope 内可见的活跃 agent
  （否则 `ErrReferenceViolation`）。不自动创建 agent/频道/环境。
- **查找 / 列表**：`FindByReference` 支持精确 id、slug、大小写不敏感 identifier，优先级
  id > slug > identifier；`List` 默认 limit 50、最大 100，按 `updated_at DESC, id ASC`，
  可按已知状态过滤；读取排除 `deleted_at IS NOT NULL` 或 `is_deleted IS TRUE`（`IS NOT TRUE`
  语义允许 NULL 活跃行）。
- **状态**：`UpdateStatus` 只接受直接状态集；`reviewing` 拒绝全部直接更新；`completed`
  只能转 `archived`；有 `completed_review_id` 的归档项目只能维持/转 `archived`；进入
  `active` 时 `started_at = COALESCE(started_at, clock)`，进入 `archived` 写 `archived_at`，
  非归档清空 `archived_at`。
- **删除与级联**：硬删 `projects`，FK 级联清理 `project_members`/
  `project_working_directories`/`project_environments` 等；删除前处理项目自有环境
  （`environments.project_id` 为 RESTRICT）：无 `environment_instances` 时先删其
  `project_environments` 与 `environments` 行，有实例时改名 `<name> (<id 前 8 位>)` 并置
  `project_id = NULL` 释放为 standalone。环境释放匹配 `utils/projectEnvironmentCleanup.ts`。
- **项目成员覆盖**：仅 workspace 项目支持；写入要求项目创作者或活跃 workspace
  owner/admin；目标必须是活跃 workspace 成员（锁定 `workspace_members` 行 `FOR SHARE`）。
  `(project_id, user_id)` upsert 只更新 role/updated_at，保留 id/workspace_id/
  added_by/created_at；`List`/`GetActive` join 活跃 `workspace_members`，离开成员不可见；
  角色仅 viewer/member/admin。`Remove` 硬删覆盖行。
- **工作目录**：读写要求项目可见/可编辑（viewer 拒绝）。`device_id` 非 NULL 时校验
  设备在项目 scope 可见（workspace 项目：同 workspace 且 `visibility='public'` 或 actor
  自有；personal 项目：`workspace_id IS NULL` 且 actor 自有）。空 ID 生成 UUID；唯一
  `(project_id, device_id, path)` 冲突映射 `ErrProjectWorkingDirectoryConflict`（NULL
  device 按 Postgres NULL distinct 允许重复）；设置 `is_primary=true` 会先同事务清除项目
  既有 primary；列表按 `sort_order ASC, created_at ASC, id ASC`。
- **项目环境链接**：读写要求项目可见/可编辑。`environment_id` 必须可见于项目 scope
  （workspace 同 workspace 且 public/own private；personal 同 owner；且 `environments.project_id`
  为 NULL 或等于当前项目），否则 `ErrReferenceViolation`；`default_instance_id` 必须属于
  该 environment（复合 FK 语义）；`is_default && !enabled` 在写入前拒绝（匹配 CHECK）。
  `Add` 对 `(project_id, environment_id)` upsert，保留 id/workspace_id/added_by/created_at；
  `is_default=true` 同事务清除旧默认；`Update` 支持清空 `default_instance_id`、状态校验
  与默认切换；`Remove` 只删链接，不删 `environments` 行。
- **错误哨兵**：新增 `ErrProjectIDConflict`、`ErrProjectSlugConflict`、
  `ErrProjectIdentifierConflict`、`ErrProjectMemberConflict`、`ErrProjectMemberIDConflict`、
  `ErrProjectWorkingDirectoryIDConflict`、`ErrProjectWorkingDirectoryConflict`、
  `ErrProjectWorkingDirectoryPrimaryConflict`、`ErrProjectEnvironmentIDConflict`、
  `ErrProjectEnvironmentConflict`、`ErrProjectEnvironmentDefaultConflict`、
  `ErrInvalidProjectStatus`、`ErrProjectStatusTransition`、
  `ErrProjectMemberRequiresWorkspace`；`conflictSentinels` 映射 projects/project_members/
  project_working_directories/project_environments 的唯一索引；CHECK/FK 继续经
  `ErrInvalidInput`/`ErrReferenceViolation` 映射，错误消息不含 SQL/绑定值。

### 7.3 真实 PG 测试

`project_store_test.go`、`project_member_store_test.go`、`project_directory_store_test.go`、
`project_environment_store_test.go` 使用同一临时库 harness（`lobe_native_workspace_store_*`，
测试后 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`），覆盖：
项目 CRUD/默认值与显式字段、scope 隔离（workspace/personal/跨 workspace/private）、
列表分页与状态过滤、唯一冲突（id/slug/identifier/路径/链接 id）、更新清 NULL、状态
转移与 completed/reviewing 守卫、软删隐藏、删除级联及自有环境释放（无实例删除/有实例
释放）、项目成员 upsert/角色/离开成员隐藏/权限与级联、工作目录设备 scope/primary 切换/
唯一冲突/清设备、环境链接可见性 scope/default 切换/default_instance 校验/upsert 保留字段/
删除保留环境行、以及全部导出方法 nil DB 与 context cancel 传播。

### 7.4 与基线的差异 / 缺口

- **未自动创建环境 / agent / 团队 / 频道**：`CreateProject` 只写 `projects` 行（可绑定
  已存在可见 `coordinator_agent_id`），不创建主 agent、默认频道、项目自有环境或
  `project_agents` 关联；对应仓库能力见后续任务。
- **store 对格式较宽松**：项目 slug 格式、identifier API 正则、保留 ID 正则由 API 层
  校验；store 仅强制非空/长度（identifier 3–6、name/slug varchar）与 schema 约束，便于
  历史数据与直接 store 调用，对齐既有 workspace store 风格。
- **项目自有环境清理有副作用**：`Delete` 在项目事务内按基线清理策略删除或释放
  `environments`（无实例删除；有实例改名 standalone），但不清理 `environment_instances`
  本身（保留实例行指向释放后的环境，符合 baseline release 语义）。
- **目录路径归一化/仓库流程**：不实现 `nodePath.normalize`/绝对路径平台校验、设备
  gateway `statPath`、topics 绑定/迁移/`ProjectDirectoryRepository.bind/remove/relocate`、
  执行顺序等仓库编排；只提供目录 row CRUD 与 primary 切换。
- **关联表不在本层**：`project_agents`、`project_chat_groups`、`project_knowledge_bases`、
  `project_works`、`project_sites`、`project_completion_reviews` 及 task/goal/dashboard/
  acceptance/scm/linear 未实现；`ProjectMemberModel.listWithDepartures` 未开 store 方法（`List`
  仅活跃成员覆盖，离开成员行不可见）。
- **软删/回收站**：项目读取过滤软删标记；`Delete` 为硬删，不写 trash stamp，
  trash/restore/purge 归 LOBE-764/TrashService。`is_deleted=true` 单独存在时同样隐藏；
  删除前不处理 `projects.status` 的 pending agent-transfer 等 workspace 级守卫（项目无该列）。
- **并发/触发器**：`project_working_directories` / `project_environments` 的 primary/default
  切换在事务内先清后写，不依赖数据库唯一冲突控制并发；并发写入同一项目仍由行锁
  `projects FOR UPDATE` 串行化。
## 8. Task / TaskLabel / 关联表持久化（LOBE-760）

新增三组 store，均使用冻结 schema，无新表/迁移：

- `store/task_store.go`（`TaskStore`）：`public.tasks` 的 `Create`、`FindByID`、
  `FindByReference`（`task_` 前缀按 id，其余按大写 identifier）、`List`、`Update`、
  `Delete`、`Archive`、`Restore`、`AuthorizeScope`、`AuthorizeProject`。`List` 支持
  status / priority / project / parent（含 roots）/ assignee / creator / visibility /
  includeArchived / automated / search / created/updated 区间过滤、`createdAt` 或
  `updatedAt` 倒序 + `seq` 倒序 tie-break、offset/limit 分页与 total；默认 limit 50，上限
  100。`Create` 在 scope 内取 `max(seq)+1`，identifier 前缀取 project.identifier 或 `T`，
  唯一冲突最多重试 5 次。`Update` 使用 `Optional[...]` 三态 patch，在 status 进入
  running/terminal 且未显式给时间戳时补 `started_at`/`completed_at`。`Archive` 在同一事务
  中锁 task 并执行 `isTaskArchiveBlocked` 守卫，`Restore` 清空 `archived_at`。删除由
  schema FK 级联清理关联并置空子 task 的 `parent_task_id`。
- `store/task_label_store.go`（`TaskLabelStore`）：`task_labels` 注册表 CRUD、`List`
  （含可见、未归档 task 的 usage count）、task 的 `Attach` / `Detach` / `Set` /
  `GetTaskLabels`。名称同 scope 大小写不敏感唯一；group 不可嵌套、不可挂到 task；
  同 group 挂入新 label 会替换旧兄弟；`Set` 保留未变 link 的创建时间。`task_label_links`
  以 task owner 作为 `user_id`，随 task 级联。
- `store/task_dependency_store.go`：`ListDependencies`、`AddDependency`、
  `RemoveDependency` 与 external link `GetExternalLink`、`CreateExternalLink`、
  `UpdateExternalLink`、`DeleteExternalLink`。dependency 校验自依赖、重复、递归 CTE 环、
  跨 project；external link 校验绝对 http(s) URL、每 task 一条、scope 内 external id 唯一。
- `store/task_document_topic_store.go`：document `ListTaskDocuments` / `PinDocument` /
  `UnpinDocument`（校验 document 可见性、link 镜像 task visibility、幂等 pin）与 topic
  `ListTaskTopics` / `AddTopic` / `RemoveTopic`（校验 topic 可见性、自动 seq、幂等插入、
  维护 `tasks.total_topics`）。
- 作用域：workspace 模式 `workspace_id = ws` 且成员权限（读 active member，写非 viewer），
  personal 模式 `workspace_id IS NULL AND created_by_user_id/user_id = actor`；task 读按
  visibility 过滤 private；project 写校验 `projects` 可见 + `project_members` 非 viewer。
- 错误映射新增 sentinel（`store/errors.go`）：task/label/dependency/external-link/
  document/topic/project/archive 等；`conflictSentinels` 补齐 `tasks_*`、`task_labels_*`、
  `task_deps_unique_idx`、`task_external_links_*` 约束映射。
- 真实 PG 测试：`task_store_test.go`、`task_label_store_test.go`、
  `task_relation_store_test.go` 覆盖 CRUD/分页过滤、归档守卫与恢复、跨 workspace 隔离、
  viewer/editor 与 project viewer/member 守卫、label 唯一/分组替换、依赖环/重复/跨 project、
  外链唯一/URL、document/topic 作用域与幂等、删除级联。
- 未新增表、字段、迁移或后台任务；未实现回收站软删/恢复、task comments/activities/
  chat group/share、异步调度；服务已由 `internal/edge/assembly/runtime.go` 挂载。

## 9. Goal / GoalGraph / Share / Subscription / Trace 持久化（LOBE-766）

新增 `store/goal_scope.go`、`store/goal_records.go`、`store/goal_store.go`、
`store/goal_graph_store.go`、`store/goal_share_store.go`、
`store/goal_subscription_store.go`、`store/goal_trace_store.go`，统一经 `GoalStore`
暴露；基于冻结 schema 的 `public.goals`、`goal_nodes`、`goal_edges`、
`goal_node_decisions`、`goal_node_work_versions`、`goal_events`、`goal_shares`、
`goal_subscriptions`、`goal_traces`，未新增表或迁移。

- `GoalStore`（`goal_store.go`）：`Create` 同事务插入 goal、种子根 `problem` 节点
  （status active，title=goal title）与 node created 事件，生成 `goal_<12>` id；
  `FindByID` / `List`（只列有 graph node 的 goal；archived tab、status/agent/
  project/topic 过滤、offset 分页、finding/task 计数、pending decision 计数、
  sign-off 判定）；`Update` 三态 patch，title 变更同步改名根 problem 节点并追
  `updated` 事件；`UpdateStatus` 写 started_at/completed_at、追加 goal 事件、
  归档 goal 拒绝改状态（`ErrGoalArchived`）；`Delete` 硬删 + FK 级联；`Archive`
  仅允许 achieved/canceled 且保留首次 archived_at；`Restore` 清空 archived_at。
- `GoalStore`（`goal_graph_store.go`）：`GetGraph`（nodes/edges/decisions/newest
  200 events/work version links）；`CreateNode`（校验 kind/status/confidence，
  experiment 必须 answers question，支持 scope_id/question_id 同事务建 contains/
  answers 边）；`UpdateNode`（title/description/priority/confidence/status/
  task_id 绑定；resolved_at 规则、retired 终结、retire 时关闭关联 task 的
  acceptances、事件轨迹）；`DeleteNodes`（仅 draft 且未绑定 task，FK 级联边，
  unlinked 事件）；`CreateEdge`（写入口径排除 revises、自环、缺失节点、重复
  冲突与 `core.ValidateContainerEdge` 容器规则）；`DeleteEdges`（仅 draft 且
  creator/owner，unlinked 事件）；`AttachWorkVersion`（work 在 scope 内可见、
  唯一冲突、updated 事件）；`CreateDecision` / `ResolveDecision` /
  `CancelDecision`（唯一 node 决策、pending→resolved/canceled、节点状态联动、
  `briefs` 结算）；`ListEvents`（按 (created_at 毫秒, id) keyset 分页，
  entity_type/event_type 过滤）。
- `GoalStore`（`goal_share_store.go`）：`CreateShare`（22 位 CSPRNG base64url
  share token，`goal_shares_goal_id_unique` 单行；重复 create 按请求更新
  visibility，share owner 恒为 goal 创建者）；`GetShareByGoal` /
  `UpdateShareVisibility` / `DeleteShareByGoal`；`GetSharedGoal`（无 caller scope
  解析，join goals 且 `is_deleted IS NOT TRUE`，private 仅 owner，非 owner 读
  自增 `page_view_count`，以 share owner scope 读取图）。
- `GoalStore`（`goal_subscription_store.go`）：`ListSubscriptions`；
  `BindSubscription`（校验 goal manage、widget/version/metric 同 scope 与
  published_version/content_hash/`metadata.widgetContentHash`/binding.metric
  匹配、wake/freshness 策略、criterionKey 唯一；写 cursor baseline 含
  lastWakeAt/latest run）；`UpdateSubscription`（revision CAS，enabled 时重验
  source，重新启用重置 cursor，revision+1）。
- `GoalStore`（`goal_trace_store.go`）：`GetTrace` / `ListTraces`（join goals
  作用域，started_at DESC） / `UpsertTrace`（ON CONFLICT goal_id 全字段更新，
  created_at 保留），JSONB 桶映射。

权限与错误：workspace 读需 active member（含 viewer），`goals` 按 visibility
（public 或 creator 私有）与 `is_deleted IS NOT TRUE` 过滤；写需 non-viewer
editor，Update/Status/Delete/Archive/Restore/Share/UpdateSubscription/Trace
再要求 creator 或 workspace owner（`requireGoalManageable`）；`Create` / `Update`
的 projectId 复用 task 的 project 可见性与 project viewer 守卫。新增 sentinel
覆盖 goal/node/edge/decision/work-version/share/subscription/trace 缺失、冲突、
归档、草稿删除、revision、source 等；`conflictSentinels` 映射新增唯一约束。

真实 PG 测试：`goal_fixtures_test.go`、`goal_store_test.go`、
`goal_graph_store_test.go`、`goal_share_subscription_trace_store_test.go`，使用
临时库 `lobe_native_workspace_store_*`，覆盖 CRUD/分页过滤/roll-up、跨 scope 与
viewer/member/owner/project 权限、节点/边/容器规则、决策/briefs、work version
可见性、事件 keyset、草稿删改、分享/公开读取/计数、订阅 source/策略/冲突/
revision、trace upsert/list 与删除级联。
## 10. Work / WorkVersion / ProjectWork / ProjectKnowledgeBase（LOBE-767）

新增三组 store 与共享 scope，均使用冻结 schema，无新表/迁移：

- `store/work_records.go`：`works`、`work_versions`、`project_works`、
  `project_knowledge_bases` 列清单与扫描器；nullable 列用指针，JSONB（metadata /
  cumulative_usage）解码为 `map[string]any`，`cumulative_cost` 以 decimal string
  （`numeric(20,6)::text`）保留精度。
- `store/work_scope.go`：`workScope`（workspace/personal）与成员权限（读 active member，
  写非 viewer）；`ownershipSQL`（workspace：`workspace_id = ws AND (visibility <> 'private'
  OR user_id = actor)`；personal：`workspace_id IS NULL AND user_id = actor`，live 叠加
  `is_deleted IS NOT TRUE AND deleted_at IS NULL`）；`projectAccess`（project 可见性含
  public/创建者/活跃 `project_members`，写入拒绝 project viewer）与
  `knowledgeBaseAccess`（scope + visibility + 非 dedicated type `agent`/`project`）；
  keyset cursor（`updated_at|id`）、LIKE 转义、UUID 校验与 work sentinel 错误映射。
- `store/work_store.go`（`WorkStore`）：`Create`、`FindByID`、`List`（type/resource_type/
  visibility/status/origin_topic_id/origin_agent_id/search 过滤；`updated_at DESC, id DESC`
  keyset 分页，默认 30、上限 100）、`Update`（`Optional[...]` 三态，metadata 可清空）、
  `UpdateStatus`、`SoftDelete`（写 `is_deleted=true` + `deleted_at`）、`Restore`（清空
  回收站标记）、`Purge`（硬删，FK 级联 versions/project_works）；版本方法 `CreateVersion`
  （Work 行锁内分配 `max(version)+1`、`tool_call_id` 幂等去重、更新 current 投影、唯一冲突
  重试 5 次）、`FindVersion`（version id 或版本号）、`ListVersions`（version DESC + total）、
  `PublishVersion`（切换 `current_version_id` 与卡片投影，可选覆盖 status，不改写版本行）、
  `DeleteVersion`（当前版本拒绝 `ErrWorkVersionCurrent`）。
- `store/project_work_store.go`（`ProjectWorkStore`）：`List`（join `works` 叠加 work scope/
  visibility/live，`sort_order, created_at, id` + total/offset）、`Add`（需 project 可写且
  work 可见，`ON CONFLICT (project_id, work_id)` 仅更新 `sort_order`/`updated_at`）、
  `Update`（patch `sort_order`）、`Remove`（只解绑，不删 Work）。
- `store/project_knowledge_base_store.go`（`ProjectKnowledgeBaseStore`）：`List`（join
  `knowledge_bases`，过滤 dedicated/trashed/跨 scope KB，`sort_order, created_at, id`）、
  `Add`（KB 需在 scope 可见；共享 public workspace project 只接受 public KB，否则
  `ErrWorkSharedResource`；upsert 只更新 `enabled`/`sort_order`/`updated_at`）、`Update`、
  `Remove`。
- 新增 sentinel（`store/errors.go`）：`ErrWorkNotFound`、`ErrWorkIDConflict`、
  `ErrWorkResourceConflict`、`ErrWorkVersionNotFound`、`ErrWorkVersionConflict`、
  `ErrWorkVersionCurrent`、`ErrWorkProjectNotFound`、`ErrWorkKnowledgeBaseNotFound`、
  `ErrWorkSharedResource`、`ErrProjectWorkNotFound`、`ErrProjectWorkConflict`、
  `ErrProjectKnowledgeBaseNotFound`、`ErrProjectKnowledgeBaseConflict`；
  `conflictSentinels` 补齐 `works_*`、`work_versions_*`、`project_works_*`、
  `project_knowledge_bases_*` 唯一约束。
- 真实 PG 测试：`work_store_test.go`、`work_version_store_test.go`、
  `project_work_store_test.go`、`project_knowledge_base_store_test.go`（共享 `work_fixtures_test.go`）
  覆盖 Work CRUD/默认值/唯一冲突/FK/scope/private/列表过滤与 keyset 分页/三态更新/软删恢复
  彻底删除；版本 CRUD/幂等去重/唯一冲突/发布切换/当前版本删除守卫/历史分页/级联；项目 Work
  关联 upsert/排序/解绑/权限/冲突/跨 scope/级联；项目知识库关联默认/upsert/共享项目可见性/
  dedicated/trashed/跨 scope/权限/冲突/删除保留 KB 行/级联；nil DB 与 context cancel。
- 缺口：未实现基线中的 Work 类型注册表/opt-in 读门禁（`includeFileWorks` 等）、资源实时
  存在性过滤（`resourceLiveFilter`）、provider tool-result 归一化与 registration 编排、
  canvas/artboard 发布副作用、goal/delivery 引用守卫、trash 回收站登记/恢复期、审计与
  edge/cmd 装配状态已由后续 LOBE-763/771 补齐挂载；`PublishVersion` 只切换本地 current 投影，不触发远端发布。持久化层不
  截断 description/content（保留完整快照，preview 截断留给展示层）。

## 11. Project Completion Review / Site / Agent / ChatGroup 持久化（LOBE-774）

新增 `store/project_ops_scope.go`、`store/project_completion_review_store.go`、
`store/project_site_store.go`、`store/project_agent_store.go`、
`store/project_chat_group_store.go`、`store/project_binding_helpers.go`；均使用冻结
schema，无新表/迁移：

- `projectOpsScope`（`project_ops_scope.go`）：在 `projectScope` 之上解析有效项目角色：
  已加载可见项目（workspace/personal、private 仅创建者）后，活跃 workspace 成员角色
  （owner/admin 归一为 admin）可被活跃 `project_members.role` 覆盖（对齐
  `resolveProjectReviewRole`）。提供项目读/写/绑定管理三级守卫、可见 agent/chat group
  查询（排除 deleted/软删与 scope 外），以及 acceptance 同 scope/项目可见性校验；
  `mapProjectOpsError` 保留已知 sentinel 与 context 传播。
- `ProjectCompletionReviewStore`（`project_completion_review_store.go`）：
  `RequestCompletion`（active/paused → reviewing，锁项目行）；`Accept`/`Reject`
  （仅 reviewing；项目行锁内取 `max(round)+1`；insert review 与更新项目状态/`completed_at`/
  `completed_review_id` 同事务；reject 必须非空 comment 并回 active）；`Reopen`
  （completed/archived 且存在 `completed_review_id` → active 并清空 completion 标记）；
  `Get`（按 uuid 或 round，id 优先）；`List`（round DESC/created_at DESC/id，decision/
  reviewer 过滤 + offset 分页 + total；默认 50、上限 100）。
- `ProjectSiteStore`（`project_site_store.go`）：`Create`（空 id 生成
  `psite_<12>`；name trim 1..255；origins 1..20/每条 ≤512，经 `core.NormalizeSiteOrigins`
  归一化与去重；`acceptance_id` 校验同 scope/未绑定或同项目）、`List`（name ILIKE 搜索、
  acceptance 过滤、`created_at, id` 排序 + offset 分页 + total）、`Get`/`Update`
  （nullable `acceptance_id` 三态，origin 重算、缺失 `ErrProjectSiteNotFound`）、`Touch`
  （`last_seen_at IS NULL OR < now-1h` 时更新，返回 site 与 changed，不改 `updated_at`）、
  `Delete`（删除站点同事务仅删除 `subject_type='site' AND subject_id=site.id` 的自有
  acceptance，FK 清理 `acceptance_reviews`）。PostgreSQL `text[]` 读取统一经
  `array_to_json(origins)::text` 解码，写入以 `[]string` 参数绑定 `::text[]`。
- `ProjectAgentStore`（`project_agent_store.go`）：`List`（join 可见 live agent；enabled/
  role（空字符串匹配 NULL）/search（role/responsibility/title/name）过滤；coordinator
  优先 + `sort_order, created_at, id`；offset 分页 + total）、`Get`（隐藏不可见 agent）、
  `Add`（需项目绑定管理权限；可见 agent；public project 仅 public agent；coordinator
  拒绝；`(project_id, agent_id)` upsert 保留 id/added_by/workspace/accessed_at/created_at；
  显式 id 冲突 `ErrProjectAgentConflict`）、`Update`（三态 enabled/role/responsibility/
  sort_order，coordinator 拒绝）、`Remove`（保留 agent 行；缺失返回 false）。
- `ProjectChatGroupStore`（`project_chat_group_store.go`）：与 ProjectAgentStore 同构，
  校验可见 live `chat_groups`（workspace：同 workspace 且 public/own private；personal：
  workspace NULL 且本人）、public workspace project 仅接受 public chat group、无
  coordinator 特例；upsert 保留原绑定身份字段；`chat_groups` / `projects` 删除由 FK 级联。
- 错误与约束：新增 `ErrProjectNotFound`、completion review 缺失/冲突/状态/请求/重开、
  site 缺失/冲突、agent 缺失/冲突/coordinator/agent 缺失/共享资源、chat group 缺失/
  冲突/group 缺失/共享资源等 sentinel；`conflictSentinels` 补充
  `project_completion_reviews_*`、`project_sites_pkey`、`project_agents_*`、
  `project_chat_groups_*`。
- 真实 PG 测试：`project_completion_review_store_test.go`、
  `project_site_store_test.go`、`project_agent_store_test.go`、
  `project_chat_group_store_test.go`、`project_ops_store_errors_test.go`
  （共享 `project_ops_fixtures_test.go`），覆盖生命周期/round/状态守卫、列表过滤分页、
  site origin 归一化与元数据/acceptance 链接/touch 节流、agent/chat group 可见性/
  upsert/coordinator/共享项目/角色/冲突/级联、跨 workspace/personal、nil DB 与 context
  cancel。
- 缺口：不自动创建 acceptance/verify run 或站点部署；不执行自动评审/发布工作流；不写
  audit log；不改既有 Project/Task/Goal/Work RPC；服务已由 `internal/edge/assembly/runtime.go` 挂载。

## 12. WorkspaceAuditLog 追加只读持久化（LOBE-781）

新增 `store/audit_log_store.go`、`store/audit_log_metadata.go`、
`store/audit_log_errors.go` 与 `store/audit_log_store_test.go`：

- `AuditLogStore`：per-request 绑定 `UserID` / `WorkspaceID` / `Clock`。
  - `Append(ctx, AuditLogAppendInput) (*AuditLogRecord, error)`：向
    `public.workspace_audit_logs` 追加一行；空 id 用 `kernel.NewNanoID(16)`；action 必填；
    workspace 与 actor 只取 store 绑定值；metadata 经清洗后以 JSONB 写入；返回数据库行。
  - `AppendAuditLog(ctx, workspace.AuditLogAppend) (string, error)`：实现
    `internal/domain/workspace/ports.go` 的跨域 `AuditLogWriter` 端口，供未来域内调用。
  - `Get(ctx, id)`：owner/admin 读取；缺失或属于其他 workspace 均返回 `(nil, nil)`，
    API 映射 `NotFound`。
  - `List(ctx, AuditLogFilter)`：owner/admin 读取；SQL 参数化过滤 `action`、
    `resource_type`、`resource_id`、`user_ids`、`start_time`/`end_time`、`q`；按
    `created_at DESC, id DESC` 排序；cursor 为 base64url `(RFC3339Nano, id)` keyset；
    `limit=0` 默认 50，负数/>200 为 `ErrInvalidInput`；多取一行判断 `next_cursor`。
  - 无 Update/Delete 方法；`ErrWorkspaceScopeRequired`、`ErrAuditLogConflict` 新增；
    `workspace_audit_logs_pkey` 冲突映射 `ErrConflict + ErrAuditLogConflict`。
- Metadata 安全：`encodeSanitizedAuditMetadata` 先 JSON round-trip 拒绝 cycle/不支持类型，
  限 64 KiB、深度 16、节点 4096；递归剔除大小写/分隔符归一后命中
  token/secret/password/passwd/authorization/cookie/apiKey/privateKey/accessKey/bearer/
  credential/sessionId/sessionToken 的键。`decodeAuditLogMetadata` fail-closed，对历史/
  直接写入数据在读取时再次清洗，非法/超限 JSON 回退空对象。
- 数据库级不可变：新增 Goose
  `db/migrations/00021_workspace_audit_append_only.sql`，在冻结表上安装
  `BEFORE UPDATE OR DELETE` 触发器。直接 UPDATE/DELETE 抛 SQLSTATE 55000；当父
  `workspaces` 行已由基线 FK 的 `ON DELETE CASCADE` 删除时允许级联删除，保留既有
  workspace 硬删语义。
- 基线映射：`packages/database/src/models/workspaceAuditLog.ts` 的 `create`/`list`、
  `packages/database/src/schemas/workspace.ts` 的 `workspaceAuditLogs`（id/workspace_id/
  user_id/action/resource_type/resource_id/metadata/ip_address/created_at）。
- 与基线差异：新增 `Get`、单维度精确过滤与组合过滤、稳定复合 keyset cursor、metadata
  写入及读取双重清洗、owner/admin 门禁和 DB 级 append-only 触发器；列表关键字仍匹配
  action/resourceType/resourceId/ipAddress（不搜索 metadata）。未暴露创建 RPC，不实现
  `countJoinsByInvitation` 聚合 helper，也未将各域自动审计埋点接入本 writer。
- 真实 PG 测试：`audit_log_store_test.go` 覆盖追加字段/默认 id/DDL 列顺序、metadata
  写入后与历史行读取时清洗、所有过滤维度及组合/空结果、三页 keyset/默认 limit/越界
  与非法 cursor、owner/admin 可读与 member/viewer/非成员拒绝、跨 workspace 隔离、
  重复 id/非法 action/cycle/缺失 scope/nil DB，以及反射无 update/delete 方法、直接
  UPDATE/DELETE 以 55000 被拒且内容不变、workspace 删除级联日志。
- 缺口：不接入全库各域自动审计埋点；不实现导出、归档、保留清理 worker、外部 SIEM、
  合规报表；服务已由 `internal/edge/assembly/runtime.go` 挂载。

## 13. TaskComment / TaskActivity 持久化（LOBE-789）

新增 `store/task_comment_store.go`、`store/task_activity_store.go` 与共享
`store/task_collab_scope.go`，均使用冻结 schema，无新表/迁移：

- `TaskCommentStore`（`NewTaskCommentStore(db, TaskStoreOptions)`）：`CreateComment`、
  `FindComment`、`ListComments`、`UpdateComment`、`DeleteComment`。
  - Create 在事务内锁父 task、校验 project 写权限、可选 `author_agent_id` 可用性、
    `topic_id` 可见性与 `brief_id` 归属，写入 `user_id`=actor、`author_user_id`（未指定
    agent 时）、`workspace_id` 与父 task 的 `visibility`；空 id 生成 `cmt_<12>`。
  - Find/List 要求父 task 可见并校验 project 读权限；child 读谓词镜像 baseline
    `commentsOwnership`（workspace：`workspace_id = ws AND (visibility='public' OR
    user_id=actor)`，task 创建者额外可见本 task 全部评论；personal：`workspace_id IS NULL
    AND user_id=actor`）。List 按 `created_at ASC, id ASC`、offset/limit（默认 50、上限
    200）返回 total。
  - Update/Delete 在事务内锁 task 与评论行；仅评论 `user_id` 本人或 workspace
    owner/admin（`core.IsManagerRole`）可修改/删除；Update 替换 `content` 与
    `editor_data`（nil 清 NULL）、刷新 `updated_at`；Delete 为硬删（冻结表无软删列）。
- `TaskActivityStore`（`NewTaskActivityStore(db, TaskStoreOptions)`）：只暴露
  `AppendActivity`、`FindActivity`、`ListActivities`，无 update/delete。Append 锁父 task、
  校验 project 写权限、actor 归属（`actor_user_id` 只能为认证用户或默认之，与
  `actor_agent_id` 互斥且校验 agent 可用性）、生成 uuid、镜像 task visibility。
  Find/List 要求父 task + project 可见，child 读谓词镜像 baseline
  `activitiesOwnership`；List 支持 types/user_id/actor_user_id/actor_agent_id/
  created_after(含)/created_before(不含) 组合过滤，按 `created_at ASC, id ASC` + offset
  分页返回 total。
- 共享守卫（`task_collab_scope.go`）：`requireTaskForCollab` 复用 `TaskStore` 的 scope、
  task 可见性与 `projectAccess`；`taskChildReadScopeSQL` 统一计算子行可见性；
  `requireAgentUsable`（同 workspace public 或本人 / personal 本人，`is_deleted IS NOT
  TRUE`）与 brief 归属校验。
- 错误：新增 `ErrTaskCommentNotFound`、`ErrTaskCommentConflict`、
  `ErrTaskActivityNotFound`、`ErrTaskActivityConflict`、`ErrTaskAgentNotFound`、
  `ErrTaskBriefNotFound`；`conflictSentinels` 补充 `task_comments_pkey` /
  `task_activities_pkey`；`isKnownStoreError` 纳入全部新 sentinel。
- 真实 PG 测试：`task_comment_store_test.go`、`task_activity_store_test.go` 覆盖
  评论 CRUD/硬删/分页/权限/归属/agent-topic-brief 校验/private/project viewer/visibility
  demotion/跨 workspace/personal/task+workspace 级联/nil DB/context cancel；activity
  追加/默认与显式 actor/agent 校验/查询/组合过滤/分页/跨 scope/personal/级联/不可篡改
  （反射无 update/delete 方法）。
- 缺口：未实现评论通知/邮件、@mention 提醒、附件上传、实时协作；未修改按冻结 schema
  缺少软删列的 `task_comments` 删除语义；`task_activities` 的不可变仅靠 store/API 不暴露
  更新删除入口与基线 append-only 语义，未加数据库触发器（以保留 `ON DELETE SET NULL`
  外键动作）；`TaskStore.Update` 既有不向子表级联 visibility 的缺口保持原状。

## 14. Workspace 删除的 FTS outbox 级联（LOBE-819）

`WorkspaceStore.Delete` 在锁定 owner 与通过 pending agent-transfer guard 后，用
`ftsoutbox.CollectCascadeTx`（`WorkspaceIDs`）展开 workspace → agents / topics /
threads / message_groups → messages，随后在同一事务内删除 workspace 并入队
`topics:<id>` / `messages:<id>` 0。非 owner、未命中或存在 pending transfer 时不写
outbox。真实 PG `fts_outbox_test.go` 覆盖 workspace 内 topic、可搜索 message 与 tool
message 的删除级联入队。

## 15. 深度语义与审计埋点（LOBE-826）

### 15.1 Task 深度语义

- **JSONB 深合并**（`task_deep_store.go` + `core/merge.go`）：`TaskStore.Update` 对
  `context`/`config` 不再整对象替换，而是调用 `core.DeepMergeJSON`：嵌套对象递归合并，
  数组整体替换，`null` 值删除对应键（JSON 传输 `undefined` 的语义）。未给出的字段保持
  原值；显式 `TaskNullableStruct` 无 value 时保持既有清空行为。
- **Assignee 守卫与 stale repos**：创建/更新校验 assignee agent（`requireAgentUsable`
  且 public task 不能指向 private agent）与 assignee user（workspace 下必须是活跃
  owner/admin/member，personal 下必须是本人；private task 只能指派给创建者）；不满足返回
  `ErrTaskAgentNotFound` / `ErrTaskAssigneeNotFound` / `ErrInvalidInput`。assignee agent
  变化且本次写入未显式声明 `config.execution` 时，按 `core.ClearTaskReposSelection`
  清除 `repos`/`workingDirectory`/`workingDirectoryConfig` 并保留 `boundDeviceId`。
- **子树可见性**：`TaskStore.UpdateSubtreeVisibility` 在事务内锁根任务与可见子树：
  - task、dependency、document 镜像 visibility；
  - 降级到 private 时清除非创建者 `assignee_user_id`，并级联 `task_topics` /
    `task_comments` / `task_activities`；升级到 public 不再回溯暴露 public 之前的行；
  - `take_ownership` 在降级时先校验整棵子树无隐藏 private 子树且无 running task
    （`ErrTaskTakeoverHiddenSubtasks` / `ErrTaskTakeoverRunning`），再把
    `created_by_user_id` 改为调用者、停止 automation（scheduled → backlog）、
    `automation_mode = NULL`，并同步 task Work 的 owner 与 visibility。
- **整树归档到项目**：`TaskStore.MoveTreeToProject` 仅接受无 project 的根任务；递归收集
  可见 scope 内整棵子树（visibility-blind）并拒绝已归档子任务、已归档根任务或指向子树
  外且 project 不一致的依赖（`ErrTaskTreeMoveInvalid`），整树在一个事务内写入
  `project_id`。
- **批量操作**：`BatchUpdateTasks` / `BatchArchiveTasks` / `BatchDeleteTasks` 支持
  1..500 个去重 id，逐任务返回 `updated`/`skipped` 结果和原因（`notFound`、`running`、
  `unchanged`、`invalid`、`permissionDenied`、`failed`）；assignee 在校验阶段整体失败，
  运行中任务禁止批量改 assignee。

### 15.2 Goal 深度读视图

- `GoalStore.Update` 的 `config` 使用 `core.MergeGoalConfig`：客户端顶层配置覆盖旧值，
  但 `planningCheckpoint`/`planningProtocol`/`supervisorState`/`managerState`/
  `understanding`/`quotaRetryWakeAt`/`rolloutState`/`sweepBackoff` 始终从当前行保留；
  当前存在 `rollout` 时保留其 `spec`，客户端只覆盖其它 rollout 设置。
- `GoalStore.List` 细化 rollup：在既有 finding/task/decision/sign-off 之上新增
  `total_run_cost` / `total_run_duration`，按 `goal_nodes(kind='task')` 递归
  `parent_task_id` 子树统计 `task_topics` + `topics`，与基线
  `GoalModel.graphTaskRunStats` 一致并受 task ownership 约束。
- `GetGraph` 的 `goal_node_work_versions` 行 hydrate 当前 Work/version 展示快照
  （`work_id`/`work_type`/`version`/`title`/`identifier`/`status`/`url`）。
- `GetSharedGoal` 对非 owner 返回脱敏图（`SharedGoalView.Redacted=true`）：清除 goal 的
  user/workspace/agent/project/config/成本/round/subject/deleted 字段，清除 node 的
  description/task/creator/confidence/resolved/accessed，清空 decisions/events/work
  version links；owner 读仍返回完整图（`Redacted=false`）。

### 15.3 Work 读门禁与引用守卫

- `WorkStore.List` 按 baseline `resolveAllowedWorkTypes` 做类型 opt-in：默认仅
  `document`/`external`/`task`；`include_file_works` 增加
  `canvas`/`file`/`collection`，`include_artboard_works` 增加 `artboard`，
  `include_live_report_works` 增加 `live_report`；`goal_report` 永不列出。
- 同一查询附加 baseline `resourceLiveFilter`：隐藏 backing resource 已消失/回收的
  task/document/file Work，以及不存在的 artboard/live_surface 引用。
- `WorkStore.Purge` 在事务内检查 `agent_delivery_works.work_id` 与
  `goal_node_work_versions → work_versions.work_id`；存在引用返回
  `ErrWorkReferenced`（API `FailedPrecondition`），解除引用后才允许硬删。

### 15.4 Project / WorkingDirectory / Member 深度能力

- `ProjectStore.Move`（before_id/after_id，二选一）在 scope advisory lock 下重排
  `projects.sort_order`，保留 `updated_at`；缺 anchor 或越权返回 `ErrProjectNotFound`。
- `ProjectStore.ListOverviews` 一次批量返回所有可见项目的 task 计数（排除 canceled）、
  最近 4 个任务（仅最新一条带 description summary）与可见 agent 数量/前 3 个成员
  （coordinator 优先）。
- `ProjectWorkingDirectoryStore` 新增 `Resolve`、`ListTopics`、`AssociateTopic`、
  `GetExecutionOrder`、`ReorderExecutionEnvironments`：topic 读写受 workspace
  visibility 与 agent 可见性约束；associate 拒绝 running、跨项目、已有不同目录绑定与
  来源路径/设备不一致；execution order 以 `project_working_directories.sort_order`
  加 `"sandbox"` 槽位，reorder 校验每个 runner 恰好出现一次并在事务内回写。
- `WorkspaceMemberStore.ListRemovedMembers`（owner/admin）连接 `users` profile 并读取
  `workspace_audit_logs` 的 `member.removed`/`member.left` 归因（忽略早于本次
  `deleted_at` 的旧周期审计）；`SearchAssignableMembers` 按活跃
  owner/admin/member（排除 viewer）与 nickname/name/username/email 搜索，返回
  SQL 侧 total 与排序后的有界结果。

### 15.5 错误与测试

- 新增 sentinel：`ErrTaskAssigneeNotFound`、`ErrTaskTreeMoveInvalid`、
  `ErrTaskTakeoverHiddenSubtasks`、`ErrTaskTakeoverRunning`、`ErrWorkReferenced`、
  `ErrProjectTaskMoveDisabled`；所有 `isKnown*Error` 与 Connect 映射同步补充，保持固定
  `Internal` 文案。
- 真实 PG 测试：`store/task_deep_store_test.go`、`store/goal_deep_store_test.go`、
  `store/work_gate_store_test.go`、`store/project_deep_store_test.go`。
