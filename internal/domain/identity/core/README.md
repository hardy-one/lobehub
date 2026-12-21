# identity/core — 资源权限判定核心（L3-1）

本目录实现 `identity` 域纯领域资源权限模型与统一 `PermissionEvaluator` 端口，**无 I/O、无 store/sqlc/HTTP/gRPC 依赖**。
所有基线事实均来自只读基线 `/home/hardy/Workspace/LobeHub/lobehub` @ `5270b46b30a`（v2.3.9）；行号即该 commit。

## 1. 导出 API 与文件

- `model.go`
  - 资源类型：`ResourceAgent` / `ResourceAgentGroup` / `ResourceDocument` / `ResourceKnowledgeBase`
  - 访问级别：`AccessView` / `AccessUse` / `AccessEdit`，辅助函数 `AccessLevelsFor`、`IsAccessLevelAllowed`、`DefaultAccessLevel`、`LegacyViewerAccessLevel`、`AccessLevelRank`
  - 可见性/上下文：`ResourceVisibility`（`""`=NULL、`public`、`private`、`owner`）、`CallerAgentVisibility`
  - 角色/成员：`WorkspaceRole`、`WorkspaceMembership`、`MembershipState`、`Actor`、`WorkspaceContext`
  - 资源/授权/分享：`ResourceMeta`（含 agent builtin 标记 `Slug`/`Virtual`）、`PublicShareState`、`PermissionRequest`
  - 请求动作：`ActionView` / `ActionUse` / `ActionEdit` / `ActionManage` / `ActionDelete` / `ActionTransfer` / `ActionChangeVisibility`
  - 输出：`PermissionDecision{Allowed, Reason, RequiredAccessLevel, EffectiveAccessLevel}` 与 `ReasonCode`
- `rbac.go`
  - 资源动作 → RBAC action code 映射 `RBACActionFor`，`ScopedPermissionCode(base, "all"|"owner")`
  - 四内置 workspace 角色权限矩阵 `WorkspaceRolePermissionCodes`（逐项照抄基线，不发明新角色/权限码）
  - 角色归一化 `NormalizeWorkspaceRole`（非 primary 的 `owner` 降为 admin）
  - 有效权限码解析 `ResolveWorkspacePermissionCodes`（角色矩阵 ∪ 活跃且未过期的全局 DB 授权）
- `evaluator.go`：`Evaluator` 纯函数实现；`NewEvaluator`；`EvaluatePermission`
- `ports.go`：核心端口 `PermissionEvaluator` 接口
- `../ports.go`（顶层 `identity` 包）：跨域唯一出口，re-export 端口/类型/常量/辅助函数与 `NewPermissionEvaluator`

`PermissionEvaluator` 不持有数据库、缓存、时钟；所有事实由 `PermissionRequest` 传入（`ResolveWorkspacePermissionCodes` 显式接收 `now`）。

## 2. 资源类型、访问级别与默认值

基线参考：`packages/database/src/schemas/resourcePermission.ts:13-19`（资源类型）、`:37`（级别枚举）、`:40-46`（按类型合法级别）、`:64-72`（默认值）、`:86-92`（legacy viewer 映射）、`:97-103`（合法性校验）。

| 资源类型 | 合法访问级别 | 默认 General access | legacy `viewer` 映射 | `view` 动作所需级别 |
| --- | --- | --- | --- | --- |
| `agent` | `view` / `use` / `edit` | `edit` | `use` | `view` |
| `agentGroup` | `view` / `use` / `edit` | `edit` | `use` | `view` |
| `document` | `view` / `edit` | `edit` | `view` | `view` |
| `knowledgeBase` | `use` / `edit`（无 `view`） | `edit` | `use` | **`edit`**（浏览内部文件列表是特权动作） |

级别次序 `edit(2) > use(1) > view(0)`：`apps/server/src/services/resourcePermission/index.ts:78-82`。

知识库倒置基线：`apps/server/src/services/resourcePermission/index.ts:194-208`，`apps/server/src/services/knowledgeBaseAccess/index.ts:37-50,61-145`（`view`=browse，`use`=可挂载检索；无 `view` 级别）。核心把 `knowledgeBase` 的 `view` 动作映射为要求 `edit` 级。

请求形式：`PermissionRequest.Action` 或 `PermissionRequest.RequestedAccessLevel` 二选一（同时设置或都不设置 → `deny_invalid_request`）。直接级别请求先校验该类型是否允许该级别（如 KB `view`、document `use` → `deny_invalid_access_level`），再映射到等价 action。`document` 的 `use` 动作被判为 `deny_unsupported_action`（该类型无 `use` 级别，基线调用方也不存在该组合）。

## 3. 角色与 permission code 语义

基线参考：
- 动作码：`packages/const/src/rbac.ts:8-16,36,59-63,86-90`
- scope 生成：`packages/const/src/rbac.ts:222-293`（`ALL`/`OWNER` → `:all`/`:owner`，实际匹配在 `apps/server/src/utils/rbac.ts:29-31`）
- 角色名与矩阵：`packages/const/src/rbac.ts:325-333,358-602`
- legacy 角色归一化：`packages/const/src/rbac.ts:622-652`
- 权限码展开：`packages/database/src/models/rbac.ts:62-128`（`workspace_id` 模式 = 内置矩阵 + `user_roles.workspace_id IS NULL` 全局 DB 角色；`roles.is_active`、`permissions.is_active`、`expires_at IS NULL OR expires_at > NOW()` 于 `:97-99`）
- 成员活跃校验：`apps/server/src/services/workspacePermission/index.ts:57-88`（`isNull(workspace_members.deletedAt)`，非成员返回 `[]`）；`packages/database/src/models/workspace.ts:20-41,68-73`；`packages/database/src/models/rbac.ts:164-185`（非 primary owner 视为 admin）
- 表字段：`packages/database/src/schemas/rbac.ts:32,59,104`；`packages/database/src/schemas/workspace.ts:36,67,76`

核心实现要点：
1. 四个内置角色：`workspace_owner` / `workspace_admin` / `workspace_member` / `workspace_viewer`，兼容成员表存储的 legacy 标签 `owner`/`admin`/`member`/`viewer`。
2. `owner` 绑定 `workspaces.primary_owner_id`：非 primary 却存 `owner` 的成员按 `admin` 展开（`NormalizeWorkspaceRole(..., false)`）。
3. 角色矩阵关键差异（均有测试断言）：
   - owner：全量 `:all`（含 agent/document/knowledgeBase/delete、billing、workspace delete）
   - admin：`agent:update:all`、`knowledge_base:update:all`，但 `agent:delete:owner`、`document:update:owner`、`knowledge_base:delete:owner`，无 billing/workspace delete
   - member：内容资源基本 `:owner`（`agent:update:owner`、`document:update:owner`、`knowledge_base:update:owner`），`ai_model:invoke:all`
   - viewer：仅 `:all` 读（无 update/delete/invoke）
4. `ResolveWorkspacePermissionCodes(rawRole, isPrimaryOwner, globalGrants, now)` 复刻基线并集与过滤：
   - 仅 `RoleActive && PermissionActive` 的全局授权计入
   - `ExpiresAt == nil` 永久有效；`ExpiresAt.After(now)` 有效；等于 `now` 视为过期（对齐 SQL `expires_at > NOW()`）
   - 去重；未知角色只保留活跃全局授权
5. 成员活跃由 evaluator 单独强制：`MembershipStateActive` 之外（`Removed` / `NonMember` / 空）直接拒绝，即使携带旧权限码或显式授权也不生效（`workspacePermission/index.ts:57-88` 把成员校验作为第一道门）。

## 4. 资源动作判定与优先级

基线主流程：`apps/server/src/services/resourcePermission/index.ts:214-347`。核心逐条对应：

### 4.1 全局前置（按顺序）

1. 校验资源类型、请求动作/级别、资源可见性；未知值 fail-closed。
2. **软删除**：`ResourceMeta.Deleted == true` → `deny_resource_deleted`（对 owner、角色、协作者、share token 全部生效）。基线 `getResourceMeta` 读取时带 `notTrashed(...)`（`resourcePermission/index.ts:110,123`；`softDelete.ts:20`），agent/file share 查询也连 `notTrashed`（`agentShare/index.ts:1013`；`fileShare.ts:141`）；基线 `canPerformResourceAction` 本身假设 meta 已过滤，核心把该状态显式化并覆盖 share token 路径（见 §9 第 9 条）。
3. **Public share token 分支**：`Share != nil && Share.Presented` 时独立走 §6 分享判定（与基线 share router 独立于 workspace 权限一致）。
4. **个人空间**：`ResourceMeta.WorkspaceID == ""`：
   - 已认证且 `Actor.UserID == Resource.OwnerID` → 允许（`allow_personal_owner`，覆盖 view/use/edit/manage/delete/transfer/changeVisibility）
   - 其他（含匿名）→ `deny_personal_scope_denied`
   - 个人空间忽略资源 `visibility` 与 `CallerAgentVisibility`（对齐 608 §11 个人空间仅 `workspace_id IS NULL AND user_id = $user`，以及 616/postgres `CallerAgentVisibility` 注释“Personal scopes ignore it”：`docs/development/native-backend-baseline-decisions.md:277`；`internal/platform/postgres/workspace.go:95-99`）

### 4.2 团队空间（按顺序）

1. `Workspace.WorkspaceID != Resource.WorkspaceID` → `deny_workspace_mismatch`（基线 `:237`）。
2. 匿名（`Actor.UserID == ""`）→ `deny_not_authenticated`。
3. 成员状态：`Removed` → `deny_workspace_member_removed`；非 active（含 `NonMember`/空）→ `deny_not_workspace_member`。
4. **Public-agent 收紧（608/616）**：`Workspace.CallerAgentVisibility == "public"` 时，仅 `VisibilityUnset`（SQL NULL）或 `VisibilityPublic` 可见；`private`/`owner` 一律 `deny_caller_agent_public_visibility`（即使 caller 是资源创建者）。基线：`packages/database/src/utils/workspace.ts:159-165`（608 更正为 `:162-164`），`docs/development/native-backend-baseline-decisions.md:279`，`internal/platform/postgres/workspace.go:197-200`。
5. **普通团队可见性**：`VisibilityUnset`/`VisibilityPublic` 可由活跃成员继续；`private`/`owner` 仅创建者可继续，其他成员（含 workspace admin/owner）→ `deny_visibility_restricted`。基线 `utils/workspace.ts:171-177`、608 `:278`、`resourcePermission/index.ts:239-241`（基线服务只判 `=== 'private'`，`owner` 语义来自 608/616 可见性统一规则）。未知 visibility → `deny_visibility_invalid`。
6. **RBAC 能力上限**：
   - 求 `base = RBACActionFor(type, action)`：
     - `view` → 资源 read 码（agent/agentGroup 共用 `agent:read`，document `document:read`，knowledgeBase `knowledge_base:read`）
     - `use` → `ai_model:invoke`
     - `delete` → 资源 delete 码
     - `edit` / `manage` / `transfer` / `changeVisibility` → 资源 update 码
     （基线 `resourcePermission/index.ts:60-76,184-192`）
   - 要求 `base:all` 或 `base:owner` 至少一个命中，否则 `deny_missing_rbac_capability`（`:243-257`）。**创建者也不能跳过该能力检查**（与基线一致：先 `hasCapability`，后 creator 短路）。
7. **动作特例**（在级别判定前，均需先通过第 6 步能力检查）：
   - `changeVisibility`：仅资源创建者 → `allow_owner`；否则 `deny_change_visibility_creator_only`（`:258`）
   - `transfer`：创建者 → `allow_owner`；否则仅 `workspace.primary_owner_id` 对应者（`IsPrimaryOwner`）→ `allow_primary_owner_transfer`；否则 `deny_transfer_forbidden`（`:263-268`；同角色 co-admin 不能接管他人资源）
   - `manage`：创建者 → `allow_owner`；否则非 private 且持有该 action 的 `:all` scope → `allow_workspace_all_scope`；否则 `deny_manage_requires_all_scope`（`:298`）。**`edit` 访问级别、协作者 edit 授权都不包含权限管理**；管理权限只能是资源创建者或 workspace `:all`（同时受能力上限约束）
   - `delete`：创建者 → `allow_owner`；否则非 private 且有 `:all` → `allow_workspace_all_scope`；否则 `deny_delete_requires_all_scope`（`:299`）
8. **级别动作 `view`/`use`/`edit`**：
   - 创建者短路 → `allow_owner`（`:301`）
   - **协作 builtin 隐含默认豁免**：`agent` 且 workspace 内 `virtual=true` 且 slug ∈ {`agent-builder`,`group-agent-builder`,`inbox`,`page-agent`} 且无显式 `GeneralAccess` 行 → 对 view/use/edit 允许（`allow_builtin_implicit_default`）；`manage`/`delete`/`transfer`/`changeVisibility` 不豁免。基线 `resourcePermission/index.ts:262-299,305`、`packages/builtin-agents/src/collaborative.ts:27-49`（内部自动化 builtin 不在集合内，且必须有 workspaceId + virtual=true）。
   - **资源管理员 `UPDATE:all` 旁路**：持有该资源类型 update 码的 `:all`（workspace owner / agent admin / KB admin）→ 直接允许 view/use/edit（`allow_workspace_all_scope`），不受 General access 限制；基线 `:308-323`（仅 `:all`，不含 owner scope；且不跳过能力上限、不放行 private 非创建者）。
   - **General access 级别**：显式 workspace-wide 行（`userId IS NULL`）优先于资源类型默认值；默认值见 §2。显式行若为该类型非法级别 → `deny_general_access_invalid`（fail-closed）。
   - 所需级别满足 `rank(effective) >= rank(required)` → 允许，reason 区分 `allow_general_access_explicit` / `allow_general_access_default`。
   - **显式协作者授权**：仅当 workspace-wide 级别未通过时检查；只能提升（`max`），不会降级。授权级别必须是该类型合法级别，否则 `deny_collaborator_grant_invalid`（基线在写入时校验：`router/lambda/resourcePermission.ts:132-137,335-341`；读路径信任行数据，核心 fail-closed）。满足要求级别 → `allow_collaborator_grant`（`EffectiveAccessLevel` 为 `max(workspace level, grant)`）。
   - 协作者授权**不能穿透** private/owner 可见性、RBAC 能力上限、workspace 边界（`resourcePermissions` schema 注释 `:113-122`；行为在 `resourcePermission/index.ts:239-257,334-346`）。
   - 否则 `deny_insufficient_access_level`。
9. `edit` 不是管理权限：见 §4.2-7 `manage`，只有资源创建者或 workspace `:all`。

### 4.3 级别优先级摘要（`view`/`use`/`edit`）

从强到弱：

1. 前置校验/软删除 → 2. share token（若 Presented）→ 3. 个人空间 owner → 4. 团队 workspace 匹配、认证、活跃成员 → 5. public-agent 收紧 → 6. 可见性 → 7. RBAC 能力上限 → 8. 创建者 → 9. builtin 隐含默认 → 10. 资源 `UPDATE:all` → 11. 显式 General access 或资源默认级别 → 12. 显式协作者授权（仅提升）→ 13. 拒绝。

## 5. 拒绝/允许 reason code

允许：`allow_owner`、`allow_personal_owner`、`allow_workspace_all_scope`、`allow_primary_owner_transfer`、`allow_builtin_implicit_default`、`allow_general_access_explicit`、`allow_general_access_default`、`allow_collaborator_grant`、`allow_share_link`、`allow_share_card`、`allow_share_owner`。

拒绝：`deny_invalid_request`、`deny_unsupported_resource_type`、`deny_unsupported_action`、`deny_invalid_access_level`、`deny_resource_deleted`、`deny_visibility_invalid`、`deny_workspace_mismatch`、`deny_not_authenticated`、`deny_not_workspace_member`、`deny_workspace_member_removed`、`deny_caller_agent_public_visibility`、`deny_visibility_restricted`、`deny_personal_scope_denied`、`deny_missing_rbac_capability`、`deny_change_visibility_creator_only`、`deny_transfer_forbidden`、`deny_manage_requires_all_scope`、`deny_delete_requires_all_scope`、`deny_general_access_invalid`、`deny_collaborator_grant_invalid`、`deny_insufficient_access_level`、`deny_share_not_supported`、`deny_share_token_invalid`、`deny_share_expired`、`deny_share_revoked`、`deny_share_visibility_invalid`、`deny_share_private`、`deny_share_card_grant_required`、`deny_share_anonymous_requires_auth`、`deny_share_scope_limited`、`deny_share_permission_invalid`。

## 6. Public share token 规则（独立分享入口）

基线 share 表与检查：
- Agent：`packages/database/src/schemas/agentShare.ts:187-214`（`visibility` = `private`/`link`/`card`），`:226-252`（`agent_share_grants`，`revoked_at`）
- Agent 准入：`packages/database/src/utils/agentShareAdmits.ts:11-22`（`link` 任何人；`card` 仅已登录且未撤销授权的访客；无访客仅 `link`）；`packages/database/src/models/agentShare/index.ts:1071-1084`（`assertShareAccess`：owner 可看；非 owner 仅 `link`，`card` 不走 link 页面）；`:967-1013`（`findByShareId` 连接 `notTrashed(agents.isDeleted)`）；`apps/server/src/routers/lambda/share.ts:63-98`（匿名可读 link 落地页；开始会话需登录）
- Document：`packages/database/src/schemas/documentShare.ts:8-31`（`visibility` default `private`；`permission` default `read`）；`packages/types/src/document/share.ts:1-3`（`read|comment|edit`）；`packages/database/src/models/documentShare.ts:153-185`（owner 或 share 存在且 `visibility != private` 即 link；返回 permission）
- File share（不在 `PERMISSION_RESOURCE_TYPES` 内，本核心不处理）：`packages/database/src/models/fileShare.ts:141`（软删除连接）

核心规则：
1. `Presented=true` 且资源类型为 `agent`/`document` 才进入分享判定；`agentGroup`/`knowledgeBase` 无分享表 → `deny_share_not_supported`（在查 token 前判）。
2. token 状态顺序：`!Found || !TokenMatches` → `deny_share_token_invalid`；`Expired` → `deny_share_expired`；`Revoked` → `deny_share_revoked`；visibility 非法 → `deny_share_visibility_invalid`。
3. Owner（`Actor.UserID == Resource.OwnerID` 且已认证）可访问自己的有效分享行（含 private，`allow_share_owner`）。
4. `private` 非 owner → `deny_share_private`。
5. `manage`/`delete`/`transfer`/`changeVisibility` → 一律 `deny_share_scope_limited`（分享不授予管理/生命周期动作）。
6. Agent：
   - `link`：匿名可 `view`（落地页，`allow_share_link`）；`use` 需已认证，否则 `deny_share_anonymous_requires_auth`；`edit` 等 `deny_share_scope_limited`。
   - `card`：需已认证（匿名 → `deny_share_anonymous_requires_auth`），且 `CardGrantActive=true`（否则 `deny_share_card_grant_required`）；允许 `view`/`use`（`allow_share_card`），其他 `deny_share_scope_limited`。
7. Document：
   - `card` 不在 document share visibility 枚举内 → `deny_share_visibility_invalid`。
   - 映射 `document_shares.permission`：空/`read` → `view`；`comment` → `view`（comment 不是独立 action，不授予 edit）；`edit` → `edit`；未知 → `deny_share_permission_invalid`。满足所需级别允许（`allow_share_link`），否则 `deny_share_scope_limited`。
8. 分享入口不需要 workspace 成员/workspace 上下文；软删除资源仍优先 `deny_resource_deleted`。

## 7. 软删除、被移除成员与失效授权

- 资源软删除：`Deleted=true` → `deny_resource_deleted`（所有路径）。
- 成员移除：`MembershipStateRemoved` → `deny_workspace_member_removed`；非成员 → `deny_not_workspace_member`。旧 permission code、显式 general access、协作者授权均不生效。
- 角色停用：`ResolveWorkspacePermissionCodes` 排除 `RoleActive=false` / `PermissionActive=false` / `ExpiresAt <= now` 的全局授权；workspace 矩阵成员角色由活跃 membership 约束。
- 失效分享授权：`Expired`/`Revoked`/token 不匹配/卡片授权撤销（`CardGrantActive=false`）均有独立 reason。
- 行删除清理（`removeMemberGrants`、`removeAll`）属于 store 写路径，不在纯 evaluator 中：`packages/database/src/models/resourcePermission.ts:215-234`。

## 8. 与 LOBE-608 / LOBE-616 的对应

- 608 §11（`docs/development/native-backend-baseline-decisions.md:275-282`）：
  - 个人空间：`workspace_id IS NULL AND user_id = $user` → 本核心 `ResourceMeta.IsPersonal()` + `OwnerID == Actor.UserID`（`allow_personal_owner`）。
  - 团队可见性：`visibility IS NULL OR 'public' OR (visibility IN ('private','owner') AND user_id = $user)` → `VisibilityUnset/Public` 放行，`Private/Owner` 仅创建者。
  - public-agent 收紧：`ctx.callerAgentVisibility === 'public'` 时仅 NULL/public → `CallerAgentVisibilityPublic` 分支。
  - 活跃成员：`workspace_members.deleted_at IS NULL` → `MembershipStateActive` 才进入 workspace 权限判定。
- 616 已在 `internal/platform/postgres/workspace.go:29-40,188-206` 落地同一可见性谓词与 `CallerAgentVisibility`；本核心纯逻辑保持一致（团队路径；个人空间忽略 caller-agent 收紧，见 `workspace.go:97-99` 注释）。

## 9. 未覆盖项 / 歧义（如实列出）

1. **只实现纯领域与端口**：不含 sqlc/store/DB 查询、事务、HTTP/tRPC/gRPC、proto 生成、迁移或其他域接入；调用方需把 DB 行映射为 `PermissionRequest`，并使用 `ResolveWorkspacePermissionCodes` 生成权限码。
2. **个人空间权限码**：基线 personal mode 的 `PERSONAL_DEFAULT_PERMISSIONS`（`packages/const/src/rbac.ts:688-760`）在 `RbacModel.getUserPermissions` 中合并（`rbac.ts:267`）；本 core 的个人空间判定直接以所有权为准，不要求 caller 传码，也未全量复制 personal default 列表（内容码与 workspace 角色矩阵不同）。若后续 personal 路由需要 `:all` 权限码校验，应补充 personal 矩阵或将 DB 角色码直接传入。
3. **工作区角色/全局授权查询**：`ResolveWorkspacePermissionCodes` 只接受已查出的 `PermissionGrant` 快照（含 role/permission 活跃标记与过期时间）；核心不读取 `rbac_roles.workspace_id` 的每 workspace 自定义行（基线 workspace 模式也不读，只走内置矩阵 + `workspace_id IS NULL` 全局角色：`models/rbac.ts:23-27,62-128`）。
4. **agentGroup 父组上限**：`apps/server/src/routers/lambda/_helpers/resourceConfigGuard.ts:27-118` 对 virtual group member 取 `ownAccess` 与父 `agentGroup` 权限的最小值、以及配置 profile 脱敏，属于资源配置守卫层，不在本 evaluator 请求契约内；应由调用方在取得 decision 后叠加。
5. **builtin 标记解析**：`isCollaborativeBuiltinAgent` 依赖 `agent.slug` 与 `agent.virtual`；基线 hand-built meta 缺标记时会额外查库补齐（`resourcePermission/index.ts:270-290` 注释与测试）；纯 core 不查库，调用方必须传入准确的 `Slug`/`Virtual`，缺失时按普通 agent 处理（fail-closed）。
6. **document share 的 `permission` 语义**：基线仅在 `DocumentShareModel` 返回 `permission`（`models/documentShare.ts:153-185`），未在模型内找到对 `read/comment/edit` 的写权限强制点。本核心的解释是 `read`/`comment` → `view`，`edit` → `edit`；`comment` 没有独立 action，若产品期望 comment 可写注释或有不同写门槛，需要新增 action 或收紧映射。
7. **agent share 的卡片准入路径**：基线 link 页面 `assertShareAccess` 只放行 owner 或 `link`（`agentShare/index.ts:1071-1084`），`card` 通过 `agentShareAdmits` 在频道/会话路径准入已登录且未撤销 grant 的访客（`agentShareAdmits.ts:11-22`）。本核心用 `ShareVisibilityCard` + `CardGrantActive` 表达该授权；调用方需要区分落地页与会话入口。
8. **share token 与 workspace 授权不叠加**：基线 share 路由与 workspace resourcePermission 路由是分离的（`share.ts` / `resourcePermission.ts`）。本核心在 `Share.Presented=true` 时按分享入口单独判定；若同一请求需要 workspace 权限路径，请将 `Share` 留空或不置 `Presented`。
9. **软删除对 document share 的收紧**：基线 `DocumentShareModel.findByDocumentIdWithAccessCheck` 未过滤 `documents.is_deleted`（`models/documentShare.ts:153-173`），而 agent/file share 查询显式 `notTrashed`（`agentShare/index.ts:1013`；`fileShare.ts:141`）。本 core 按任务要求对所有路径统一先 `deny_resource_deleted`（比 baseline document share 读路径更严格，需在 router/store 层确认不回归）。
10. **可见性 `owner`**：四类资源 schema 的显式 enum 是 `private|public`（`agents.ts:35`、`chatGroup.ts:57`、`file.ts:180,386`），但 608/616 明确 `private`/`owner` 都是创建者限定（`utils/workspace.ts:171-177`、决策文档 `:278`）。本核心把 `owner` 纳入创建者限定并同样受 public-agent 收紧；未知 visibility 直接拒绝。
11. **非法显式级别**：基线在 `addCollaborators`/`setGeneralAccess` 写入时校验类型合法级别（`router/lambda/resourcePermission.ts:132-137,335-341`），读取时假设行合法。本核心对非法的 `GeneralAccess` 行 `deny_general_access_invalid`（fail-closed），对非法 `CollaboratorGrant` 在该授权被需要时 `deny_collaborator_grant_invalid`（workspace 级别已放行时不会被读到，因此忽略）。
12. **`setGeneralAccess` 的遗留 viewer/editor 映射与 group cascade**：`router/lambda/resourcePermission.ts:335-363` 把 `role` 转换为 `LegacyViewerAccessLevel` 并级联 agentGroup → virtual agents；本 core 提供 `LegacyViewerAccessLevel` 但级联写逻辑属于 store/app 层，未包含。
13. **Workspace API key scope 交集、路由 NOT_FOUND 私藏探测**：`packages/trpc/src/lambda/context.ts:300-345`、`resourcePermission.ts:80-108` 等属于 edge/authn 与 API 层，不在纯 core 内；core 只输出 reason（对 private 非创建者返回 `deny_visibility_restricted`，router 可映射为 NOT_FOUND 以避免探测）。
14. **文件分享**：`file_shares` 不属于 `PERMISSION_RESOURCE_TYPES`，本核心不建模；未来若纳入需扩展资源类型。
15. **`use` 动作与 document**：本核心将 document `use` 判为 `deny_unsupported_action`；基线 `getRequiredAccessLevel('use', 'document')` 没有显式拒绝（会返回 `use` 级别，而 document 无该级别），但基线调用方不使用该组合。若发现历史调用方依赖，可调整校验。
16. **`AccountDeletion`/transfer 工作流**：资源转移审批、跨 workspace 转移目标权限（`agent/transfer.ts` 等）不在本次纯权限判定范围；evaluator 只覆盖基线 `canPerformResourceAction` 的 `transfer` 判定（创建者或 primary owner）。

## 10. 测试

测试全部表驱动、无 `t.Skip`：
- `model_test.go`：资源类型 × 级别/默认值/legacy viewer；角色归一化；四角色权限矩阵关键项；`ResolveWorkspacePermissionCodes` 活跃/过期/停用/去重；builtin 标记；RBAC action 映射
- `evaluator_action_test.go`：四资源类型 × 角色 × 动作矩阵；知识库倒置；管理/删除/转移/改可见性边界；请求校验与直接级别请求
- `evaluator_grant_test.go`：General access 显式/默认优先级、协作者提升/不降级/非法级别、私密/成员/RBAC 边界、edit 不含 manage/delete
- `evaluator_visibility_test.go`：workspace mismatch、匿名、非成员、被移除成员、个人空间、visibility 矩阵、public-agent 收紧、软删除、builtin 协作 agent、角色/权限停用与过期授权
- `evaluator_share_test.go`：agent link/card/private、匿名/已登录边界、document read/comment/edit、发现失败/过期/撤销/无效 visibility/permission、不支持类型、分享不依赖 workspace、未呈现 share 回退
- `../ports_test.go`：顶层 `identity` 端口 re-export 可用性

运行：

```bash
go test -count=1 ./internal/domain/identity/...
gofmt -l internal/domain/identity
go vet ./internal/domain/identity/...
golangci-lint run ./internal/domain/identity/...
go build ./...
```

## 12. Auth 认证资料纯规则（L3 identity Auth B，LOBE-739）

新增 `auth.go`（无 I/O，仅依赖标准库）：

- `NormalizeUsername`：trim、1..64 字符、`[A-Za-z0-9_]+`（对齐基线 `updateUsername` zod `^\w+$`）；`NormalizeUniqueIdentityValue`：空白→nil、其余原值保留；`NormalizeFullName`：trim、≤64；`ValidateInterests`：每项 ≤64。
- `IsUserActive(exists, banned, banExpires, now)`：缺失=false；未 ban=true；banned 且无/未来 `banExpires`=false；`banExpires <= now`=true（`banExpires > now` 才继续 ban，与 edge authn/ownerBanGate 一致）。
- `IsAuthSessionExpired` / `IsVerificationExpired`：`expires_at <= now` 即过期；`IsTwoFactorEnabled`：仅显式 true 开启。
- `VerificationOwnedBy(identifier, value, userID, email)`：`public.verifications` 无 user_id 时的共享归属规则——`value == userID`、identifier 含 userID、identifier 含 email、或 JSON value 的 `email` 等于用户 email；空 userID 永不归属。app 层在 owner guard/consume guard 中复用，store 层 SQL 过滤做预筛后 app 复核。

真实 PG/离线测试见 `auth_test.go`、`../store/*_auth*`/`auth_*` 与 `../app/auth_service_pg_test.go`。

## 13. OIDC / OAuth handoff / Notification / Push token 纯规则（L3 identity C，LOBE-749）

本批新增 4 个纯规则文件（无 I/O，仅依赖标准库）：

- `oauth_app.go`：`ValidateOAuthAppType/Name/Description/LogoURI`；`NormalizeAndValidateRedirectURIs`（trim、去重、绝对 https、仅 loopback 允许 http、拒绝 wildcard/fragment/credentials，最多 20 条且每条 ≤2000）；`NormalizeAndValidateOAuthScopes`（OIDC 4 个内建 scope + 由 app 注入的 API key scope 谓词、`*` 永不作为 OAuth scope、`OIDC_ENABLE_API_SCOPES` 开关语义）；`DefaultOAuthScopes`、`DeviceOAuthGrants`、`WebOAuthGrants`、`IsConfidentialOAuthClient`、`IsMachineOAuthClient`。
- `oauth_handoff.go`：`ValidateOAuthHandoffCreate/Lookup`、`OAuthHandoffTTL=5m`、`OAuthHandoffCutoff`、`IsOAuthHandoffExpired`。
- `notification.go`：UUID/分类/limit（0=默认 20，1..50）/批量 id（1..100）/channel（`inbox|email|push|im`）/status（`pending|sent|delivered|failed`）校验，以及 `ValidateNotificationCreate` 与 delivery 创建/更新校验。
- `push_token.go`：`ValidatePushTokenRegister` 对齐基线 zod + Lobot refinement（iOS + APNs 环境 + hex device token）；默认 app `lobehub`；APNs 环境仅 `sandbox|production`；Live Activity token 1..512。

测试见 `oauth_app_test.go`、`oauth_handoff_test.go`、`notification_test.go`、`push_token_test.go`；模型层默认值由 app 组合（`core` 只给纯函数）。

## 14. OAuth/OIDC 授权服务纯规则（L3 identity 域 D，LOBE-778）

新增 `oauth_server.go`（无 I/O，仅标准库）：

- 生成物前缀常量：`lob_ac_`（authorization code）、`lob_at_`（access token）、`lob_rt_`（refresh token）、`lob_dc_`（device code）、`lob_int_`（interaction capability）、`lob_ses_`（session capability）、`lob_gr_`（grant id）；`OAuthIDMaxLength=255` 对齐 `varchar(255)` 列。
- `OAuthRefreshTokenGracePeriod = 180s` 对齐基线 `REFRESH_TOKEN_GRACE_PERIOD_SECONDS`；`IsOAuthRefreshTokenWithinGrace`（边界 `now <= consumed_at+180s`）、`IsOAuthRefreshTokenActive`（未过期且未消费或处于 grace）、`OAuthRefreshTokenGraceEndsAt`。
- 过期判定统一 `IsOAuthExpired(expiresAt, now) = !expiresAt.After(now)`（`expires_at <= now` 即过期，含精确边界）。
- `DeriveOAuthDeviceCodeStatus(expiresAt, userID, consumedAt, now)` 仅从真实 schema 列推导设备码状态：过期 > 已消费（`consumed_at != nil` + `user_id != nil` → consumed；`user_id == nil` → denied）> 已批准（`user_id != nil`）> pending；不新增 status 列。
- 校验函数：`ValidateOAuthClientID`（trim、必填、≤255 字符）、`ValidateOAuthGrantID`（可选、trim、≤255）、`ValidateOAuthGrantLookupID`、`ValidateOAuthCode/Token/InteractionID/SessionID/DeviceCode/UserCode`（trim 必填）、`ValidateOAuthExpiresAt`（零值=必填、`<= now` 拒绝）、`ValidateOAuthOptionalExpiresAt`、`NormalizeAndValidateOAuthConsentScopes`（trim、拒绝空白项、按首见顺序去重、空列表拒绝）。
- 纯规则不包含哈希/生成随机数/DB；哈希与生成在 `store/oauth_server_store.go`，编排在 `app/oauth_server_*_service.go`。

测试见 `oauth_server_test.go`（校验边界、grace 精确边界、device code 状态推导与过期优先级）。
