# identity store（读侧）

本目录是 `identity` 限界上下文的只读数据装配层：从真实 PostgreSQL schema 读取资源元数据、`resource_permissions`、workspace 成员状态、RBAC 权限码与 public share 状态，填充 `identity.PermissionRequest`，再交给纯 `identity.PermissionEvaluator` 判定。core 不接触 I/O，本层不做权限判定。

写侧 5 个权限管理操作已在 `app/` + `store/writer.go` 实现（见 `../app/README.md`）；API（proto / tRPC / gRPC router）仍不在本目录范围。

## 1. 导出 API

```go
type LoadRequest struct {
    ActorUserID          string
    WorkspaceID          string // 空 = 个人/非 workspace 上下文
    CallerAgentVisibility identity.CallerAgentVisibility

    ResourceType identity.ResourceType
    ResourceID   string

    Action               identity.Action
    RequestedAccessLevel identity.AccessLevel

    ShareReference string // 非空 = 呈现了 public share（agent share id/slug；document share id/document id）
}

loader := store.NewLoader(db, store.WithClock(now)) // db 为 *sql.DB（pgx/v5/stdlib）
req, err := loader.LoadPermissionContext(ctx, loadReq)
decision := identity.EvaluatePermission(req)

// 便捷函数
req, err = store.LoadPermissionContext(ctx, db, loadReq)

// 直接查询有效 DB 权限码（user + workspace；空 workspace = 非 workspace 模式）
codes, err := loader.EffectivePermissionCodes(ctx, userID, workspaceID, at)
```

类型化错误：

- `ErrNilDB`：`Loader` 或 `*sql.DB` 为空。
- `ErrUnsupportedResourceType`：资源类型不在四类权限资源内。
- `ErrInvalidLoadRequest`：`ResourceID` 为空。
- `ErrResourceNotFound` 与 `*ResourceNotFoundError{ResourceType, ResourceID}`：资源行不存在。`errors.Is(err, store.ErrResourceNotFound)` / `errors.As(err, &notFound)` 可区分。
- 软删除资源**不是** not-found：loader 返回 `Resource.Deleted = true` 的请求，由 core 输出 `deny_resource_deleted`。
- 其他错误（连接、SQL、提交失败）统一 `fmt.Errorf("identity/store: ...: %w", err)` 包装，不匹配 not-found 哨兵。

## 2. 事务与一致快照

`LoadPermissionContext` 在单个只读事务里完成全部读取：

```go
tx, err := l.db.BeginTx(ctx, &sql.TxOptions{
    Isolation: sql.LevelRepeatableRead,
    ReadOnly:  true,
})
```

所有 sqlc 查询使用同一个 `Queries`（`New(tx)`），因此资源元数据、成员、RBAC、general access、collab grant、share 读取看到同一快照；结束时 `Commit`（读事务），路径异常时 `defer Rollback` 兜底。loader 不缓存、不写库。

时钟：`WithClock` 控制 RBAC `expires_at` 比较（默认 `time.Now`），SQL 使用传入的 `at_time`，因此过期边界（`expires_at == now` 视为过期，对齐 `expires_at > NOW()`）可确定性测试。

## 3. 查询清单与表/列映射

SQL 位于 `db/queries/identity/`，生成文件位于本目录 `*.sql.go`（`sqlc.yaml`，`schema: db/schema.sql`，`queries: db/queries/identity`，保留 `probe.sql`）。

### 3.1 `resources.sql`

| sqlc 查询 | 表 | 读取列 | 基线依据 |
| --- | --- | --- | --- |
| `GetAgentResourceMeta` | `public.agents` | `id, user_id, workspace_id, visibility, slug, virtual, is_deleted, deleted_at` | `apps/server/src/services/resourcePermission/index.ts:93-114`；`packages/database/src/schemas/agent.ts:37,82,110,113` |
| `GetAgentGroupResourceMeta` | `public.chat_groups` | `id, user_id, workspace_id, visibility, is_deleted, deleted_at` | 基线 `agentGroup -> chatGroups`：`apps/server/src/services/resourcePermission/index.ts:116-120`；`packages/database/src/schemas/chatGroup.ts:24,62` |
| `GetDocumentResourceMeta` | `public.documents` | `id, user_id, workspace_id, visibility, is_deleted, deleted_at` | `resourcePermission/index.ts:116-127`；`packages/database/src/schemas/file.ts:105,186` |
| `GetKnowledgeBaseResourceMeta` | `public.knowledge_bases` | `id, user_id, workspace_id, visibility, is_deleted, deleted_at` | `resourcePermission/index.ts:116-127`；`packages/database/src/schemas/file.ts:350,389` |

重要事实核对：

- `db/schema.sql` 中**没有 `agent_groups` 表**；基线 `agentGroup` 的元数据表是 `chat_groups`（`chatGroups`），本实现按真实 schema/基线映射。
- 四类资源均为 24 张回收站表之一。活跃行 `is_deleted` 为 `NULL`（或 `false`），读取铁律是 `is_deleted IS NOT TRUE`；`is_deleted = false` 会漏掉所有 NULL 活跃行。依据：`packages/database/src/utils/softDelete.ts:20`、`packages/database/src/schemas/_helpers.ts:36-39`、`docs/development/native-backend-baseline-decisions.md:226-240,400`。
- 为区分 not found / deleted / found，元数据查询不直接加 `notTrashed` 过滤，而是把 `is_deleted`/`deleted_at` 一并读回；loader 在 `is_deleted IS TRUE` 或 `deleted_at IS NOT NULL` 时标记 `Deleted=true`（与写侧 `trashStamp`/`restoreStamp` 双写不变量一致）。
- `agents` 额外保留 `slug` 与 `virtual` 作为 builtin 协作 agent 判定标记；`visibility` 映射 `identity.ResourceVisibility`，`workspace_id NULL` 映射空串（个人空间）。

### 3.2 `resource_permissions.sql`

| sqlc 查询 | 过滤条件 | 映射 |
| --- | --- | --- |
| `GetWorkspaceResourcePermissionLevel` | `workspace_id = $1 AND resource_type = $2 AND resource_id = $3 AND user_id IS NULL` | `PermissionRequest.GeneralAccess`；无行 = `nil`（core 走资源默认 `edit`） |
| `GetCollaboratorResourcePermissionLevel` | `workspace_id = $1 AND resource_type = $2 AND resource_id = $3 AND user_id = $4` | `PermissionRequest.CollaboratorGrant`；无行 = `nil` |

依据：`packages/database/src/schemas/resourcePermission.ts:113-188`（`userId IS NULL` 工作区级 vs 按成员 grant + 两个 partial unique index）、`packages/database/src/models/resourcePermission.ts:37-52,114-125`。

隔离规则由 SQL 强约束并通过真实库测试验证：

- 工作区级行只取 `user_id IS NULL`，按成员 grant 永远不会漏当 general access。
- 成员 grant 只取 `user_id = actor`，工作区级行不会被当作协作者授权。
- 查询同时带 `workspace_id` 作用域（取资源自身的 `workspace_id`）；其他 workspace 同名 resource_type/resource_id 行不会泄漏。
- 个人资源（`workspace_id IS NULL`）不查询该表。

### 3.3 `membership.sql`

`GetWorkspaceMembership`：

```sql
SELECT wm.role, wm.deleted_at, w.primary_owner_id
FROM workspace_members wm
JOIN workspaces w ON w.id = wm.workspace_id
WHERE wm.workspace_id = $1 AND wm.user_id = $2
LIMIT 1
```

依据：`packages/database/src/schemas/workspace.ts:58-92`、`packages/database/src/models/workspace.ts:20-41`、`docs/development/native-backend-baseline-decisions.md:234,280`。

状态映射：

| 数据库状态 | `WorkspaceMembership.State` | 说明 |
| --- | --- | --- |
| 行存在且 `deleted_at IS NULL` | `active` | 填 `RawRole`、`IsPrimaryOwner = (workspaces.primary_owner_id == actor)` |
| 行存在且 `deleted_at IS NOT NULL` | `removed` | 成员 tombstone；保留原始 role 供诊断，core 直接 `deny_workspace_member_removed` |
| 无行（或 actor 为空） | `non_member` | core 返回 `deny_not_workspace_member` |
| `WorkspaceID` 为空（个人/非 workspace 上下文） | `none` | 不查询成员/RBAC；个人空间所有权判定由 core 按 `ResourceMeta.WorkspaceID == ""` 处理 |

`WorkspaceMembership.NormalizedRole()` 由 core 依据 `RawRole` + `IsPrimaryOwner` 归一化；非 primary 的 `owner` 标签降为 `workspace_admin`（`models/rbac.ts:164-185`）。

### 3.4 `rbac.sql`

`ListEffectivePermissionCodes(user_id, workspace_id, at_time)`：

```sql
rbac_user_roles ur
JOIN rbac_roles r ON r.id = ur.role_id
JOIN rbac_role_permissions rp ON rp.role_id = r.id
JOIN rbac_permissions p ON p.id = rp.permission_id
WHERE ur.user_id = $1
  AND ($2 = '' OR ur.workspace_id IS NULL)
  AND r.is_active = true
  AND p.is_active = true
  AND (ur.expires_at IS NULL OR ur.expires_at > $3)
```

- 过滤 `rbac_roles.is_active`、`rbac_permissions.is_active`、`expires_at`（NULL 永久，等值 now 已过期）。
- `DISTINCT` + `ORDER BY code COLLATE "C"` 保证去重与确定顺序。
- **workspace 作用域按基线口径**：`workspace_id` 非空时只读全局授权 `rbac_user_roles.workspace_id IS NULL`（`models/rbac.ts:23-27,62-96`，`getUserPermissions({workspaceId})` 同口径 `:229-280`）；`workspace_id` 为空（非 workspace 模式）时不限制 assignment 的 workspace。任务文字中的“null 或当前 workspace”与基线实现不一致；基线明确忽略 per-workspace 自定义授权行（core `core/README.md` §9.3 同结论），故此处以基线为准并用测试锁定。
- 成员状态非 active（removed / non-member）时 loader 不解析任何权限码，对齐 `apps/server/src/services/workspacePermission/index.ts:57-88`。
- 活跃成员：`ListEffectivePermissionCodes` 结果封成 `identity.PermissionGrant`（SQL 已过滤 active/expiry，标记为 active）交给 `identity.ResolveWorkspacePermissionCodes`，与内置角色矩阵并集并去重，避免在 store 重复实现角色矩阵。

### 3.5 `shares.sql`

| sqlc 查询 | 表/列 | 说明 |
| --- | --- | --- |
| `GetAgentShareByReference` | `agent_shares(id, agent_id, visibility, share_config->>'slug')` + `agent_share_grants(share_id, user_id, revoked_at)` | 按 share id 或 slug（大小写不敏感）查找；`CASE`/`EXISTS` 计算 `card_grant_active`（`revoked_at IS NULL`） |
| `GetDocumentShareByReference` | `document_shares(id, document_id, visibility, permission)` | 按 share id 或 document id 查找 |

依据：`packages/database/src/schemas/agentShare.ts:187-214,226-252`、`packages/database/src/schemas/documentShare.ts:8-31`、`packages/database/src/utils/agentShareAdmits.ts:11-22`、`packages/database/src/models/agentShare/index.ts:967-1087`、`packages/database/src/models/documentShare.ts:153-185`。

映射到 `identity.PublicShareState`：

- `ShareReference` 为空 → `Share=nil`（走普通 workspace/个人权限路径）。
- 非空 → `Presented=true`；`Found` = share 行存在；`TokenMatches` = share 行的 `agent_id`/`document_id` 等于当前资源 ID；`Visibility`/`Permission` 来自表字段；agent card share 的 `CardGrantActive` 来自未撤销 grant 行。
- `agentGroup` / `knowledgeBase` 无 share 表：`Presented=true`，其余零值，core 先按类型返回 `deny_share_not_supported`。

**share 缺口（如实记录，未造表/未改 schema）**：

1. 四类资源均没有 `share token/hash` 列；loader 以外部传入的 `ShareReference`（agent share id/slug 或 document share id/document_id）查询，并只做“绑定到当前资源”校验（`TokenMatches`）。真正的 token 校验/轮换/哈希比较需后续 share 域或写侧支持。
2. `agent_shares` / `document_shares` 均没有 `expires_at` 或 share 行级撤销列，因此 `PublicShareState.Expired`、`Revoked` 恒为 `false`；agent 卡片 grant 的 `agent_share_grants.revoked_at` 反映为 `CardGrantActive=false`（core 返回 `deny_share_card_grant_required`）。
3. `agentGroup` / `knowledgeBase` 没有 share 表，无法加载 share 状态。
4. 基线 `DocumentShareModel.findByDocumentIdWithAccessCheck` 未过滤 `documents.is_deleted`；core 统一先判 `deny_resource_deleted`，loader 的 share 查询不绕过资源元数据软删除状态。

## 4. 集成测试（真实 PG17，不 skip）

`main_test.go` 的 `TestMain`：

1. 连接本地 PG17（`lobe-postgres`，支持 `LOBE_NATIVE_TEST_POSTGRES_DSN` / `POSTGRES_PASSWORD` / 容器密码自动获取），校验 `server_version_num >= 170000`。
2. 创建唯一临时库 `lobe_native_identity_store_<pid>_<token>_main`（`TEMPLATE template0`）。
3. 通过 `internal/platform/postgres/migrate.Up` 应用全部 Goose 迁移（含 baseline 268 表 + River）。
4. 运行全部 store 测试；结束后关闭连接、`DROP DATABASE ... WITH (FORCE)`、并检查同一前缀无残留数据库，失败则测试进程退出码非 0。

测试文件：

- `loader_metadata_test.go`：四类资源元数据（含 `agentGroup -> chat_groups`）、软删除、not-found 类型化错误、个人空间、参数校验、DB 错误与 not-found 区分。
- `loader_permissions_test.go`：`user_id IS NULL` 工作区行 vs 成员 grant 隔离、跨 workspace 隔离、缺省默认值（无行 → nil → core 默认 `edit`）、collab 仅提升。
- `loader_membership_test.go`：active/removed/non-member、owner/admin/member/viewer 角色矩阵权限码、非 primary `owner` 降为 admin、个人空间上下文、workspace mismatch。
- `loader_rbac_test.go`：active/inactive 角色与权限、过期边界（=now / <now）、未来过期、workspace 作用域（全局 vs 当前/其他 workspace）、DISTINCT 去重、确定性排序、矩阵与 DB 授权并集。
- `loader_matrix_test.go`：loader → `identity.EvaluatePermission` 端到端矩阵（owner、成员 general access、协作 grant、viewer 能力上限、admin `:all`、私有资源、KB 倒置级别、非成员、被移除、软删除、workspace mismatch、personal、请求级别形式等）。
- `loader_share_test.go`：agent link/card/private、slug/id、grant 撤销、document share、非法 visibility、类型不匹配 token、无 share 表资源、无 share reference。

运行：

```bash
go test -count=1 ./internal/domain/identity/...
gofmt -l internal/domain/identity
go vet ./internal/domain/identity/...
golangci-lint run ./internal/domain/identity/...
go build ./...
```

## 5. 未覆盖（后续）

- 写侧剩余：`removeMemberGrants`（成员移除时跨资源撤销）、`removeAll`（资源删除/转移清理）、share 创建/撤销。5 操作写侧已实现见 `../app/README.md`。
- `api/` / `app/` 路由与授权错误映射（例如 private 资源对非创建者的 NOT_FOUND 防探测）、API key scope 交集。
- 每 workspace 自定义 RBAC 角色（基线 workspace 模式不读取 `rbac_user_roles.workspace_id = current` / `rbac_roles.workspace_id` 行）。
- share token 哈希/过期/撤销字段（当前 schema 不存在）。
- 个人空间完整 `PERSONAL_DEFAULT_PERMISSIONS` 权限码装配（core 个人路径基于所有权，不依赖权限码）。

## 6. Session / SessionGroup 持久化（L3-25）

在 identity store 同一目录新增 `session_records.go`、`session_store.go`、`session_group_store.go`，对齐基线 `SessionModel` 与 `SessionGroupModel`。不新增 proto/API/RPC，不改现有 loader/writer/权限表查询。

### 6.1 导出 API

```go
// SessionStore：per-request，UserID + WorkspaceID（nil/空白=个人）+ 可选 Clock
sessions := store.NewSessionStore(db, store.SessionStoreOptions{
    UserID: "user", WorkspaceID: &wsID, Clock: func() time.Time { return now },
})

sessions.Query(ctx, store.SessionQueryOptions{Current: 0, PageSize: 9999}) // []SessionWithRelations
sessions.FindByIdOrSlug(ctx, idOrSlug)        // *SessionDetail, 不可见/缺失=(nil,nil)
sessions.HasMoreThanN(ctx, n)                 // bool
sessions.Create(ctx, store.CreateSessionParams{ID, Type, Slug, Session, Config})
sessions.CreateInbox(ctx, config)             // 已存在时返回现有 inbox 行
sessions.Delete(ctx, id)                      // SessionDeleteResult{OrphanedAgentIDs, Count}
sessions.BatchDelete(ctx, ids)                // SessionDeleteResult
sessions.DeleteAll(ctx)                       // int64（删除的 session 行数）
sessions.DeleteEmptyShellsByIDs(ctx, ids)     // int64
sessions.Update(ctx, id, store.SessionUpdate) // *SessionRecord, 不可见=None

// SessionGroupStore：同 scope 模式
groups := store.NewSessionGroupStore(db, store.SessionGroupStoreOptions{UserID, WorkspaceID, Clock})
groups.Create(ctx, store.SessionGroupCreateInput{ID, Name, Sort, Visibility}) // *SessionGroupRecord
groups.Delete(ctx, id)                 // int64 affected
groups.DeleteAll(ctx)                  // int64 affected
groups.Query(ctx)                      // []SessionGroupRecord（sort ASC, created_at DESC）
groups.FindByID(ctx, id)               // *SessionGroupRecord, 不可见/缺失=(nil,nil)
groups.Update(ctx, id, store.SessionGroupUpdate{Name, Sort}) // int64 affected
groups.PublishToWorkspace(ctx, id)     // int64 affected，private 子项拒绝
groups.UpdateOrder(ctx, []store.SessionGroupSort) // 事务内逐条 update sort/updated_at
```

记录类型 `SessionRecord` / `SessionAgentRecord` / `SessionGroupRecord` 的 nullable 列用指针表达 SQL NULL；JSON 列解码为 map/slice（SQL NULL、JSON null、非对象 JSON → nil；空 JSON 对象/数组 → 空非 nil 容器）；`agents.opening_questions` 通过 `array_to_json(...)::text` 读取，保留 SQL NULL 与空数组的区别。

### 6.2 表 / schema / 基线依据

| 项 | 真实 schema | 基线 file:line |
| --- | --- | --- |
| `sessions`（无 `is_deleted`/`deleted_at`/`visibility`；slug 分别按个人/workspace 唯一） | `db/schema.sql:4457-4474`；`packages/database/src/schemas/session.ts:85-141` | `packages/database/src/models/session.ts:20-483` |
| `session_groups`（含 soft-delete 列 + `visibility`） | `db/schema.sql:4437-4454`；`schemas/session.ts:19-66` | `models/sessionGroup.ts:9-142` |
| `agents`（软删/visibility/JSON/模型字段） | `db/schema.sql:1278-1318` | `models/session.ts:175-306`（create 映射） |
| `agents_to_sessions`（链接表，无软删） | `db/schema.sql:1354-1359` | `models/session.ts:175-306,326-474` |
| `session_groups` FK `ON DELETE SET NULL` | `db/schema.sql:18486-18490,19454-19458,22118-22122` | `models/sessionGroup.ts:52-58` |
| workspace scope/visibility payload | `packages/database/src/utils/workspace.ts:88-210` | `buildWorkspaceWhere` / `buildWorkspacePayload` |

关键基线语义（已由真实 PG 测试锁定）：

- **scope**：`WorkspaceID` nil/空白 → 个人：`user_id = caller AND workspace_id IS NULL`；非空 → workspace：`workspace_id = ws`（sessions 无 visibility 过滤，任何同 workspace 调用方可见，对齐 `buildWorkspaceWhere`）。`session_groups` workspace 模式额外带 visibility：`NULL/public` 所有成员可见，`private`/`owner` 仅 `user_id = caller` 可见。session group 的所有 ownership 查询都带 `is_deleted IS NOT TRUE`。
- **sessions 软删/恢复**：`sessions` 自身没有回收站列；可见性由关联 agent 决定。`noTrashedAgent` = 没有任何关联 agent `is_deleted = true`；`visible` = `noTrashedAgent OR (type='group' AND 存在 live 关联 agent)`。有任意 trashed 关联 agent 的非 group shell 从读/写/计数隐藏；legacy group shell 只要还有 live agent 即可见，但读关联 agent 时过滤掉 trashed agent。把 agent 置 trashed 即隐藏 shell，恢复 agent（清 `is_deleted`/`deleted_at`）后 shell 重新可见。
- **写/删 ownership**：`Update` 用 `scope + visible`；`Delete`/`BatchDelete`/`DeleteAll` 解析目标用 `scope + noTrashedAgent`（存在任意 trashed 关联 agent 的 shell 不可删）。`Query` 默认 `current=0, pageSize=9999`，排除 `slug = 'inbox'`，按 `updated_at DESC`，`offset = current*pageSize`；`HasMoreThanN` 与基线一致**不**排除 inbox。
- **Create**：`type` 默认 `agent`；`group` 只插 sessions 行；`agent` 在一个事务内插入 `agents`（`agt_<12>`，config 映射：title/description/tags/avatar/backgroundColor/model/params/systemRole/provider/plugins/openingMessage/openingQuestions/tts/chatConfig/fewShots/editorData/marketIdentifier，默认 tags=`[]`、chatConfig/params/tts=`{}`、openingQuestions=`[]`、其余可空 JSON 为 NULL）、sessions（`ssn_<12>`）与 `agents_to_sessions`。非空 `Slug` 先在 bare scope（含 trash）探测，存在则返回已有 session。生成 id 前缀来自 `internal/kernel`（`ssn`/`sg`/`agt`）。
- **删除与孤儿 agent**：`Delete`/`BatchDelete` 先解析可写目标，删除调用方 ats scope 内的链接与 session，再 `clearOrphanAgents`：剩余链接查询**不**按 scope 过滤，孤儿列表返回给调用方，但 agents 仅在 `agents` scope 内删除（个人：`user_id + workspace_id IS NULL + is_deleted IS NOT TRUE`；workspace：`workspace_id + visibility 过滤 + is_deleted IS NOT TRUE`）。因此 workspace 成员删除包含他人 private agent 的 shell 会报告 orphan 但保留该 agent；`DeleteAll` 按基线会删除调用方 agents scope 内**全部** live agent（不仅是当前 session 关联的）。`DeleteEmptyShellsByIDs` 只删无 topics 且无 messages 引用的 scoped session。
- **Update**：sessions 显式 patch（slug/title/description/avatar/backgroundColor/type/groupId/clientId/pinned/updatedAt/accessedAt），不隐式 bump `updated_at`，空 patch 返回 `ErrEmptyUpdate`，不可见行返回 `(nil, nil)`；`session_groups` 只接受 `name`/`sort`（sort 可显式置 NULL），总是刷新 `updated_at`，返回 affected rows。
- **SessionGroup publish**：`PublishToWorkspace` 先统计该 group 下 `visibility='private'` 的 agents 与 chat_groups（基线不过滤软删行），任一 >0 返回 `*SessionGroupPublishError`（`errors.Is` → `ErrSessionGroupHasPrivateChildren`）；否则单向后置 `visibility='public'`，限定 ownership、`user_id = caller`、当前 `visibility='private'`。
- **SessionGroup 删除**：硬删除（基线无 softDelete/restore 方法）；`sessions.group_id`、`agents.session_group_id`、`chat_groups.group_id` 由 FK `ON DELETE SET NULL` 清理，测试已核验。
- **不存在的语义**：不可见/跨 scope/缺失 id 的读取返回 `(nil,nil)` 或空切片；`Update` 返回 `(nil,nil)`（单行）或 `affected=0`（group）；`Delete`/`DeleteAll`/`UpdateOrder` 的越权行静默 no-op；数据库错误统一 `fmt.Errorf("identity/store: ...: %w", err)`，不伪造 not-found。`nil db` 返回 `ErrNilDB`；取消 context 传播 `context.Canceled`。

### 6.3 与基线差异 / 缺口（如实记录）

1. **Slug 生成**：基线 `randomSlug()` 使用 `random-words` 英文词典两词拼接；Go store 用 crypto/rand 生成 `6字母-6字母` 小写 slug（形状为两段 `-` 连接，满足唯一索引与 NOT NULL），不依赖英文词表。显式提供 `Slug` 时完全沿用。
2. **CreateInbox 返回值**：基线已存在时返回 `undefined`；Go store 返回已有 inbox `*SessionRecord`（便于调用方拿到行），且未内置 `DEFAULT_AGENT_CONFIG` 合并（默认 config 由调用方传入，store 仅落库）。`inbox` 判定与 Query 排除一致。
3. **时间戳**：Go store 的 `Clock` 同时用于 created_at/updated_at/accessed_at（基线 sessions create 用 JS `new Date()` 而 accessed_at 走 DB default now()；session_groups 走 DB default）。仅影响测试确定性，列语义一致。
4. **排序 tie-break**：`FindByIdOrSlug` 取首个 live agent、`Query` 关联 agents 按 `agent_id` 排序（基线 left join 顺序未指定）；同 `updated_at` 的 session 排序、同 sort 的 group 由 created_at DESC 决定，与基线一致但同值最终顺序由 PG 决定。
5. **session left join session_groups**：基线 `query`/`findByIdOrSlug` 的 `leftJoin(sessionGroups)` 不带 group scope/软删过滤；本实现同样直接按 `group_id` 读取（软删 group 仍通过 session join 返回，测试已锁定）。
6. **Partial patch 列覆盖**：`SessionUpdate` 未开放 `id`/`user_id`/`workspace_id`/`created_at`（基线 `Partial<SessionItem>` 理论上可传，但属越权/主键改写）；`SessionGroupUpdate` 按基线只开放 name/sort；`clientId` 未纳入 group create（基线模型也不接受）。
7. **未扩写**：未实现 topic/message/agent 独立 store，仅按基线做链接/可见性/孤儿清理所必需的 SQL；未接入 proto/API/RPC、路由权限中间件与 trash/recovery 接口（基线这两个 model 也没有 restore 方法）。`SessionStore`/`SessionGroupStore` 的 `SessionGroupCreateInput.ID` 为可选扩展（空值按基线生成 `sg_<12>`）。

### 6.4 新增真实 PG 测试

- `session_store_test.go`
  - `TestSessionStorePersonalScopeCRUDAndVisibility`：create（agent/group/slug probe/defaults/JSON 与 NULL 映射）、FindByIdOrSlug、Query 排序/分页/inbox 排除、HasMoreThanN、Update/clear 字段/空 patch、跨用户隔离、agent 软删隐藏与恢复。
  - `TestSessionStoreWorkspaceScopeAndAgentsIsolation`：workspace/personal 隔离、跨 workspace 不可见、空白 workspace 归一化个人、workspace agent visibility 对孤儿删除的影响。
  - `TestSessionStoreDeleteBatchDeleteDeleteAllAndEmptyShells`：单删/批量删/越权 no-op、共享 agent 非孤儿、孤儿 agent 删除、空 shell（topics/messages 保护）、DeleteAll scope。
  - `TestSessionStoreGroupShellVisibilityAndGroupJoin`：group shell live/trashed agent 规则、非 group 软删隐藏、无关联 shell、group join 与软删 group left join。
  - `TestSessionStoreNilDBAndCanceledContext`：nil db 全部方法 + 取消 context 的错误传播（session/group 两 store）。
- `session_group_store_test.go`
  - `TestSessionGroupStorePersonalScopeCRUDAndOrdering`：生成 id/默认值/NULL sort、Query 排序（sort ASC NULLS LAST, created_at DESC）、CRUD、跨用户隔离、显式清 NULL、UpdateOrder 事务与越权忽略、软删行过滤与 DeleteAll 保留软删行。
  - `TestSessionGroupStoreWorkspaceScopeAndPublish`：workspace visibility（public/private/owner）、成员共享管理、跨 workspace/personal/空白隔离、publish 单向/子项拒绝（private agents 与 private chat_groups）。
  - `TestSessionGroupStoreDeleteCascadeAndScope`：删除 group 触发 sessions/agents/chat_groups 外键 SET NULL、跨用户 Delete no-op、DeleteAll scope。

测试仍复用 `main_test.go` 临时库 harness（每个 run 建库、迁移、结束 `DROP DATABASE ... WITH (FORCE)` 并检查残留）。复跑命令：

```bash
go test -p 1 -count=1 ./internal/domain/identity/...
go vet ./internal/domain/identity/...
golangci-lint run ./internal/domain/identity/...
CGO_ENABLED=0 go build ./...
make gen-check
```
