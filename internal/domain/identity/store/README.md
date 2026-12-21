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

## 7. API Key 持久化（L3 identity API Key）

在 identity store 同目录新增 `api_key_hash.go`、`api_key_records.go`、`api_key_store.go` 与真实 PG 测试 `api_key_store_test.go` / `api_key_hash_test.go`。不改既有 loader/writer/session 查询。基线依据为冻结基线 `5270b46b30a` 的 `packages/database/src/models/apiKey.ts`、`packages/utils/src/apiKey.ts`、`packages/utils/src/server/apiKeyHash.ts`、`packages/const/src/apiKeyScope.ts` 与 `docs/development/native-migration-keyvaults.md`。

### 7.1 导出 API

```go
store := store.NewAPIKeyStore(db, store.APIKeyStoreOptions{
    UserID:       "user_1",
    WorkspaceID:  &wsID,        // nil/空白 = personal
    CanManageAll: false,        // app 层对 workspace owner/admin 置 true
    Clock:        func() time.Time { return now },
    // 测试/装配可选注入：Prefix、HashSecrets、GateKeeper、KeyGenerator、IDGenerator
})

created, err := store.Create(ctx, store.CreateAPIKeyParams{Name, ExpiresAt, Scopes}) // 一次性返回明文 Key
records, err := store.List(ctx)             // []APIKeyRecord（updated_at DESC，LEFT JOIN users creator）
rec, err := store.FindByID(ctx, id)         // 不可见/缺失 = (nil, nil)
rec, err := store.FindByKey(ctx, plaintext) // 格式非法 = (nil, nil)；按 key_hash 候选查可见行
valid, err := store.ValidateKey(ctx, plaintext) // 可见 && enabled && 未过期
updated, err := store.Update(ctx, id, store.UpdateAPIKeyParams{Name, Enabled, ExpiresAt, Scopes})
affected, err := store.Delete(ctx, id)
deleted, err := store.DeleteAll(ctx)        // 仅 mine（scope + user_id=caller）
agent, err := store.FindAgentForInboxKey(ctx, agentID)

admin, err := store.HasWorkspaceAdminAccess(ctx, db, userID, workspaceID)
```

哈希/格式辅助：

```go
const APIKeyPrefix = "sk-lh-" // API_KEY_PREFIX 默认值
const EnvKeyVaultsSecret = "KEY_VAULTS_SECRET"
const EnvKeyVaultsFallbackSecret = "KEY_VAULTS_FALLBACK_SECRET"
var ErrMissingKeyVaultsSecret = errors.New("identity/store: `KEY_VAULTS_SECRET` is required for API key hash calculation")

func HashSecretsFromEnv() HashSecrets
func HashAPIKeyWithSecret(apiKey, secret string) string
func APIKeyHash(apiKey string, secrets HashSecrets) (string, error)
func APIKeyHashCandidates(apiKey string, secrets HashSecrets) ([]string, error)
func APIKeySuffixLength(prefix string) int
func ValidateAPIKeyFormat(key, prefix string) bool
func GenerateAPIKey(prefix string) (string, error)
```

`UpdateAPIKeyParams` 复用 `Optional[T]` 三态：ExpiresAt/Scopes 未 Set 不改；Set 且 Value=nil 写 SQL NULL；Set 且非 nil 写入值。`Scopes` 指针 nil 表示 SQL NULL（full access），指向非 nil 空 slice 表示受限且无 scope。

### 7.2 基线与 schema 映射

| 项 | 真实 schema / 基线 | 本实现 |
| --- | --- | --- |
| 表 | `public.api_keys`（`db/schema.sql:1422-1436`：name/key/key_hash/enabled/scopes/expires_at/last_used_at/user_id/workspace_id/accessed_at/created_at/updated_at；唯一 `id`、`key`、`key_hash`，索引 user_id/workspace_id，FK users/workspaces ON DELETE CASCADE） | 只读/写元数据列；`key` 列只写加密值，`key_hash` 只写哈希，二者都不进入 `APIKeyRecord` 或错误文本 |
| 哈希 | `hashApiKeyWithSecret` = `HMAC-SHA-256(secret, apiKey)` 小写 hex（`packages/utils/src/server/apiKeyHash.ts:7-8`，HMAC-SHA256） | `HashAPIKeyWithSecret`；固定 Node 向量测试 `api_key_hash_test.go` |
| 哈希 secret 规则 | active 必填（空串抛错）；fallback `trim()` 非空且 `!== active` 才加入，顺序 `[active, fallback]`，使用未 trim 的原始 fallback；仅空白 active 按 JS truthy 保留原值，无 plain SHA-256 兜底（`apiKeyHash.ts:20-33`） | `APIKeyHash` 只用 active；`APIKeyHashCandidates` 完全同规则；缺失 active 返回 `ErrMissingKeyVaultsSecret`（不含值） |
| key 格式/生成 | `API_KEY_PREFIX` 默认 `sk-lh-`；目标总长 64，suffix 至少 32、最多 99-prefixBytes；legacy suffix 16 仍合法；suffix 仅 `[0-9a-z]`；拒绝采样均匀分布（`packages/utils/src/apiKey.ts`） | `GenerateAPIKey` / `ValidateAPIKeyFormat` / `APIKeySuffixLength` 逐项对齐；`sk-lh-` 下 suffix 58（总长 64） |
| 明文存储列 | `ApiKeyModel.createRecord` 用 KeyVaultsGateKeeper AES-GCM 加密后写 `key`（`apiKey.ts:60-79`） | `Create` 用 `internal/platform/crypto.KeyVaultsGateKeeper` 加密（默认从 env 构建，可注入），仅返回一次明文 |
| create | `ApiKeyModel.createWithPlaintext`：生成 key、active HMAC、加密、buildWorkspacePayload（userId + normalized workspaceId） | 同顺序；id 用 `kernel.NewNanoID(16)`（基线 `createNanoId(16)`），时间戳用注入时钟 UTC |
| 作用域 | `buildWorkspaceWhere`：personal `user_id=caller AND workspace_id IS NULL`；workspace `workspace_id=ws`；`manageable` 非管理员再加 `user_id=caller`；`mine` 永远 pin `user_id=caller`（`models/apiKey.ts:48-70`） | `manageablePredicate` / `minePredicate` 同口径；`CanManageAll` 对应 router 的 `canManageAll`（workspace owner/admin 由 app 层查询并注入） |
| list | `query` LEFT JOIN users 取 creator、按 updated_at DESC；`getApiKeys` 返回完整行（含解密后的 key） | `List` LEFT JOIN users 用 `COALESCE(NULLIF(full_name,''), NULLIF(username,''), NULLIF(email,''))` 作为 `Creator`，按 `updated_at DESC`；元数据响应不含明文/密文/哈希 |
| findByKey / validateKey | `findByKey` 先 `validateApiKeyFormat`（非法不查库），再按候选 hash 查 manageable 范围；`validateKey` 再检查 enabled 与 `now > expiresAt`（`apiKey.ts:13-25,173-190`） | `FindByKey` / `ValidateKey` 同语义；`expires_at` 等于 now 不算过期；无效格式返回 `(nil,nil)` 且不读 secret |
| update | `ApiKeyModel.update` SET 值并 `updatedAt = new Date()`，manageable 作用域（`apiKey.ts:192-205`） | `Update` 动态参数化 SET + `updated_at=clock().UTC()` + manageable 条件，RETURNING 元数据；空 patch 返回 `ErrEmptyAPIKeyUpdate` |
| delete / deleteAll | `delete` 按 id+manageable；`deleteAll` 按 mine 并 returning `{id,name,scopes}`（`apiKey.ts:93-115`） | `Delete` 返回 affected；`DeleteAll` 同 mine + returning id/name/scopes（无 key/hash） |
| `last_used_at` | verifier 异步调用 `updateLastUsed(id)`；本表已有列 | 该写入仍由 `internal/edge/authn/store.APIKeyStore.UpdateLastUsed` 承担；identity store 不重复实现，`List`/`Find` 读回 `LastUsedAt` |
| `scopes` 值语义 | NULL=full access（legacy），`['*']`=显式 full access，`[]`=受限无 scope | `decodeAPIKeyScopes` 保留 NULL→nil、`[]`→非 nil 空 slice、`null` JSON→nil；`encodeAPIKeyScopes` 对称 |

### 7.3 错误与安全边界

- `APIKeyRecord` / `CreatedAPIKey` 不包含 `key` 密文或 `key_hash`；store 日志为空，错误文本不拼接任何 key/secret/hash/绑定值。
- `apiKeyOperationError` 对底层数据库错误仅保留操作名和可选 SQLSTATE（如 `create api key failed (SQLSTATE 23505)`），不转发 pgx 的 Detail（唯一约束 Detail 可能含 `key_hash`）；`Unwrap()` 仍保留 cause 链供 `errors.Is`（`context.Canceled`/`DeadlineExceeded` 直接包装以保持可判定）。
- `ErrMissingKeyVaultsSecret` 只点名环境变量，不回显 secret；非法格式在读取 secret / 访问 DB 前短路。
- 所有 SQL 使用 `$n` 绑定参数；表名/列名/占位符仅为固定片段与整数。

### 7.4 与基线差异 / 缺口

1. **列表/详情不回传明文 key**：基线 `ApiKeyModel.query` 会为本人的行解密并返回 `key` 与 `keyDecryptionFailed`；本 store 的 `List`/`FindByKey`/`FindByID` 全部只返回元数据，明文只在 `Create` 返回一次。RPC 层同样如此；如 UI 需要「查看已存 key」需后续以显式权限与独立 RPC 再评估。
2. **Update 返回值**：基线 update 不 returning；本 store 返回更新后的元数据行（RPC 映射更完整），但仍有 manageable 与 app 层 creator 校验。
3. **时间戳来源**：create/update 显式写入注入时钟（UTC），基线 create 走 DB default/JS now()；列语义相同，便于确定性测试。
4. **没有 audit log / workspace settings 校验**：基线 router 会写 `workspace_audit_logs` 并读取 `workspaces.settings.apiKey.memberCreation`、`canUseWorkspaceApiKeys`；本层/store 不访问这两项，缺口记录在 `../app/README.md` 与 `../api/README.md`。
5. **没有 key 轮换写路径**：仅查询侧支持 active+fallback 双候选；新建 key 只用 active secret（与基线 `hashApiKey` 一致）；轮换旧 secret 无需改表。
6. **`HasWorkspaceAdminAccess`**：按 `workspace_members.deleted_at IS NULL` + join `workspaces` 判断原始 role 为 `owner`/`admin`（与基线 router 注入的 `workspaceRole` 管理权口径相同），不读取 per-workspace 自定义 RBAC 角色。

### 7.5 真实 PG 测试

复用 `main_test.go` 临时库（`lobe_native_identity_store_<pid>_<token>_main`，`migrate.Up`，结束 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`）：

- `api_key_hash_test.go`（离线）：Node/HMAC 固定向量（当前 58 suffix、legacy 16 suffix、fallback secret）、候选顺序/空白/去重/原始值/空白 active、无 SHA-256 兜底、env 读取、格式与生成长度边界与注入形状拒绝、超长 prefix 报错。
- `api_key_store_test.go`（真实 PG）：
  - `TestAPIKeyStorePersonalLifecycleAndHashes`：创建（明文一次性、DB 存密文与 HMAC hash、NULL/受限/`[]` scopes 映射、时间戳）、列表排序与 creator profile、FindByID/FindByKey/ValidateKey、malformed/unknown、跨用户隔离、fallback 轮换命中、过期/禁用/重新启用、Update 设置与清 NULL、空 patch、Delete、DeleteAll 仅删本人且保留他人、删除后校验失败。
  - `TestAPIKeyStoreErrorRedactionAndNilDB`：唯一 key_hash 冲突错误不含 plaintext/hash/secret；nil DB 全部 `ErrNilDB`；取消 context 传播。
  - `TestAPIKeyStoreWorkspaceScopeAndAdmin`：workspace 成员仅见本人、admin/owner `CanManageAll` 见全部同 workspace、跨 workspace 与 personal 隔离、DeleteAll mine-only、`HasWorkspaceAdminAccess` 活跃/角色/被移除/不存在矩阵。

## 8. Auth 认证资料 store（L3 identity Auth B，LOBE-739）

新增六个独立 store（与既有 Session/SessionGroup/APIKey store 并存，不改变其行为），覆盖 Better Auth 认证表：

| store | 真实表 | 列/语义对齐 | 文件 |
| --- | --- | --- | --- |
| `UserProfileStore` | `public.users` | `id/username/email/avatar/phone/first_name/last_name/full_name/is_onboarded/clerk_created_at/preference/created_at/updated_at/email_verified_at/accessed_at/email_verified/role/banned/ban_reason/ban_expires/two_factor_enabled/phone_number_verified/normalized_email/last_active_at/interests/onboarding/agent_onboarding`；JSONB 对象与 `text[]` 区分 NULL/空容器 | `user_profile_store.go` |
| `AccountStore` | `public.accounts` | `id/account_id/provider_id/scope/expires_at/...` 元数据；`access_token/refresh_token/id_token/password` 仅写不读（`Has*` 表达是否存在） | `account_store.go` |
| `AuthSessionStore` | `public.auth_sessions` | `id/token/expires_at/created_at/updated_at/ip_address/user_agent/impersonated_by`；`token` 只写不返回 | `auth_session_store.go` |
| `VerificationStore` | `public.verifications` | `id/identifier/value/expires_at/created_at/updated_at`；`value` 只在内部 consume/owner guard 使用 | `verification_store.go` |
| `PasskeyStore` | `public.passkey` | 引号驼峰列 `id,"userId","credentialID","publicKey",counter,"deviceType","backedUp",transports,aaguid,name,"createdAt"` | `passkey_store.go` |
| `TwoFactorStore` | `public.two_factor` + `users.two_factor_enabled` | `id/user_id/secret/backup_codes`；`secret/backup_codes` 只写不返回；`Set`/`Delete` 同事务更新 users 开关 | `two_factor_store.go` |

### 8.1 导出 API 摘要

- `NewUserProfileStore(db, AuthStoreOptions{UserID, Clock, IDGenerator})`：`Get/Ensure/Create/Update/Delete` + 全局唯一查询 `FindByEmail/FindByUsername/FindByPhone/FindByNormalizedEmail`。
- `NewAccountStore`：`List(PageOptions)/Get/Create/Update/Delete`。
- `NewAuthSessionStore`：`List/Get/Create/Update/Delete/DeleteAll/DeleteExpired` + `FindByToken`（token-addressed 查询，返回 session 元数据与 join 的 user ban 状态，不回显 token）。
- `NewVerificationStore`：`List/GetByID/FindByIdentifier/Create/Update/DeleteByID/DeleteByIdentifier/DeleteExpired/Consume`。
- `NewPasskeyStore`：`List/Get/CredentialExists/Create/Update/Delete`。
- `NewTwoFactorStore`：`Get/Set/Delete`。

`AuthStoreOptions` 统一 `UserID`、`Clock`（默认 `time.Now`）、`IDGenerator`（默认 12 位 Better Auth nanoid）。`AuthPageOptions` 默认 limit=50、上限 200，负数或超限返回 `ErrAuthInvalidArgument`。

### 8.2 作用域与安全边界

- **无 workspace 列**：六张表都没有 `workspace_id`。除显式全局查询（`FindBy*`、`FindByToken`、`CredentialExists`、verification 消费）外，所有读写强制 `user_id = opts.UserID`；`AuthActor.WorkspaceID` 不参与查询、不放大权限。`verifications` 没有 `user_id`，app 层用 `core.VerificationOwnedBy` 做 owner guard（见 `../app/README.md`）。
- **敏感列不回读**：账户 token/credential hash、会话 token、2FA secret/backup_codes 均不进入返回 record；`api` 只映射 `has_*`。验证 `value` 也不进入 proto。
- **SQL 不泄漏**：全部参数化 `$n`；`AuthError` 只携带 operation/kind/SQLSTATE/constraint，`Unwrap` 保留 cause 供日志；错误文本不包含 token/secret/email/phone/SQL/驱动消息。
- **唯一/冲突映射**：`users_pkey`→`ErrAuthUserIDTaken`，`users_email_unique`→`ErrAuthEmailTaken`，`users_username_unique`→`ErrAuthUsernameTaken`，`users_phone_unique`→`ErrAuthPhoneTaken`，`users_normalized_email_unique*`→`ErrAuthNormalizedEmailTaken`，`accounts_pkey`→`ErrAuthAccountIDTaken`，`auth_sessions_pkey/token`→`ErrAuthAuthSessionIDTaken/TokenTaken`，`verifications_pkey`→`ErrAuthVerificationIDTaken`，`passkey_pkey/credential_id_unique`→`ErrAuthPasskeyIDTaken/CredentialTaken`，`two_factor_pkey`→`ErrAuthTwoFactorIDTaken`；外键 `23503`→`ErrAuthReferenceViolation`。
- **事务边界**：`Ensure` 用 `ON CONFLICT DO NOTHING` 后回读；`UserProfileStore.Create/Update` 自动加 `created_at/updated_at/accessed_at/last_active_at`（clock UTC）；`TwoFactorStore.Set` 锁 users 行、删除旧 `two_factor`、插入新行并置 `two_factor_enabled=true` 同事务；`Delete` 删除所有本用户 2FA 行并置 false 同事务；`VerificationStore.Consume` 在事务内 `FOR UPDATE` 取最新行、guard 拒绝则回滚、接受则删除同 identifier 全部行并提交（过期行同样删除但返回 nil）。
- **时间边界**：会话/验证过期为 `expires_at <= clock`；`users.ban_expires == now` 视为 ban 已解除（与 edge authn 基线一致）；`DeleteExpired` 使用同一 `<=` 语义。
- **不造 schema**：`accounts` 基线没有 `(provider_id, account_id)` 唯一索引；`two_factor` 基线没有 Better Auth 的 `verified` 列；`users.phone_number` 已被基线迁移 0055 改名为 `phone`。本层不新增列/索引/表，只对齐真实 `db/schema.sql`。

### 8.3 真实 PG 测试

`main_test.go` 临时库前缀 `lobe_native_identity_store_*`，测试后 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`：

- `user_profile_store_test.go`：Ensure/Create/Update 三态清 NULL/JSONB/text[]/时间戳、唯一冲突与错误脱敏、跨用户隔离、Delete、nil DB 与取消 context。
- `account_store_test.go`：token/credential hash 落库不回读、分页/排序、三态更新、跨用户隔离、重复 ID 与外键映射、nil DB。
- `auth_session_store_test.go`：token 唯一/不回显、`FindByToken` 关联 user ban 状态、分页、删除过期仅本用户、跨用户隔离、nil DB。
- `verification_store_test.go`：owner 过滤与分页、uid/email/JSON 归属、更新、guarded/expired Consume 事务语义、按 id/identifier/expired 删除、nil DB。
- `passkey_store_test.go`：引号驼峰列 CRUD、全局 credential id 唯一、分页、跨用户隔离、外键、nil DB。
- `two_factor_store_test.go`：Get/Set/Delete、users 开关同步、隔离、参数校验、nil DB。

## 9. OIDC / OAuth handoff / Notification / Push token store（L3 identity C，LOBE-749）

新增文件：

- `oidc_store.go`：`OIDCClientStore`，覆盖 `public.oidc_clients` 的 Create/List/FindByID/Update/SetEnabled/RotateSecret/Delete。
- `oauth_handoff_store.go`：`OAuthHandoffStore`，覆盖 `public.oauth_handoffs` 的 Create/FetchAndConsume/Exists/CleanupExpired。
- `notification_store.go`：`NotificationStore`，覆盖 `public.notifications` 与 `public.notification_deliveries` 的列表/计数/已读/归档/创建/删除及 delivery 创建/状态更新/列表。
- `push_token_store.go`：`PushTokenStore`，覆盖 `public.push_tokens` 的 Register（upsert）与 Unregister。
- `workspace_access.go`：`ActiveWorkspaceRole(ctx, db, userID, workspaceID)`，按活跃 `workspace_members`（`deleted_at IS NULL` + workspace 存在）返回原始角色；供 app 层 workspace 读成员/写管理员守卫使用。
- `data_errors.go` / `data_support.go`：统一 typed data errors（冲突/外键/非法输入/未找到/数据库故障）与 JSON 辅助，不把 SQL 文本、绑定值、secret/payload 放入错误。

### 9.1 表 → store 行为与安全边界

| store | 真实表/关键列 | 规则 |
| --- | --- | --- |
| `OIDCClientStore` | `oidc_clients`；从不 SELECT `client_secret`，只计算 `has_secret` | 个人 `user_id=caller AND workspace_id IS NULL`；workspace `workspace_id=ws`（reads/writes 由 app 再做成员/管理员校验）；`Create` 生成 `lca_<24 nanoid>`，`IssueSecret` 时生成 32 字节 CSPRNG `lcs_<base64url>` 并用 `platform/crypto.KeyVaultsGateKeeper` AES-GCM 加密写 `client_secret`，明文只一次性返回；`List` 按 `created_at DESC, id DESC`；`Update` 仅 web 应用写 `redirect_uris`，三态清 NULL 描述/logo；`RotateSecret` 仅 `token_endpoint_auth_method LIKE 'client_secret%'`，返回新明文一次；`Delete` 在事务中删 `oidc_grants/oidc_refresh_tokens/oidc_access_tokens/oidc_device_codes/oidc_consents` 后删父行 |
| `OAuthHandoffStore` | `oauth_handoffs(id, client, payload, created_at)` | 无 user/workspace 列；同 `(id, client)` 重建幂等返回已有元数据，同 id 异 client 返回 `ErrOAuthHandoffIDTaken`；`FetchAndConsume` 用单条 `DELETE ... WHERE id/client AND created_at > now-5m RETURNING` 原子消费；`Exists` 同 TTL；`CleanupExpired` 删除 `created_at < now-5m` 的行并返回数量 |
| `NotificationStore` | `notifications`、`notification_deliveries` | 所有查询强制 `user_id=caller`，再按 nil workspace（`workspace_id IS NULL`）或 workspace id 过滤；列表仅 `is_archived=false`，支持 category/isRead/unreadOnly/复合 cursor（`created_at DESC, id DESC`，跨 scope cursor 忽略）；`Create` 使用 `ON CONFLICT (user_id, dedupe_key) DO NOTHING`，冲突返回 `(nil,false,nil)`，nil dedupe 可重复；`MarkAsRead` 最多 100；`Archive`/`Delete` 按 scope；delivery 创建/更新/列表均通过父 notification scope 校验，父不可见返回 `ErrDataNotFound`，删除父行依靠 FK cascade |
| `PushTokenStore` | `push_tokens` | 所有操作固定 `user_id=caller`；`Register` 按唯一索引 `(user_id, device_id)` upsert，刷新 token/元数据/last_seen_at 并保留 id/created_at；返回值结构体不包含 `expo_token`/`live_activity_push_to_start_token`；`Unregister` 可选匹配 `expo_token`，匹配后删除，未匹配或不存在返回 `false` |

`StoreDataError` 只携带 operation/kind/SQLSTATE/constraint；唯一冲突按 `oidc_clients_pkey`、`oauth_handoffs_pkey`、`notifications_pkey`、`notification_deliveries_pkey`、`push_tokens_pkey`、`idx_push_tokens_user_device` 分类，绝不拼接 SQL text 或 secret/token/payload。

### 9.2 真实 PG 测试

`main_test.go` 临时库前缀 `lobe_native_identity_store_*`，结束 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留，不触碰 `lobechat_test_hl`：

- `oidc_store_test.go`：个人 CRUD、secret 生成/加密/轮换、has_secret 不泄漏、web/device 区别、三态更新、list 排序、启用禁用、级联删除子表、workspace 隔离与 `ActiveWorkspaceRole` 矩阵。
- `oauth_handoff_store_test.go`：幂等重建、同 id 异 client 冲突、错误 client 不消费、一次性消费、5 分钟精确边界、cleanup 严格小于 cutoff。
- `notification_store_test.go`：创建/去重/列表过滤/复合 cursor/分页、计数、已读/归档/删除、delivery 状态三态 patch 与父 scope、跨用户/个人/workspace 隔离。
- `push_token_store_test.go`：注册/ upsert 保留 id/created_at、唯一索引 23505 约束验证、跨用户同 device、非法 APNs 环境、带/不带 token 注销与跨用户隔离。

### 9.3 缺口（本层）

- OIDC store 本身不执行 workspace 成员/管理员角色校验（由 app 层做）；`Delete` 按基线 `OidcClientModel.delete` 删除 5 张子表，**不**删除 `oidc_authorization_codes` 与 `oidc_sessions`（基线同口径，后续装配可按 OIDC provider 需求补齐）。
- `oidc_clients.client_secret` 仅有加密写入与轮换，不提供解密读取 API（OIDC token endpoint 不在本轮，后续 provider 需通过受控 decrypt 路径接入）。
- Notification 无 `countLinkedToTransfers`、无 retention cron、无实时事件/实际发送；delivery 仅持久化状态，不调用 Resend/APNs/FCM。
- Push token 无 APNs/FCM 投递、无 Live Activity 业务注册表（`push_live_activities` 不在本切片）、无公开未认证 unregister 路由。

## 10. OAuth/OIDC 授权服务持久化 store（L3 identity 域 D，LOBE-778）

新增 `oauth_server_errors.go`、`oauth_server_store.go`、`oauth_server_codes.go`、`oauth_server_grants.go`、`oauth_server_flow.go`，按真实 `db/schema.sql`（不改 schema/迁移）覆盖八张表：

| 表 | Store API | 关键规则 |
| --- | --- | --- |
| `oidc_authorization_codes` | `CreateAuthorizationCode` / `ConsumeAuthorizationCode` | `id = HMAC-SHA-256(code)`；一次性消费 `consumed_at`；过期 `ErrOAuthArtifactExpired`；已消费重放触发 `deleteOAuthArtifactsByGrantID`（按 grant 清 access/refresh/device/auth code）并返回 `ErrOAuthCodeReused`；错误 client/user 不消费 |
| `oidc_access_tokens` | `IssueAccessToken` / `ValidateAccessToken` / `RevokeAccessToken` | `id = HMAC(token)`；校验返回记录与 `active = 未过期 && consumed_at IS NULL`；撤销为 scoped DELETE，重复/越权返回 `false` |
| `oidc_refresh_tokens` | `IssueRefreshToken` / `ValidateRefreshToken` / `RotateRefreshToken` / `RevokeRefreshToken` | `id = HMAC(token)`；轮换事务内消费旧 token（首次 `consumed_at` 不移动）并签发同 user/client/grant/data 的新 token，可覆盖新 `expires_at`；180s grace 内重试允许，超 grace 触发 family 撤销并返回 `ErrOAuthRefreshTokenReused`（`IsOAuthRefreshTokenActive` 校验口径） |
| `oidc_grants` | `UpsertGrant` / `GetGrant` / `ListGrants` / `RevokeGrant` | grant id 随机 `lob_gr_`（非秘密）；`ON CONFLICT (id) ... WHERE user_id/client_id` 冲突返回 `ErrDataConflict` 不覆盖他人行；列表 `created_at DESC, id DESC`；`RevokeGrant` 事务删 grant + 依赖 artifacts（含未绑定 pending device codes） |
| `oidc_consents` | `GrantConsent` / `GetConsent` / `ListConsents` / `RevokeConsent` | `(user_id, client_id)` upsert，更新 scopes/expires_at/updated_at，保留 `created_at`/`accessed_at`；scopes 用 `text[]` 并以 `array_to_json` 读出；按 `created_at DESC, client_id ASC` 列表 |
| `oidc_interactions` | `CreateInteraction` / `GetInteraction` / `UpdateInteraction` / `DeleteInteraction` | 无 user/client 列：隔离依赖不可猜 capability（`id = HMAC(interaction_id)`）；过期 Get 返回 NotFound；Create 仅一次返回明文 id |
| `oidc_sessions` | `CreateOAuthSession` / `GetOAuthSession` / `UpdateOAuthSession` / `ListOAuthSessions` / `DeleteOAuthSession` | `id = HMAC(session_id)` 且固定 `user_id = actor`；文件无 workspace/client 列，按用户隔离；过期 Get NotFound，列表包含过期行（带 expires_at） |
| `oidc_device_codes` | `CreateDeviceCode` / `PollDeviceCode` / `ApproveDeviceCode` / `DenyDeviceCode` / `ConsumeDeviceCode` | `id = HMAC(device_code)`，`user_code = HMAC(user_code)`（`user_code` 列不存明文）；pending=`user_id NULL`；approve 绑定 actor；deny=`consumed_at` + user NULL；consume 仅批准且未过期且 user 匹配，重放触发 grant 撤销并返回 `ErrOAuthDeviceCodeReused`；状态由 `core.DeriveOAuthDeviceCodeStatus` 推导 |

### 10.1 哈希与 scope 安全边界

- 代码/令牌/设备码/用户码/interaction/session capability 仅存 **HMAC-SHA-256 lowercase hex**（`id`/`user_code` 列，64 字符），使用 `HashSecrets` 或环境 `KEY_VAULTS_SECRET`/`KEY_VAULTS_FALLBACK_SECRET`（复用 `api_key_hash.go` 规则）；查询按 active/fallback 候选哈希（支持密钥轮换）；明文只在 Create/Issue/Rotate/DeviceCreate 返回，读/校验/轮询/消费/审批响应和错误均不含明文；DB `data` jsonb 也只存调用方 payload。
- `OAuthServerStoreOptions{UserID, WorkspaceID}` 来自 actor；store 要求非空 UserID。客户端 scope：personal 要求 `workspace_id IS NULL AND (user_id = actor OR is_first_party = true)`；workspace 要求 `workspace_id = actor workspace`；禁用 (`enabled IS FALSE`) → `ErrOAuthClientDisabled`；confidential client (`token_endpoint_auth_method LIKE 'client_secret%'`) 未签发 secret → `ErrOAuthClientUnavailable`。写/发放/交互/设备审批要求“可用 client”，校验/撤销/列表过滤要求“in-scope client”（忽略 disabled）。
- 所有 artifact 查询额外带 `EXISTS (SELECT 1 FROM oidc_clients c WHERE c.id = client_id AND <scope>)` 且 `user_id = actor`；跨 client/user/workspace 返回 NotFound（`ErrOAuthArtifactNotFound` / `ErrOAuthClientUnavailable`），不消费/不修改；consents/grants 同样受 client scope 限制；sessions 固定 user；interactions 仅 capability 隔离（schema 无 user 列）。

### 10.2 事务、时序与错误

- 消费授权码、轮换 refresh token、撤销 grant、approve/deny/consume device code 均使用 `BeginTx` + `SELECT ... FOR UPDATE`；授权码/refresh/device 重放触发的 grant artifact 删除在消费事务内提交，原子生效。
- `expires_at <= now` 视为过期（精确边界测试）；refresh token grace 边界 `now == consumed_at+180s` 仍有效，`+1ns` 失效并触发 reuse。
- `StoreDataError` 仅带 operation/kind/SQLSTATE/constraint；新增 sentinels：`ErrOAuthClientUnavailable`、`ErrOAuthClientDisabled`、`ErrOAuthArtifactNotFound`、`ErrOAuthArtifactExpired`、`ErrOAuthCodeReused`、`ErrOAuthRefreshTokenReused`、`ErrOAuthDeviceCodeNotApproved/Denied/AlreadyApproved/Reused`；不携带 SQL、token、secret、payload。
- 缺口/差异：不实现 JWT 签名/密钥轮换、授权/令牌/设备 HTTP 端点、PKCE/动态注册；baseline adapter 的 180s refresh grace 仅保留“可重试/校验有效”语义，但 store 不存 successor 明文（轮换重试会签发新 token 而非返回同一明文）；interactions/sessions 无 workspace 列故不做 workspace 过滤；无过期数据清理 RPC（仅在读/消费时过期检查）。

### 10.3 真实 PG 测试

`main_test.go` 临时库 `lobe_native_identity_store_*`（迁移全部 Goose，结束 DROP + 残留检查，不触碰 `lobechat_test_hl`）：

- `oauth_server_store_test.go`：授权码/access token 生命周期与 hash 落库、过期/重放/跨 client/user；refresh 轮换、grace 精确边界、重用撤销、fallback hash；grants/consents upsert/冲突/级联/workspace 与 first-party client scope；interactions/sessions/device 全生命周期（poll 状态、approve/deny/consume/expiry/reuse）、跨用户/client/workspace；nil DB 与参数校验。运行 `go test -p 1 -count=1 ./internal/domain/identity/store`。

## 11. Favorite + ResourceTransferRequest store（L3 identity 域 E，LOBE-785）

新增 `favorite_store.go` 与 `transfer_request_store.go`（手写参数化 SQL，不改 schema / 不改 sqlc 查询；`data_errors.go` 增补 `resource_transfer_requests_pending_resource_unique → ErrTransferRequestAlreadyPending` 映射）。

### 11.1 表 → store 规则

| store | 表 | 关键规则 |
| --- | --- | --- |
| `FavoriteStore` | `user_favorites` | 每请求固定 `UserID` + `WorkspaceID`（nil = personal `workspace_id IS NULL`，非空 = 该 workspace）；`Add` 在事务内取 `pg_advisory_xact_lock(hashtext('user-favorites:<uid>:<ws|personal>'))` 后计数量/查同 target，新 target 且数量 ≥ `FavoriteLimit` (1000) 返回 `ErrFavoriteLimitReached`，否则以 `MIN(sort_order)-1` 插入；同 `(user_id, workspace_id, type, target_id)` 通过对应 partial unique index `ON CONFLICT DO UPDATE` 仅刷新 `path/title/icon/updated_at`，保留 `id/sort_order/created_at`（幂等）；`Remove` 校验 uuid 并按 scope 删除返回 `deleted`（不存在/越权 false）；`RemoveByTarget` 按 scope 删除；`List` 支持可选 type 过滤、`limit`（默认 1000，1..1000）、`offset`，按 `sort_order ASC, created_at ASC, id ASC`，返回 total；`Check` 可选返回行；`Count` 支持 type 过滤 |
| `TransferRequestStore` | `resource_transfer_requests` | 固定 `WorkspaceID`（非空）；`Create` 事务内先把同资源同 workspace 的超时 pending 行标为 `expired`，再插入 7 天 TTL 新行（`previous_owner_id` 默认 initiator）；唯一索引冲突映射 `ErrTransferRequestAlreadyPending`；`GetByID` / `GetByIDForUser`（仅 initiator/recipient）读时 lazy expiry：`pending` 且 `expires_at <= now` 条件更新为 `expired` 并写 `resolved_at`；`ListForUser` 先把调用者可见 scope 内超时 pending 标 expired，再按可选 `status/resource_type` 过滤、`limit`（默认 50，1..100，对齐 `PENDING_TRANSFER_LIST_LIMIT`）、`offset` 分页，按 `created_at DESC, id DESC` 返回 total；`Approve`/`Reject`/`Cancel` 在事务内 `SELECT ... FOR UPDATE` 锁行，校验 party（非 recipient/initiator 返回 `ErrTransferRequestNotFound` 防探测），过期 pending 提交 expired 后返回 `ErrTransferRequestExpired`，已过期返回 `ErrTransferRequestExpired`，非 pending 返回 `ErrTransferRequestNotPending`；`Approve` 额外锁定并要求 recipient 活跃成员且非 `viewer`（`ErrTransferRecipientIneligible` / `ErrTransferRecipientViewer`）；`InvalidateRequest` 条件撤销单条 pending；`InvalidateForResources` 批量撤销指定资源 pending；接收者/发起者账号删除由 FK `ON DELETE SET NULL` 置空，orphan pending（recipient_id NULL）不被 partial unique index 阻塞，也无法被审批 |

- 级联：`user_favorites` 随 `users` / `workspaces` 删除级联；`resource_transfer_requests` 随 `workspaces` 删除级联，`initiator_id/recipient_id/previous_owner_id` 随 `users` 删除置 NULL（审计行保留）。`workspace_id` 为空或 user id 为空、非法 type/status/uuid/limit/offset 返回 `ErrDataInvalidArgument`；nil db 返回 `ErrNilDB`。
- 资源 ownership/权限校验不在 store（由 app 通过 identity 读侧 `Loader` + `PermissionEvaluator` 完成）；store 只管理请求状态机与 scope 查询。

### 11.2 真实 PG 测试

复用 `main_test.go` 临时库 `lobe_native_identity_store_*`（结束 DROP + 残留检查，不触碰 `lobechat_test_hl`）：

- `favorite_store_test.go`：personal/workspace 同 target 隔离、幂等 upsert（id/sort_order/created_at 保留、updated_at 刷新）、排序/过滤/分页/total、Check/Count、跨用户/跨 scope 删除与幂等、workspace 级联、1000 上限与刷新不增长、非法输入/nil store。
- `transfer_request_store_test.go`：创建/默认 TTL/options、重复 pending 唯一冲突、party/跨 workspace 隔离、列表排序/过滤/分页、Reject/Cancel/Approve 状态迁移与越权 NotFound、重复迁移 `ErrTransferRequestNotPending`、removed/viewer recipient 审批拒绝、lazy expiry（读/列表/迁移）、过期后同资源重新创建、orphan recipient 不阻塞替换且不可审批、InvalidateRequest/InvalidateForResources、workspace 级联与 FK SET NULL。

运行：`go test -p 1 -count=1 ./internal/domain/identity/store`。


## 12. LOBE-825 生命周期 store 收尾

- `TransferRequestStore.Approve`（`transfer_request_approve.go`）：单事务锁请求/recipient membership/资源行，事务内 `LoadPermissionContextTx` 复核代转权限，执行 agent/agentGroup 归属迁移（chat_groups_agents、owned agents、cron/bot 禁用重归属、labels/account bindings/mounts/doc bindings/spaces 尽力迁移；private agent 解除他人 group/project/task），并 settle `notifications.metadata.transfer.requestId`；`transfer_request_notifications.go` 统一处理 expire/settle。新增 sentinel：`ErrTransferRequestStale`/`ErrTransferInitiatorStale`/`ErrTransferUnsupported`/`ErrTransferAgentOwnedByGroup`/`ErrTransferSharedBlocked`/`ErrTransferInProgress`/`ErrTransferCopyInProgress`/`ErrTransferGroupHiddenMember`。
- `FavoriteStore.Reorder` / `Update`：基线排序/局部更新语义，新增 `ErrDataNotFound` 表示跨 scope/缺失更新。
- `UserProfileStore.Delete`（`user_profile_delete.go`）：单事务账户清理与级联（pending transfer job 守卫 `ErrAuthPendingTransfer`、share-visitor topics、personal/agent channels、digest messages、personal pools/labels、project environments、OIDC client artifacts/sessions、verifications 启发式清理、users 级联）。
- `OIDCClientStore.Delete` 级联补齐 `oidc_authorization_codes`；`OAuthServerStore.CleanupExpired`（`oauth_server_cleanup.go`）按 actor scope 删除过期 OAuth/OIDC artifacts 并返回分表计数。
