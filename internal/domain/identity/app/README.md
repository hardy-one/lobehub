# identity app — ResourcePermissionService 写侧（L3-3）

本目录实现 `lobehub.v1.identity.ResourcePermissionService` 5 个业务操作在 app/store 层的真实语义。规则以基线 `/home/hardy/Workspace/LobeHub/lobehub` @ `5270b46b30a`（v2.3.9）为准，**不新增业务规则**；不包含 proto / ConnectRPC handler（后续任务接 API）。纯判定复用 `core.PermissionEvaluator`，SQL 与事务在下层 `store.Writer`。

## 1. 导出 API

```go
svc := app.NewResourcePermissionService(db, app.WithClock(now)) // db 为 *sql.DB（pgx/v5/stdlib）

// actor 由 API 层从会话构造；推荐用 ResolveActor 从 DB 加载成员状态与有效权限码
actor, err := svc.ResolveActor(ctx, userID, workspaceID) // -> app.ActorContext

added, err := svc.AddCollaborators(ctx, actor, app.AddCollaboratorsInput{...})       // -> AddedCollaborators
general, err := svc.GetGeneralAccess(ctx, actor, resourceType, resourceID)          // -> GeneralAccess
collaborators, err := svc.ListCollaborators(ctx, actor, resourceType, resourceID)   // -> []Collaborator
deleted, err := svc.RemoveCollaborator(ctx, actor, resourceType, resourceID, userID) // -> DeletedResource
general, err := svc.SetGeneralAccess(ctx, actor, app.SetGeneralAccessInput{...})    // -> GeneralAccess
```

`ActorContext` 字段：`UserID`、`WorkspaceID`、`Membership`（`identity.WorkspaceMembership`）、`PermissionCodes`（有效 workspace 权限码）。`ResolveActor` 走只读 REPEATABLE READ 事务，复用读侧同口径：`workspace_members.deleted_at IS NULL` 才算 active，非活跃成员不解析权限码；`RawRole` 按 `workspaces.primary_owner_id` 归一化。

响应形状映射（`types.go`）：

| 类型 | 字段 |
| --- | --- |
| `Collaborator` | `accessLevel`、`createdAt`（`time.Time`）、`user`（`*UserProfile`，缺 profile 为 nil）、`userId` |
| `UserProfile` | `avatar`/`email`/`fullName`/`username`（`*string`，对应 SQL NULL）、`id` |
| `GeneralAccess` | `accessLevel`、`canManage`、`creatorId`、`visibility` |
| `AddedCollaborators` | `items`（`[]Collaborator`，非 nil；为请求 userIDs 过滤后的当前 grant） |
| `DeletedResource` | `deleted`（恒 `true`）、`id`（被撤销的 userId） |

`CreatedAt` 使用 Go `time.Time`；基线 OpenAPI `Collaborator.createdAt` 为 ISO 字符串，后续 API 序列化时转 ISO。`GeneralAccess` 仅含 OpenAPI 四字段（基线内部 `buildResourcePermissionState` 的 deprecated `generalAccess` 字段不导出）。

## 2. 规则表与基线 file:line 对照

公共前置（5 操作共同）：

| 规则 | 实现 | 基线依据 |
| --- | --- | --- |
| 仅 workspace 上下文；`WorkspaceID==""`（个人模式）→ BAD_REQUEST `"Resource permissions only apply inside a workspace"` | `validateActor` | `apps/server/src/routers/lambda/resourcePermission.ts:42-56`（`permissionProcedure`） |
| 未认证 actor → UNAUTHENTICATED（基线 `authedProcedure` 在路由前拒绝） | `validateActor` | `apps/server/src/routers/lambda/resourcePermission.ts:42` |
| 资源类型必须是 `agent`/`agentGroup`/`document`/`knowledgeBase`，否则 BAD_REQUEST | `validateResourceType` | `packages/database/src/schemas/resourcePermission.ts:13-19`；router `resourceInput` (`:30-33`) |
| 资源加载：缺失、软删除（`is_deleted IS TRUE` 或 `deleted_at` 非空）、跨 workspace、他人 private/owner 资源 → NOT_FOUND，不泄露存在/creator | `loadVisibleResource` | router `:80-95,187-195,299-303`；`apps/server/src/services/resourcePermission/index.ts:93-127`（`getResourceMeta` 用 `notTrashed`，`getResourceMeta` 映射 agent/agentGroup(chat_groups)/document/knowledgeBase）；可见性 creator-only：`docs/development/native-backend-baseline-decisions.md:278`（core README §8） |
| 管理权（creator 或 workspace 管理者，含 `:all` 规则）复用 core `Evaluate(ActionManage)`；RBAC 能力先于 creator 快捷键（创建者也必须有 update capability），private 他人已先 NOT_FOUND | `canManage` | router `:97-111,197-205,306-321`；service `canPerformResourceAction` `:214-347`（`manage` 分支 `:298`：`isCreator \|\| (!isPrivate && hasAllScope)`）；能力校验 `:243-257`；`canManageResourcePermission` `:408-417` |

### 2.1 `AddCollaborators`

| 规则 | 实现 | 基线依据 |
| --- | --- | --- |
| 管理权校验；失败 `FORBIDDEN "Only the creator or a workspace owner can manage member permissions"` | `loadManageableResource` | router `:122-129`（引用 `loadManageableResource` `:80-113`；消息 `:108-111`） |
| 输入长度 `1..MAX_RESOURCE_COLLABORATORS_PER_ADD (100)`、accessLevel 枚举先校验 → BAD_REQUEST | `resource_permission_service.go` | router `:124-127`（zod `min(1).max(MAX)`、`accessLevelSchema`）；`packages/const/src/workspace.ts:18`；core `MaxResourceCollaboratorsPerAdd` |
| 资源类型级别合法性 → BAD_REQUEST `"<level> access is not supported for <type>"` | `identity.IsAccessLevelAllowed` | router `:132-137`；schema `RESOURCE_ACCESS_LEVELS_BY_TYPE` `:40-46,97-103` |
| 去重（保序）、跳过 creator；目标为空仍成功（响应 `items` 为空） | `AddCollaborators` | router `:139-140` |
| 同一事务内对每个目标 `workspace_members` 行 `FOR UPDATE` 锁（按 user_id 排序避免死锁），要求 `deleted_at IS NULL` 且行存在；任一目标非活跃成员 → BAD_REQUEST `"Every collaborator must be an active member of the workspace"`，整事务回滚不留半写 | `store.Writer.AddCollaborators` + `db/queries/identity/membership_lock.sql` | router `:142-175`（transaction + `.for('update')` + length check `:162-167`） |
| 成员 grant upsert（`user_id IS NOT NULL` 部分唯一键）；冲突更新 `access_level`、`created_by`、`updated_at=now()`，保留 `id`/`created_at` | `UpsertCollaboratorGrant`（`resource_permissions_write.sql`） | model `packages/database/src/models/resourcePermission.ts:156-190`（`onConflictDoUpdate` `:179-187`） |
| 响应 `AddedCollaborators.Items` = 写后 `listCollaborators` 中 `userId ∈ 请求 userIds` 的行 | `AddCollaborators` 末尾查询 | `packages/openapi/src/services/collaborator.service.ts:84-98` |

### 2.2 `GetGeneralAccess`

| 规则 | 实现 | 基线依据 |
| --- | --- | --- |
| 不要求管理权；返回 `canManage` 布尔（管理判定同公共前置） | `GetGeneralAccess` + `canManage` | router `:185-231`（canManage `:199-205,221-228`） |
| 显式 general-access level（`user_id IS NULL`）优先；无行时 collaborative builtin agent（agent + workspace 非空 + `virtual=true` + slug ∈ {`agent-builder`,`group-agent-builder`,`inbox`,`page-agent`}）→ `edit`，否则按类型默认（当前四类均 `edit`） | `effectiveGeneralAccessLevel`；`meta.IsCollaborativeBuiltinAgent()` | router `:210-218`；service `isCollaborativeBuiltinAgent` `:179-182`；`packages/database/src/schemas/resourcePermission.ts:64-75`；`packages/builtin-agents/src/collaborative.ts:27-49`；core `ResourceMeta.IsCollaborativeBuiltinAgent` |
| `visibility` SQL NULL → `"public"`；否则原值 | `responseVisibility`；读查询 `COALESCE(visibility,'')` | router `:227`；service `getResourceMeta` `:93-127`（原 schema `visibility` 为 NOT NULL，查询仍兼容 NULL） |
| 返回 `creatorId = meta.userId` | `GetGeneralAccess` | router `:223-227` |
| 他人 private/owner 资源 → NOT_FOUND（静默 not-found 在 app 层统一为 NOT_FOUND；日志标记属 API/日志层） | `loadVisibleResource` | router `:187-195`；`silentResourceNotFound` `:65-73` |

### 2.3 `ListCollaborators`

| 规则 | 实现 | 基线依据 |
| --- | --- | --- |
| 管理权校验（`loadManageableResource`） | `ListCollaborators` | router `:233-236` |
| 只返回 `user_id IS NOT NULL` 的成员 grant；general row 不混入 | SQL `ListCollaboratorGrants` WHERE `user_id IS NOT NULL` | router `:240-243`；model `:100-112`（`isNotNull(userId)`） |
| LEFT JOIN `users` 取 `avatar/email/full_name/id/username`；缺失 profile → `User=nil`（或匹配行全 NULL 时为带 null 字段的 profile，见测试） | `ListCollaboratorGrants` + `store.Writer.ListCollaborators` | router `:244-266`（`profileMap.get(row.userId) ?? null`） |
| 排序：`created_at ASC, user_id ASC`（基线显式排序；一批 grant 共享 `created_at`，`user_id` 打破平局） | SQL ORDER BY | model `:104-110`（`orderBy(createdAt, userId)`） |

### 2.4 `RemoveCollaborator`

| 规则 | 实现 | 基线依据 |
| --- | --- | --- |
| 管理权校验 | `RemoveCollaborator` | router `:269-273`（`loadManageableResource`） |
| 只删 `(workspace, resource_type, resource_id, user_id=$target)` 的成员行；不删 general row（`user_id IS NULL` 永不匹配 `= $4`）与其他成员；无匹配行也成功（幂等） | `DeleteCollaboratorGrant` + `store.Writer.RemoveCollaborator` | router `:274-280`；model `:192-209` |
| 返回 `DeletedResource{deleted:true, id:targetUserId}` | `RemoveCollaborator` | `packages/openapi/src/services/collaborator.service.ts:100-103` |

### 2.5 `SetGeneralAccess`

| 规则 | 实现 | 基线依据 |
| --- | --- | --- |
| 输入校验：`accessLevel` 与 `role` 至少一个；`role` 仅 `editor`/`viewer`；`accessLevel` 必须是 `view`/`use`/`edit`（zod enum 语义）→ BAD_REQUEST | `SetGeneralAccess` | router `:284-297`（refine `:292-296`、`accessLevelSchema`/`legacyGeneralAccessSchema` `:35-36`） |
| NOT_FOUND 规则与 private 守卫同 `GetGeneralAccess` | `loadVisibleResource` | router `:299-303` |
| 管理权校验；失败 `FORBIDDEN "Only the creator or a workspace owner can change general access"` | `SetGeneralAccess` | router `:306-321` |
| 级别解析：显式 `accessLevel` 优先于 legacy `role`；`role=editor` → `edit`；`role=viewer` → `LegacyViewerAccessLevel(type)`（agent/agentGroup `use`、document `view`、knowledgeBase `use`，不是资源默认 `edit`） | `SetGeneralAccess` 开关分支 | router `:329-335`；schema `LEGACY_VIEWER_ACCESS_LEVELS` `:86-95` |
| 类型级别合法性 → BAD_REQUEST `"<level> access is not supported for <type>"`；拒绝发生在管理权校验之后（与基线一致） | `identity.IsAccessLevelAllowed` | router `:336-341` |
| general row（`user_id IS NULL`）upsert，更新 `access_level`、`created_by`、`updated_at`，保留 `id`/`created_at`；绝不触碰成员 grant | `UpsertGeneralAccessLevel` + `store.Writer.SetGeneralAccess` | router `:343-348`；model `:66-92`（`setAccessLevel` + `onConflictDoUpdate` `:83-90`、`targetWhere: isNull(userId)`） |
| private 资源允许保存 level（语义：visibility 才是成员准入开关；该行在 private 期间不授予访问，publish 路径读回；无需额外权限，creator 已过守卫） | 无额外拦截，正常写 general row | router `:323-329`（注释）；粒度测试 `resource_permission_service_general_access_test.go` |
| `agentGroup` 级联到 group-owned virtual agents（`chat_groups_agents` JOIN `agents`，`cga.workspace_id=$ws`、`cga.chat_group_id=$group`、`agents.virtual=true`、`agents.is_deleted IS NOT TRUE`）；standalone linked agents（`virtual=false`）不级联；每个 virtual agent 写 `resource_type='agent'` 的 general row，`created_by` 同一 actor；级联与 group row 同一事务 | `store.Writer.SetGeneralAccess` + `ListWorkspaceGroupVirtualAgentIDs`（`agent_group_cascade.sql`） | router `:350-363`；`apps/server/src/routers/lambda/_helpers/workspaceAgentGuard.ts:47-71` |
| 返回 `GeneralAccess{accessLevel, canManage:true, creatorId, visibility}`（private 时保留 private） | `SetGeneralAccess` | router `:367-374`；`resourcePermission.test.ts:34-75`（private/public 回归） |

## 3. 错误码与后续 gRPC 映射

`*app.Error` 带稳定 `Kind()`；`Error()` 返回调用方安全消息，内部错误固定 `"internal error"`，底层 SQL/store 详情只通过 `Unwrap()` 暴露给日志（不泄漏 SQL/内部细节）。`app.ErrorKindOf` / `IsNotFound` / `IsForbidden` / `IsBadRequest` / `IsInternal` 可判定。

| `app.ErrorKind` | 基线 tRPC code / 场景 | 建议 gRPC code |
| --- | --- | --- |
| `BAD_REQUEST` | 个人模式；非法类型/级别/role/长度；非活跃成员 | `codes.InvalidArgument` |
| `NOT_FOUND` | 资源缺失、软删除、跨 workspace、他人 private/owner | `codes.NotFound` |
| `FORBIDDEN` | 管理权不足（含被移除成员 / 非成员 / 缺 RBAC capability） | `codes.PermissionDenied` |
| `UNAUTHENTICATED` | actor 无 UserID（基线 `authedProcedure` 前置拒绝） | `codes.Unauthenticated` |
| `INTERNAL` | store/DB 故障；消息脱敏 | `codes.Internal` |

## 4. 事务边界、锁与并发

- `store.Writer` 的所有写方法使用 sqlc 参数化 SQL；`AddCollaborators`、`SetGeneralAccess`（含 agentGroup 级联）各在单个 `BeginTx` 事务内完成，错误路径 `Rollback`，成功 `Commit`。
- `AddCollaborators`：先按 user_id 排序对每个目标执行 `SELECT ... FROM workspace_members WHERE workspace_id=$1 AND user_id=$2 AND deleted_at IS NULL FOR UPDATE`（`membership_lock.sql`）。锁顺序固定避免并发批次死锁；任一目标无活跃行 → `store.ErrNotActiveMember` → 整个事务回滚，不写任何 grant（包括合法目标，也不改动已有 grant）。与成员移除（基线 `removeMember` 同样先锁成员行再 `removeMemberGrants`）串行化：要么 add 先提交、随后移除清掉其写入；要么移除先提交、锁定读看到 `deleted_at` 非空而拒绝。`resource_permission_service_collaborators_test.go TestAddCollaboratorsLocksMembershipRowsWithForUpdate` 用两条连接验证阻塞+串行化。
- `SetGeneralAccess`：general row upsert 与 `ListWorkspaceGroupVirtualAgentIDs` + 每个 virtual agent general row upsert 在同一事务（比基线 `Promise.all` 各自自动提交更原子，失败整体回滚）。
- `RemoveCollaborator`：单条 DELETE（autocommit）；重复调用幂等。
- `GetGeneralAccess` / `ListCollaborators`：只读查询；`ResolveActor` 在只读 REPEATABLE READ 事务内读取成员与权限码。
- 授权资源元数据加载与写操作不在同一事务（同基线 `loadManageableResource` 在事务外）；本任务不改变该边界。
- `store.SetGeneralAccess`/upsert 冲突语义遵循基线：`ON CONFLICT ... WHERE <partial predicate> DO UPDATE SET access_level=EXCLUDED.access_level, created_by=EXCLUDED.created_by, updated_at=now()`，保留 `id`/`created_at`（task 备注中的“保留 created_by”与基线实现 `ResourcePermissionModel` 不符，按基线更新 `created_by` 并在测试中断言）。

## 5. 数据表/查询清单（写侧）

- `db/queries/identity/resource_permissions_write.sql`：
  - `UpsertGeneralAccessLevel`（`user_id IS NULL` 部分唯一键冲突更新）
  - `UpsertCollaboratorGrant`（`user_id IS NOT NULL` 部分唯一键冲突更新）
  - `DeleteCollaboratorGrant`（仅目标成员）
  - `ListCollaboratorGrants`（LEFT JOIN users，`ORDER BY created_at, user_id`）
- `db/queries/identity/membership_lock.sql`：`LockActiveWorkspaceMember`（`deleted_at IS NULL` + `FOR UPDATE`）
- `db/queries/identity/agent_group_cascade.sql`：`ListWorkspaceGroupVirtualAgentIDs`（group-owned virtual agents，deterministic `agent_id ASC`）
- `db/queries/identity/resources.sql`：四个元数据查询 `visibility` 改为 `COALESCE(visibility,'')::text AS visibility`，支持真实 NULL 读出为 `VisibilityUnset`（基线 `ResourceMeta.visibility` 可空），其余不变。
- 生成物按 `sqlc.yaml` 重新 `sqlc generate`，无 diff。

`store.Writer` 另暴露 `LoadActorAccess`、`LoadResourceMeta`、`GetGeneralAccessLevel`、`ListCollaborators`、`AddCollaborators`、`RemoveCollaborator`、`SetGeneralAccess`、`ListWorkspaceGroupVirtualAgentIDs`，均返回 typed/包装错误，`errors.Is(err, store.ErrNotActiveMember|store.ErrResourceNotFound|store.ErrUnsupportedResourceType)` 可区分。

## 6. 测试

真实 PG17 集成测试（不 skip）：`main_test.go` 创建唯一临时库 `lobe_native_identity_app_<pid>_<token>_main`，经 `internal/platform/postgres/migrate.Up` 应用全部 Goose 迁移，测试后 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀无残留。测试文件：

- `resource_permission_service_access_test.go`：个人模式 BAD_REQUEST、未认证、缺失/跨 workspace/他人 private/软删除 NOT_FOUND 全 5 操作、creator/member/admin/owner/collaborator/viewer/removed/outsider 管理矩阵（含 admin 无 `document:update:all` 边界）、内部错误脱敏。
- `resource_permission_service_collaborators_test.go`：Add 去重/跳过 creator/空结果/上限/类型级别/非活跃成员整批回滚/upsert 保留 id+created_at 并更新 created_by+updated_at/响应 items+profile；FOR UPDATE 两连接锁与成员移除串行化；List profile join、缺失 profile → null、排序、general row 隔离、空列表、非管理者 FORBIDDEN；Remove 单目标、保留其他与 general row、幂等、非管理者 FORBIDDEN。
- `resource_permission_service_general_access_test.go`：Set 合法/非法级别、legacy role 映射、缺参、general upsert 不触碰成员 grant、created_at/id 保留与 updated_at 更新、private 资源保存 level 与不可见性、agentGroup 级联仅 virtual agents 且排除 standalone/trash/跨 workspace、Get fallback（collaborative builtin、四类型 default、explicit 优先、visibility NULL→public、canManage）。

运行：

```bash
go test -count=1 ./internal/domain/identity/...
gofmt -l internal/domain/identity
go vet ./internal/domain/identity/...
golangci-lint run ./internal/domain/identity/...
go build ./...
sqlc generate && git diff --exit-code -- internal/domain/identity/store
```

## 7. 缺口 / 不在本任务范围

- **proto / ConnectRPC / HTTP API**：未生成 handler、不映射 gRPC 状态码；只提供 app 层入口与 typed 错误。
- **share**：share 创建/撤销/token 校验（agent/document share）不在本任务；evaluator 读侧已有分享判定。
- **可见性写入与资源生命周期**：不提供设置 `visibility`（public/private）的写操作；资源删除/转移时的 `removeAll`、成员离开时的 `removeMemberGrants`（跨资源撤销该成员所有 grant）也属后续写侧任务，本任务只落地本服务 5 操作所需写路径。
- **响应 `GeneralAccess` 的 deprecated `generalAccess` 字段**（`editor`/`viewer`）未导出，仅保留 OpenAPI 四字段；如需旧客户端兼容可由 API 层派生。
- **`visibility='owner'` 输出**：真实 schema 的 `visibility` 枚举为 `private|public`，app 仅按基线把 NULL 映射 `public`、其余原样返回；非 schema 值的 `owner` 在管理/可见性校验中按 creator-only 处理（与 core 一致）。
- **`AddCollaborators` 批量写入实现**：按目标逐条同事务 upsert（最多 100 条）而非单条多值 INSERT；语义（冲突更新、事务回滚）与基线一致。
- **workspace 自定义 RBAC 角色**：沿用 core/读侧口径，workspace 模式只读取内置角色矩阵 + `rbac_user_roles.workspace_id IS NULL` 全局授权；不读取 per-workspace 自定义角色行。
- **并发竞态范围**：仅对 addCollaborators × 成员移除做 `FOR UPDATE` 串行化；资源元数据加载与写操作之间、setGeneralAccess 与资源删除之间没有额外锁（同基线）。

## 5. API Key app 层（L3 identity API Key）

新增 `api_key_service.go`：`APIKeyService` 把 `store.APIKeyStore` 生命周期与基线 `apps/server/src/routers/lambda/apiKey.ts` 的 actor/scope 业务规则收拢到 app 层，API handler 只做协议映射。

### 5.1 导出 API

```go
svc := app.NewAPIKeyService(db,
    app.WithAPIKeyClock(now),
    app.WithAPIKeyPrefix(prefix),                 // 可选
    app.WithAPIKeyHashSecrets(active, fallback),  // 可选，默认读 env
    app.WithAPIKeyGateKeeper(gateKeeper),         // 可选，默认 env KeyVaults
    app.WithAPIKeyKeyGenerator(fn),               // 测试 seam
    app.WithAPIKeyIDGenerator(fn),                // 测试 seam
)

actor := app.APIKeyActor{UserID, WorkspaceID, PrincipalType, APIKeyScopes}
created, err := svc.CreateAPIKey(ctx, actor, app.CreateAPIKeyInput{Name, ExpiresAt, Scopes})
items, err := svc.ListAPIKeys(ctx, actor)
rec, err := svc.GetAPIKeyByKey(ctx, actor, key)
rec, err := svc.GetAPIKeyByID(ctx, actor, id)
updated, err := svc.UpdateAPIKey(ctx, actor, id, app.UpdateAPIKeyInput{Name, Enabled, ExpiresAtSet, ExpiresAt, ScopesSet, Scopes})
deleted, err := svc.DeleteAPIKey(ctx, actor, id)
removed, err := svc.DeleteAllAPIKeys(ctx, actor)
valid, err := svc.ValidateAPIKey(ctx, actor, key)
inbox, err := svc.CreateAgentInboxKey(ctx, actor, agentID, expiresInDays)
```

### 5.2 规则与基线对照

| 规则 | 实现 | 基线依据 |
| --- | --- | --- |
| actor 必须有有效 principal 与 user id；anonymous/webhook/空 user → UNAUTHENTICATED | `authorizeActor` | `authedProcedure` 前置；`apiKeyProcedure` |
| 受限 API key 调用者不能管理 API key；仅 full access API key（nil 或含 `*`）可继续 | `authorizeActor`：`APIKeyScopes` 非 full access → FORBIDDEN `"API keys cannot manage API keys"` | `packages/const/src/apiKeyScope.ts` `TRPC_NAMESPACE_API_KEY_RULES.apiKey = 'blocked'`（restricted key 全 blocked，full access key 仍可） |
| 显式 scope 授权限制：API key 调用者（含 full access）不能授予自己未持有的 explicit scope；session/OIDC 调用者无此限制 | `checkExplicitScopesBeyondIssuer` → FORBIDDEN `"An API key cannot grant a scope it does not hold: ..."` | `apiKey.ts:23-39` `explicitScopesBeyondIssuer`；`API_KEY_EXPLICIT_SCOPES = ['device:operate']` |
| scope 白名单与归一化：未知 scope / 空 scope 字符串拒绝；含 `*` 时折叠为 `['*', ...explicit scopes]`；不需要 full access 时保留原列表；创建空列表 = SQL NULL full access | `apiKeyScopeCatalog` / `NormalizeAPIKeyScopes` | `packages/const/src/apiKeyScope.ts` `API_KEY_SCOPES` / `normalizeApiKeyScopes`；`apiKey.ts` `apiKeyScopesSchema` |
| 名称必填、trim 后非空、≤256 字符；update 提供 name 时同样非空/≤256；expiresAt/scope 校验在写库前完成 | `CreateAPIKey` / `UpdateAPIKey` | DB `varchar(256) NOT NULL`；基线 zod `name: z.string()`（本实现额外拒绝空白名/超长，提前返回 BAD_REQUEST 而不是 DB 错误） |
| workspace manage-all：workspace owner/admin（活跃成员且 role owner/admin）可见/读/删全部同 workspace key；普通成员仅本人；personal 仅本人 | `storeFor` 调 `store.HasWorkspaceAdminAccess` → `APIKeyStoreOptions.CanManageAll`；scope 过滤在 store | `apiKey.ts` `isWorkspaceAdmin(ctx)` + `ApiKeyModel({canManageAll})` |
| 仅创建者能编辑 key：先按 manageable 查 existing；不存在/不可见 → NOT_FOUND `"API key not found"`；存在但 `userId != actor` → FORBIDDEN `"Only the API Key creator can edit this key"` | `UpdateAPIKey` | `apiKey.ts:177-203`（相同消息） |
| update 的 `scopes` / `expiresAt` 三态 patch；value 至少一个字段；scopes patch 空列表清为 NULL（full access） | `UpdateAPIKeyInput` + `APIKeyStore.Update` | `apiKey.ts` z.object; `normalizeApiKeyScopes(null)=null` |
| DeleteAll 永远只删本人（mine），即使 workspace admin 可见他人 key；返回删除的 `{id,name,scopes}` | `DeleteAllAPIKeys` → store `DeleteAll` | `apiKey.ts:112-132` `deleteAllApiKeys` / `ApiKeyModel.deleteAll`（`mine()` 注释） |
| GetApiKey / ValidateApiKey 走 manageable 作用域；Validate 要求 enabled 且 `now <= expiresAt` | `GetAPIKeyByKey` / `ValidateAPIKey` | `apiKey.ts:157-176,218-223` / `ApiKeyModel.findByKey` / `validateKey` |
| Agent 收件箱 key：agent 必须存在且 user_id 与 workspace 作用域和 actor 完全一致（否则 NOT_FOUND `"Agent not found"`）；`agency_config.heterogeneousProvider.type ∈ {openclaw,hermes,external}` 且 `delivery='inbox'`（否则 FAILED_PRECONDITION `"Only a hosted External Agent has an inbox"`）；`expires_in_days` 默认 30 并 clamp 到 `[1,365]`；name `${title || 'Agent'} inbox`；scopes 仅 `agent-inbox:<agentId>`；到期时间 `now + days*24h` | `CreateAgentInboxKey` / `isInboxAgentConfig` | `apps/server/src/services/agentInbox/key.ts:13-55`、`entry.ts:19-22`、`packages/types/src/agent/heterogeneousAgent.ts:645-651` |
| 错误映射：参数/未知 scope → BAD_REQUEST；缺失/越权读 → NOT_FOUND；scope/creator/actor 拒绝 → FORBIDDEN；未认证 → UNAUTHENTICATED；agent 非 inbox → FAILED_PRECONDITION；store/DB 故障统一 INTERNAL（message `"internal error"`，cause 仅 Unwrap） | `mapAPIKeyStoreError` + `app.Error` | — |

### 5.3 缺口（如实记录）

- 未实现 `workspace_audit_logs` 写入（基线 `recordApiKeyAudit` 的 created/updated/revoked 审计）；未读取 `workspaces.settings.apiKey.memberCreation`（`admins_only` 创建限制）与 `canUseWorkspaceApiKeys`（当前基线实现为常量 true；edge authn workspace access 端口已有同名方法）。
- 未接入 `withScopedPermission('api_key:*')` RBAC 能力校验：当前只做 actor 类型、scope 限制与 key 作用域隔离；workspace 管理权通过 `HasWorkspaceAdminAccess` 解析，未复用 `ResourcePermissionService` 的 RBAC evaluator。
- `CreateApiKey` 的 scopes 空列表映射为 SQL NULL（full access，对齐 tRPC `null/undefined`）；RPC 无法发出受限空 scope 列表（基线 zod `min(1)` 同样不接受空数组，但可直接传 `[]` 到 model 层；此差异只影响直接 app/store 调用方，store 保留 `&[]string{}` 语义）。
- 明文 key 只在创建响应返回一次，列表/详情不提供解密后的历史明文（基线 `getApiKeys` 会为本人的 key 解密）。

## 6. AuthService 认证资料编排（L3 identity Auth B，LOBE-739）

新增 `auth_service.go`、`auth_credentials.go`、`auth_ports.go`：把六个认证 store 收拢到 app 层，负责 actor 校验、资料字段归一化/校验、唯一预检、验证行 owner guard 与 typed 错误映射。

### 6.1 端口与构造

```go
svc := app.NewAuthService(db,
    app.WithAuthClock(now),
    app.WithAuthIDGenerator(fn),
    app.WithAuthStoreFactory(func(actor app.AuthActor) app.AuthStores { ... }), // 测试 port
)
```

`AuthStores` 包含 `Profiles/Accounts/Sessions/Verifications/Passkeys/TwoFactors` 六个 port（`auth_ports.go`），生产实现直接包装对应 store；`NewAuthService` 默认按 actor 构建全部 store。

`AuthActor{UserID, WorkspaceID, PrincipalType}` 只来自 `kernel.ActorContext`；`WorkspaceID` 仅保留观测，不参与查询（六张表无 workspace 列）。`authorizeAuthActor` 要求非空 UserID 且 principal 为 BrowserSession/OIDC/APIKey/Internal；anonymous/空 → UNAUTHENTICATED。

### 6.2 规则

| 规则 | 实现 | 依据 |
| --- | --- | --- |
| 默认 profile 存在性：`EnsureUserProfile` 创建缺失行；`Get/Update/Delete` 对缺失行按 NotFound/false 处理 | `GetUserProfile/EnsureUserProfile/UpdateUserProfile/DeleteUserProfile` | 基线 `makeSureUserExist` |
| 用户资料更新仅白名单可编辑字段：username/email/phone/avatar/first/last/full_name/is_onboarded/preference/onboarding/agent_onboarding/interests；`email_verified/role/banned/...` 不通过 profile RPC 自写 | `UpdateUserProfileInput` + `UpdateUserProfile` | 防止自提权；admin/verification 流程不在本轮 |
| username trim 后 1..64、`[A-Za-z0-9_]+`；full_name trim ≤64；interests 每项 ≤64（字符数） | `core.NormalizeUsername/NormalizeFullName/ValidateInterests` | 基线 `updateUsername/updateFullName` zod 与 `users.interests varchar(64)[]` |
| email/phone 空白归一为 SQL NULL；非空保持原值；username 冲突、email/phone 冲突在写前预检 + DB 唯一约束兜底 | `checkProfileUniqueFields` + `UpdateUserProfile` | 基线 `UserModel.normalizeUniqueUserFields`、`updateUsername` CONFLICT |
| 三态 patch：`store.Optional[*T]` 未设置=不改、Set+nil=清 NULL、Set+值=写入；`interests` 空数组与 NULL 分开；JSON patch 空值为清 NULL | `UpdateUserProfile` / `auth_handler` patch 转换 | proto patch 设计 |
| accounts：accountId/providerId 必填；token/hash 仅写入；id 缺省由 store 生成 | `CreateUserAccount/UpdateUserAccount` | `public.accounts` schema |
| sessions：token 必填唯一、expiresAt 必填；`Expired` 由 clock 计算（`expires_at <= now`）；更新 token/expiresAt 不可空 | `Create/Update/Get/ListAuthSessions` | `auth_sessions` NOT NULL/UNIQUE |
| verifications：因表无 user_id，创建/读取/更新/消费用 `core.VerificationOwnedBy(identifier,value,userID,email)` 校验；Create/Update 跨 owner → FORBIDDEN，Get/Update/Delete/Consume 对非本人按 NotFound/false/nil 处理 | `auth_credentials.go` + `core.VerificationOwnedBy` | 见缺口说明 |
| verifications consume：guard 在 store 事务锁内执行，非本人不删行；过期行删除但返回 nil；同一 identifier 的所有行被原子删除 | `VerificationStore.Consume` + `ConsumeUserVerification` | 对齐 Better Auth `consumeVerificationValue` |
| passkeys：`credentialID` 全局唯一，先 `CredentialExists` 预检再 DB 约束兜底；credentialID/publicKey 不可改 | `CreatePasskey/UpdatePasskey` | `passkey_credential_id_unique` |
| 2FA：Set 替换行并置 `users.two_factor_enabled=true`；Delete 清行置 false；secret/backupCodes 必填不回传 | `Get/Set/DeleteTwoFactor` | 基线 enable/disable 语义；缺 `verified` 列 |

### 6.3 错误映射

- 新增 `ErrorKindAlreadyExists`（`app/errors.go`）与 `IsAlreadyExists`；`mapAuthStoreError` 将 store 冲突 sentinels 映射为 ALREADY_EXISTS（如 `email already exists`、`username already exists`、`passkey` 冲突、`auth session token already exists`），外键违约为 FAILED_PRECONDITION（`referenced user does not exist`）。
- 参数/空 patch → BAD_REQUEST；缺失/非本人资源 → NOT_FOUND `"user profile not found"` / `"account not found"` / `"auth session not found"` / `"verification not found"` / `"passkey not found"`；未认证 → UNAUTHENTICATED；跨 owner verification 创建/改动 → FORBIDDEN；其余 store/DB 错误统一 INTERNAL 固定消息（cause 仅 Unwrap）。

### 6.4 真实 PG 测试与缺口

- `auth_service_test.go`（离线）：actor principal 矩阵、store sentinel → app error kind、profile 校验消息。
- `auth_service_pg_test.go`（真实 PG17）：资料 CRUD/归一/唯一冲突/三态清空、accounts CRUD/分页/外键、sessions 过期计算/隔离/撤销/清理、verifications owner guard/consume/过期/隔离、passkeys 与 2FA 状态同步。
- 缺口：未实现 OIDC/OAuth 授权服务器、WebAuthn 挑战/验签、登录回调 HTTP 路由、邮件/短信发送、用户头像文件存储；用户删除只删 `users` 行依赖 schema 级联，未复刻基线 `UserModel.deleteUser` 的 share-visitor/channel/transfer 业务清理；`normalized_email` 在 RPC 中只读、未自动随 email 归一；验证表无 user_id 的 owner 判定为启发式（见 store README）；accounts 的 `(provider_id, account_id)` 未新增唯一约束（schema 无此索引）。

## 7. OIDC / handoff / notification / push token 编排（L3 identity C，LOBE-749）

新增 `oauth_app_service.go`、`oauth_handoff_service.go`、`notification_service.go`、`push_token_service.go` 与共享 `data_access.go`：

- `OAuthAppService`：actor 必须为非匿名已验证 principal（BrowserSession/OIDC/APIKey/Internal）；personal 作用域写自己；workspace 模式读取要求活跃成员、所有写操作（Create/Update/SetEnabled/RotateSecret/Delete）要求活跃 `owner`/`admin`。`client_credentials` 客户端在重新启用或轮换 secret 时要求调用者是创建者（其他 admin 仍可按基线禁用/删除）。`CreateOauthApp` 组合 `device/web` 默认 grant、response_type、auth method、OIDC scopes、redirect URI 校验、logo/名称/描述校验；`issue_secret` 缺省 true 但仅 web 生效。`UpdateOauthApp` 校验非空 patch 与三态 clear；`Select` 按 `OIDC_ENABLE_API_SCOPES`（可由 `WithOAuthAppAPIScopesEnabled` 注入）校验 API scope。所有 plaintext secret 仅 Create 响应（一次）与 Rotate 响应出现一次。
- `OAuthHandoffService`：public 无 actor；负责参数规则、store 调用与 NotFound/AlreadyExists/InvalidArgument 映射；不把 payload 放进 create/exists/cleanup 结果。
- `NotificationService`：actor 必须有效；workspace 模式要求活跃成员；校验 category/cursor/limit/ids/channel/status，映射 store 的 dedupe/cascade 语义与错误。创建/删除/已读/归档/计数/delivery 全部在 actor scope 内。无实际通知发送与实时推送。
- `PushTokenService`：actor 必须是有效已验证 user（workspace 不参与 `push_tokens`）；应用 `core.ValidatePushTokenRegister`（含 Lobot APNs 规则）；`Unregister` 幂等返回成功，带 token 时由 store 精确匹配。
- `data_access.go`：`normalizeDataActor` 复用 `authorizeAuthActor`；`requireActiveWorkspaceMembership`/`requireWorkspaceAdminRole` 调用 `store.ActiveWorkspaceRole`；`mapIdentityDataStoreError` 将 store typed errors 映射为 `app.Error`（AlreadyExists/BadRequest/NotFound/FailedPrecondition/Forbidden/Unauthenticated/Internal）。

### 7.1 缺口

- 本切片未接入 `withScopedPermission` / `oauth_app:read|write` API key scope 守卫、workspace 审计日志、动态注册 token/`openPlatform` RPC；OIDC workspace 成员/管理员校验依赖本层直接查询 `workspace_members`。
- 未实现完整 OIDC 授权端点、回调路由、token 交换、PKCE/设备授权流程与 OIDC provider 持久化。
- 未实现邮件/短信/推送发送、APNs/FCM 集成、Lobot Live Activity 业务注册、notification 实时流或 retention worker；`NotificationStore` 的写入只影响数据库状态。

## 8. OAuth/OIDC 授权服务编排（L3 identity 域 D，LOBE-778）

新增 `oauth_server_service.go`（code/access/refresh/grant/consent）与 `oauth_server_flow_service.go`（interaction/session/device code），将 `store.OAuthServerStore` 包装为业务服务：

### 8.1 构造与选项

```go
svc := app.NewOAuthServerService(db,
    app.WithOAuthServerClock(now),
    app.WithOAuthServerHashSecrets(store.HashSecrets{Active: ..., Fallback: ...}),
    app.WithOAuthServerTokenGenerator(fn),
    app.WithOAuthServerUserCodeGenerator(fn),
)
```

`OAuthServerActor{UserID, WorkspaceID, PrincipalType}` 仅来自 `kernel.ActorContext`；每个 RPC 先 `normalizeDataActor`（非空用户 + 有效非匿名 principal，否则 UNAUTHENTICATED），workspace 非空时调用 `requireActiveWorkspaceMembership`（活跃成员否则 FORBIDDEN `"workspace membership required"`）。

### 8.2 规则与错误映射

- 输入经 `core` 校验（client_id/grant_id/code/token/interaction/session/device/user_code、expires_at 必填且严格晚于 clock、consent scopes 归一化）→ BAD_REQUEST；store 参数错误同样映射 BAD_REQUEST。
- `mapOAuthServerStoreError`：`ErrOAuthClientUnavailable → NotFound "oauth client not found"`；`ErrOAuthClientDisabled → FailedPrecondition "oauth client is disabled"`；`ErrOAuthArtifactNotFound → NotFound "<resource> not found"`；`ErrOAuthArtifactExpired → FailedPrecondition "<resource> expired"`；`ErrOAuthCodeReused → FailedPrecondition "authorization code already consumed"`；`ErrOAuthRefreshTokenReused → FailedPrecondition "refresh token reuse detected"`；device 状态错误分别为 `has not been approved` / `was denied` / `already approved` / `already consumed`；`ErrDataConflict → AlreadyExists "resource already exists"`；`ErrDataReferenceViolation → FailedPrecondition`；nil DB / 缺 `KEY_VAULTS_SECRET` / 其他 store/SQL 故障统一 INTERNAL 固定消息 `"internal error"`（cause 仅通过 Unwrap 保留）；context canceled/deadline 透传给 API 映射。
- 所有响应记录由 store 返回（`id` 为哈希），明文 code/token/device_code/user_code/interaction_id/session_id 仅存于 result/issue 字段供 API 一次性返回；`OAuthServerService` 不记录日志、不打印 struct。
- 缺口：不实现 OAuth/OIDC HTTP 端点、回调路由、token introspection 端点、JWT 密钥轮换、IDP 联邦、企业 SSO、动态客户端注册 token；interactions 无 user_id 表列，严格隔离仅依赖高熵 capability（app 仍要求认证 actor）；workspace 审计日志与 `withScopedPermission`/API key scope 守卫未接入。

### 8.3 测试

- `oauth_server_service_test.go`（离线）：actor 认证、各类非法输入（BAD_REQUEST）、nil DB/缺 secret 的固定 INTERNAL、全部 store sentinel → app ErrorKind/消息映射与 context 透传。
- 真实 PG 行为由 `store`/`api` 包真实 PG 测试覆盖（含 workspace 非成员 FORBIDDEN、跨用户/跨 workspace 冲突与撤销）。

## 9. Favorite + ResourceTransferRequest 编排（L3 identity 域 E，LOBE-785）

新增 `favorite_service.go` 与 `transfer_request_service.go`，把 `store.FavoriteStore` / `store.TransferRequestStore` 包装为 `FavoriteService` / `TransferRequestService`（各自 `*Actor` + `With*Clock`），业务规则复用 identity 读侧 `store.LoadPermissionContext` + `identity.EvaluatePermission` 与既有 `requireActiveWorkspaceMembership` / `normalizeDataActor`。

### 9.1 FavoriteService

- `FavoriteActor{UserID, WorkspaceID, PrincipalType}` 来自 `kernel.ActorContext`；`normalizeDataActor` 校验有效非匿名认证主体；personal（workspace 空）允许，workspace 模式要求活跃成员（`FORBIDDEN "workspace membership required"`）。store 固定 caller `user_id` 与 workspace scope，跨用户/跨 sidebar 永不可见。
- 校验：`type` 必须在 `FAVORITE_TYPES`（agent/dashboard/goal/group/library/page/project/route/task/topic）；`targetId` 非空 ≤2048；`path` 非空 ≤2048 且必须是站内绝对路径（以 `/` 开头，拒绝 `//` / `/\`）；`title` trim 后非空并按 code point 截断到 512（`FAVORITE_TITLE_MAX_LENGTH`，空标题 BAD_REQUEST）；`icon` 可空 ≤2048；`id` 必须 uuid；list `limit` 0/缺省=1000、显式 1..1000，`offset` ≥0。语义错误 `BAD_REQUEST`，store `ErrFavoriteLimitReached` 映射 `BAD_REQUEST "A sidebar holds at most 1000 favorites"`（对齐基线 tRPC BAD_REQUEST）。
- 方法：`AddFavorite`（幂等 upsert）、`RemoveFavorite`（按 id，幂等返回 deleted）、`RemoveFavoriteByTarget`（幂等）、`ListFavorites`（过滤+分页+total）、`CheckFavorite`、`CountFavorites`。基线 `reorder` / `update` / `sort_order` 重写不在本切片 RPC。

### 9.2 TransferRequestService

- 仅 workspace 模式：personal → `BAD_REQUEST "Resource transfer requests only apply inside a workspace"`；非活跃 workspace 成员 → `FORBIDDEN "workspace membership required"`。请求消息不含 caller id/workspace。
- 创建 `CreateTransferRequest`：`resource_type` 必须是 schema 五类之一；成员转移当前仅支持 `agent` / `agentGroup`（与基线 `TRANSFERABLE_TO_MEMBER_RESOURCE_TYPES` 一致），其他类型 → `BAD_REQUEST "Member transfer is not supported for <type> yet"`。资源权限通过读侧 loader + `ActionTransfer` 判定：缺失/软删/跨 workspace/非成员/他人 private(owner) 统一 `NOT_FOUND "Resource not found"`（不泄漏存在性/元数据），可见但无 transfer 权限 → `FORBIDDEN "You do not have permission to transfer this resource"`（creator 或 workspace primary owner 且具备 RBAC update 能力才允许，对齐 core 判定）。recipient 必须是活跃 workspace 成员且非 viewer，且不能是 initiator/当前 owner（`BAD_REQUEST`）；`previous_owner_id` 由服务端从资源行读取，绝不信任调用方。store 重复 pending 唯一冲突 → `ALREADY_EXISTS "A transfer request is already pending for this resource"`。
- 查询 `GetTransferRequest` / `ListTransferRequests`：仅 `initiator_id` 或 `recipient_id` 可见（非 party / 跨 workspace / 他人请求统一 `NOT_FOUND "Transfer request not found"`）；列表支持 `status` / `resource_type` 过滤、`limit` 1..100（缺省 50）、`offset` ≥0、返回 total；只返回请求行字段，不附加资源标题/头像等元数据（避免向 recipient 泄漏私有资源元数据）。
- `ApproveTransferRequest`：仅 recipient；调用前再次确认资源存在、未软删、属于同一 workspace 且 owner 仍等于 `previous_owner_id`（若为 primary owner 代转，还重新校验 initiator 当前仍具备 transfer 权限）；资源已变化/删除则条件取消该请求并返回 `FAILED_PRECONDITION "The resource changed since this request was created"`；过期 → `FAILED_PRECONDITION "This transfer request expired"`；已解决 → `FAILED_PRECONDITION "This transfer request was already resolved"`；审批事务内重新锁定 recipient 活跃成员身份与角色（removed → BAD_REQUEST `"The recipient is not an active member of this workspace"`，viewer → BAD_REQUEST `"The recipient cannot own resources in this workspace"`）。**批准只把请求状态翻为 `accepted`，不执行资源 ownership/history 重写**（跨知识库/项目复制/权限重写等迁移执行按任务范围留给域内另行处理，见缺口）。
- `RejectTransferRequest`（仅 recipient → declined）、`CancelTransferRequest`（仅 initiator → cancelled）；越权调用者统一 NotFound 防探测；过期/已解决映射同 Approve。store 的 `InvalidateForResources` 供后续资源删除/迁出钩子调用。

### 9.3 错误映射补充

- `mapFavoriteStoreError` 与 `mapTransferStoreError` 先处理各自 sentinel，再复用 `mapIdentityDataStoreError`：InvalidArgument → BAD_REQUEST（保留 store 校验消息）、NotFound → NOT_FOUND、AlreadyExists → ALREADY_EXISTS、FailedPrecondition → FAILED_PRECONDITION、内部/未知错误固定 `INTERNAL "internal error"`（不泄漏 SQL/cause）。
- 缺口：无通知/邮件发送、无后台过期清理 worker（lazy expiry）、无审计/事件、未接入 `withScopedPermission`/API key scope；`Approve` 不执行实际资源移交故资源 owner 保持不变；仅 agent/agentGroup 可发起；favorite 未暴露 reorder/update。


## 10. LOBE-825 生命周期收尾

- `TransferRequestService.ApproveTransferRequest` 不再在 app 层先读后审批，而是调用 `store.TransferRequestStore.Approve` 在单事务内完成复核、资源 owner 迁移、请求状态迁移与通知 settle；新增 sentinel 映射：资源变化 `FAILED_PRECONDITION "The resource changed since this request was created"`、代转权限变化 `FAILED_PRECONDITION "The initiator's authority changed since this request was created"`、share/owned group/pending job/hidden member 等 guard 失败映射固定安全消息，未知存储故障继续固定 `INTERNAL "internal error"`。
- `FavoriteService` 新增 `ReorderFavorites`（≤1000 uuid、未列出项保留顶部顺序）与 `UpdateFavorite`（path/title/icon 三态、空 patch 拒绝、跨用户/缺失 NotFound）。
- `AuthService.DeleteUserProfile` 通过 `store.UserProfileStore.Delete` 执行基线账户删除清理与级联；`ErrAuthPendingTransfer` 映射 `FAILED_PRECONDITION "account deletion is blocked by a pending transfer"`。
- `OAuthServerService.CleanupExpiredOAuthArtifacts` 调用 `store.OAuthServerStore.CleanupExpired`，返回各表清理计数。
