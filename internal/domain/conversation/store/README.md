# conversation/store — Topic 持久化（L3-31）

本目录是 `conversation` 限界上下文的 PostgreSQL 存储层，基于主线
`c5936765c6e4840bff415bbdb9171a83a26fd0c3` 实现 Topic 的粗粒度读写能力，
覆盖基线 `TopicModel` 的主要操作并为后续 message / conversation 工作流打底。

- `TopicStore`：`public.topics` 的创建 / 批量创建、按 id 读取、更新、metadata 合并更新、
  `markRead`、硬删 / 批量删除 / 按 session/group/agent 批量删除 / deleteAll、软删、
  父子范围软删、restore、findTrashedByIDs、purge、列表查询（branch 优先级 / 过滤 / 排序 / 分页 / total）。
- `core/`：无 I/O 的纯规则（status / visibility 校验、sortBy 归一化、metadata 合并）。

本文件同时记录后续已交付的 Message / Thread / TopicShare / TopicComment / TopicDocument /
TrashService / Channel / ChannelOps / Meeting / Contacts 等持久化能力；`topicGoal` 等扩展表仍未实现。

## 1. 导出 API

```go
// core/topic.go
type TopicStatus string // active, running, waitingForHuman, scheduled, failed, completed, archived, unread
func IsValidTopicStatus(value string) bool
type TopicVisibility string // private, public
func IsValidTopicVisibility(value string) bool
type TopicQuerySortBy string // updatedAt, status
func NormalizeTopicQuerySortBy(value string) (TopicQuerySortBy, bool)
func MergeTopicMetadata(existing, patch map[string]any) map[string]any

// store/records.go
type Optional[T any] struct { Set bool; Value T }
func SetOptional[T any](value T) Optional[T]
func ClearOptional[T any]() Optional[T]

type TopicStoreOptions struct {
    UserID              string
    WorkspaceID         *string // nil 或空白 => personal；trim 后使用
    IncludeShareVisitor bool    // 默认 false，排除 sender_id IS NOT NULL
    Clock               func() time.Time
}

type TopicRecord struct {
    ID, UserID string
    SessionID, Title, ClientID, HistorySummary, GroupID, Content,
    AgentID, Trigger, Mode, Description, Status, Model, Provider,
    SenderID, WorkspaceID, ProjectID, ProjectWorkingDirectoryID,
    Visibility *string
    Favorite, IsDeleted *bool
    Metadata, Cost, Usage map[string]any
    EditorData any
    CompletedAt, DeletedAt *time.Time
    TotalCost *float64
    TotalInputTokens, TotalOutputTokens, TotalTokens *int64
    CreatedAt, UpdatedAt, AccessedAt time.Time
}
func (r *TopicRecord) SoftDeleted() bool

type CreateTopicInput struct { /* 见 records.go；所有可写列 */ }
type TopicUpdate struct { /* 每列 Optional[...]，ClearOptional 写 SQL NULL */ }
type SoftDeleteOptions struct { DeletedAt time.Time; RestrictToCreator bool }

type QueryTopicsParams struct {
    OpenedByTopicID *string
    OpenedByAgentIDs []string // nil=未提供；非 nil 空切片 => 仅 agent_id IS NULL
    AgentID, GroupID, ContainerID *string
    EditingAgentID, EditingGroupID *string
    IsInbox bool
    LegacySessionID *string
    OnlyMine bool
    Favorite *bool // 原生过滤扩展
    Statuses, ExcludeStatuses []string
    Triggers, IncludeTriggers, ExcludeTriggers []string
    SortBy string // "updatedAt"(默认) | "status"
    Current, PageSize int // Current 0-based；PageSize 0 => 9999
}
type QueryTopicsResult struct { Items []*TopicRecord; Total int64 }

const DefaultQueryPageSize = 9999

// store
func NewTopicStore(db *sql.DB, opts TopicStoreOptions) *TopicStore
func (s *TopicStore) Create(ctx context.Context, input CreateTopicInput) (*TopicRecord, error)
func (s *TopicStore) BatchCreate(ctx context.Context, inputs []CreateTopicInput) ([]*TopicRecord, error)
func (s *TopicStore) FindByID(ctx context.Context, id string) (*TopicRecord, error)
func (s *TopicStore) FindByIDs(ctx context.Context, ids []string) ([]*TopicRecord, error)
func (s *TopicStore) Update(ctx context.Context, id string, patch TopicUpdate) (*TopicRecord, error)
func (s *TopicStore) UpdateMetadata(ctx context.Context, id string, patch map[string]any) (*TopicRecord, error)
func (s *TopicStore) MarkRead(ctx context.Context, id string) (*TopicRecord, error)
func (s *TopicStore) Query(ctx context.Context, params QueryTopicsParams) (QueryTopicsResult, error)

func (s *TopicStore) Delete(ctx context.Context, id string) (int64, error)
func (s *TopicStore) BatchDelete(ctx context.Context, ids []string) (int64, error)
func (s *TopicStore) DeleteAll(ctx context.Context) (int64, error)
func (s *TopicStore) BatchDeleteBySessionID(ctx context.Context, sessionID *string, restrictToCreator bool) (int64, error)
func (s *TopicStore) BatchDeleteByGroupID(ctx context.Context, groupID *string, restrictToCreator bool) (int64, error)
func (s *TopicStore) BatchDeleteByAgentID(ctx context.Context, agentID string, restrictToCreator bool) (int64, error)

func (s *TopicStore) SoftDelete(ctx context.Context, ids []string, opts SoftDeleteOptions) ([]*TopicRecord, error)
func (s *TopicStore) SoftDeleteBySessionID(ctx context.Context, sessionID *string, opts SoftDeleteOptions) ([]*TopicRecord, error)
func (s *TopicStore) SoftDeleteByGroupID(ctx context.Context, groupID *string, opts SoftDeleteOptions) ([]*TopicRecord, error)
func (s *TopicStore) SoftDeleteAll(ctx context.Context, opts SoftDeleteOptions) ([]*TopicRecord, error)
func (s *TopicStore) Restore(ctx context.Context, ids []string) ([]*TopicRecord, error)
func (s *TopicStore) FindTrashedByIDs(ctx context.Context, ids []string) ([]*TopicRecord, error)
func (s *TopicStore) Purge(ctx context.Context, ids []string) ([]string, error)
```

`TopicStore` 构造后不可变，可并发使用；按请求构造，避免 `UserID` / `WorkspaceID` /
`IncludeShareVisitor` 跨请求泄漏。`Optional` 与 `knowledge/store`、`identity/store`、
`workspace/store` 的 patch 约定一致：`SetOptional` 写入值，`ClearOptional` 显式写
SQL NULL，未设置字段不进入 `UPDATE`。

## 2. Schema 与基线 file:line

基线来源：只读基线 `/home/hardy/Workspace/LobeHub/lobehub`（与主线
`c5936765c6e` 的这些路径无差异）。`db/schema.sql` 为 native 主线共用 schema。

| 对象 | 真实 PG schema（`db/schema.sql`） | 基线 Drizzle / 模型 / 工具 |
| --- | --- | --- |
| `topics` | `db/schema.sql:4907-4943`：`id` PK、`session_id`、`user_id NOT NULL`、`favorite boolean DEFAULT false`、`title`、`created_at/updated_at/accessed_at NOT NULL DEFAULT now()`、`client_id`、`history_summary`、`metadata jsonb`、`group_id`、`content`、`editor_data jsonb`、`agent_id`、`trigger`、`mode`、`description`、`status text`（无默认值，可 NULL）、`completed_at`、`total_cost numeric(20,6)`、`total_input/output/total_tokens bigint`、`cost/usage jsonb`、`model`、`provider`、`sender_id`、`workspace_id`、`deleted_at`、`is_deleted`、`project_id`、`project_working_directory_id uuid`、`visibility` | `packages/database/src/schemas/topic.ts:28-130`（列 `:30-102`，索引 `:104-129`）；`TopicModel` 构造与 `includeShareVisitor` `models/topic/index.ts:80-126` |
| PK / 唯一 / 索引 | `topics_pkey` `:8013-8017`；`topics_client_id_user_id_unique` `:15231`；`topics_agent_id_idx` `:15212`、`topics_created_at_idx` `:15238`、`topics_extract_status_gin_idx` `:15245`、`topics_group_id_idx` `:15252`、`topics_id_user_id_idx` `:15259`、`topics_model_idx` `:15266`、`topics_project_id_idx` `:15273`、`topics_project_working_directory_id_idx` `:15280`、`topics_provider_idx` `:15287`、`topics_sender_id_idx` `:15294`、`topics_session_id_idx` `:15301`、`topics_status_idx` `:15308`、`topics_trigger_idx` `:15315`、`topics_user_id_completed_at_idx` `:15322`、`topics_user_id_idx` `:15329`、`topics_workspace_id_idx` `:15336`、`topics_bm25_idx` `:15219` | `schemas/topic.ts:104-129` |
| FK | `agent_id -> agents(id) ON DELETE CASCADE` `:22761-22762`；`group_id -> chat_groups(id) CASCADE` `:22769-22770`；`project_id -> projects(id) SET NULL` `:22777-22778`；`project_working_directory_id -> project_working_directories(id) SET NULL` `:22785-22786`；`session_id -> sessions(id) CASCADE` `:22793-22794`；`user_id -> users(id) CASCADE` `:22801-22802`；`workspace_id -> workspaces(id) CASCADE` `:22809-22810`；反向引用 `messages/threads/topic_shares/topic_documents/...` CASCADE / SET NULL（如 `:21266`、`:22586`、`:22738`、`:22714`） | 基线删除依赖这些 FK 级联/置空（`models/topic/delete.ts:15-28`、`:100-112`） |
| ID 生成 | `topics.id` 无 DB 默认；基线写入 `idGenerator('topics')` = `tpc_` + 12 位 NanoID | `packages/database/src/utils/idGenerator.ts`；native `internal/kernel/ids.go` `NamespaceTopics` |
| 创建/读取 | `models/topic/create.ts:16-64` `create`（`user_id`/workspace payload、`agent/group/session || null`、metadata `withCurrentReasoningPin`/`withOwnedWorktreeClaim`、返回整行）；`:67-96` `batchInsert`（仅子集列） | `find.ts:42-51` `findById`、`:84-94` `findByIds` |
| 列表 | `models/topic/list.ts:112-557` `query`；状态排序 `:59-71`；排序 `:73-82`；分支 `openedByTopicId` `:230`、`groupId` `:300`、`agentId` `:379`、container fallback `:469` | `types/topic/topic.ts` `QueryTopicParams`、`TopicQuerySortBy` `:61` |
| 更新 | `models/topic/update.ts:91-168` `update`（整 patch 替换 metadata、model/provider 变更清 `reasoningConfig`、running 时写 `runStartedAt`、`project/agent` 写入触发 project agents 关联）；`:192-204` `markRead`；`:224-285` `updateMetadata`（行锁合并、不更新 `updated_at`、保留 ownedWorktrees/lastSettledOperationId、嵌套 `onboardingSession` 合并）；`:170-190` settleRunningStatus；`:287+` updateModelPin | `models/topic/update.ts:13-56` resolveConversationMode、`:58-79` metadata 保留逻辑 |
| 删除 | `models/topic/delete.ts:15-28` `deleteTopic`；`:30-51` / `:53-77` / `:79-96` 按 session/group/agent；`:100-112` `batchDelete`；`:114-129` `batchDeleteIncludingTrashed`；`:131-135` `deleteAll` | 全部使用 `ownership()` + `notShareVisitor()`，按 id/父级级联由 DB FK 完成 |
| 回收站 | `models/topic/trash.ts:20-38` `softDelete`（`trashStamp`）；`:40-56` / `:58-74` 按 session/group；`:76-124` 按 agent（含 inbox `agents.slug='inbox'` exists 分支）；`:126-147` by parents；`:149-159` `softDeleteAll`；`:161-169` `restore`；`:171-185` `findTrashedByIds`；`:187-199` `purge` | `models/topic/trash.ts:20-38` 已软删行不重复 stamp、子表不 stamp；`purge` 仅删 `is_deleted IS TRUE` 并依赖 FK 级联；`apps/server/src/services/trash/index.ts:208` `trashTopics` 由 `TrashService` 写 `trash_items` 并编排 handler/文件清理 |
| 作用域工具 | `packages/database/src/utils/workspace.ts:88-140` `buildWorkspaceWhere`；`:142-178` `buildScopeWhere`；`:136-140` `normalizeWorkspaceId`；`:198-207` `buildWorkspacePayload`；`utils/softDelete.ts:20` `notTrashed`、`:23` `isTrashed`、`:29` `trashStamp`、`:35` `restoreStamp`、`:38-45` `SoftDeleteOptions`；`utils/topicVisibility.ts:27-29` `notChannelTopic`；`utils/shareVisitor.ts:14-15` `notShareVisitorTopic` | `models/topic/context.ts:44-166`（`workspaceScope` `:67`、`trashScope` `:74`、`ownership` `:83`、`mine` `:98`、`notShareVisitor` `:115`） |
| 枚举 | `types/src/topic/topic.ts:924-933` `TOPIC_STATUSES`；`:37-38` `TOPIC_VISIBILITIES = ['private','public']`；`:61` `TopicQuerySortBy = 'updatedAt' | 'status'`；`:50` `TopicSortBy` | topics 无 CHECK 约束；status/visibility 由应用层/路由 schema 约束 |
| 路由 | `apps/server/src/routers/lambda/topic/create.ts:145` `createTopic`、`:33` `batchCreateTopics`；`remove.ts:17` `batchDelete`、`:83` `removeTopic`；`update.ts:27` `updateTopic`、`:86` `markTopicRead`、`:116` `updateTopicMetadata`；`queries.ts:115` `getTopics` | 路由层另有 `wsCompatProcedure`、RBAC `withScopedPermission`、workspace 行管理权限 `assertWorkspaceRowManageable`、会话目标 `assertCanUse/ViewConversationTargets`、share visitor guard、`resolveContext` 等，不在本 store 内 |

与 `topics` 相关的关键事实：

- `topics` 在 `TRASH_AWARE_TABLES` 中（`utils/workspace.ts:19-44`），普通作用域都附加
  `is_deleted IS NOT TRUE`：活跃行是 `NULL`（旧行/默认）或 `false`，只有 `is_deleted = true`
  才隐藏；仅 `deleted_at` 非空不算删除（`notTrashed` 文档 `utils/softDelete.ts:1-20`）。
- 软删是两列同步写：`deleted_at = <stamp>` + `is_deleted = true`；恢复清回
  `deleted_at = NULL` + `is_deleted = NULL`（不是 false）。
- `status` 没有 DB 默认值；普通 `create` 不传 status 时落库为 SQL NULL，列表排序把
  NULL 当作 `active` 优先级（`list.ts:59-71`）。`favorite` 有 DB 默认 `false`，本 store
  在 `Favorite == nil` 时显式写 `false`。
- `visibility` 没有默认值；`NULL` 表示跟随所属 agent/group 可见性，在 workspace 作用域
  中按 public 处理（`buildScopeWhere` `utils/workspace.ts:142-178`）。`private`/`owner`
  仅创建者可见；personal 模式忽略 visibility。
- `project_working_directory_id` 是 `uuid`；`total_cost` 是 `numeric(20,6)`，读取时 cast 成
  `double precision` 以匹配基线 `amountNumeric(..., mode:'number')`。

## 3. Scope、权限、软删与错误语义

### 3.1 作用域谓词

与基线 `buildWorkspaceWhere` + `TopicModelContext` 一致，所有作用域参数均参数化绑定：

- **personal**（`WorkspaceID == nil` 或 trim 后为空）：
  `user_id = caller AND workspace_id IS NULL`。
- **workspace**（`WorkspaceID` 非空）：
  `workspace_id = ws AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private','owner') AND user_id = caller))`。
  store 信任构造时传入的 `WorkspaceID`：workspace 成员资格/角色由 edge/identity 层验证，
  本层不做 workspace_members 校验（见缺口）。跨 workspace 隔离由 `workspace_id = ws`
  保证，personal 行不进入 workspace 查询，反之亦然。
- **trash-aware**：普通 `workspaceScope` 附加 `is_deleted IS NOT TRUE`；`trashScope`
  使用同一 visibility/workspace 条件但跳过 `is_deleted` 过滤，专用于 restore /
  `FindTrashedByIDs` / purge。
- **share visitor**：默认 `IncludeShareVisitor=false` 时，`ownership` / `trashScope` /
  `mine` 都附加 `sender_id IS NULL`，排除 agent-share visitor topics；构造时
  `IncludeShareVisitor=true` 才放开（基线 `TopicModelOptions.includeShareVisitor`）。
- **`mine`**：`workspaceScope(not trashed)` + `user_id = caller` +（未 opt-in 时）
  `sender_id IS NULL`；用于 `DeleteAll` / `SoftDeleteAll` / `restrictToCreator=true`。
- **missing / 不可见语义**：`FindByID`、`FindByIDs`、`Update`、`UpdateMetadata`、
  `MarkRead` 对不存在、越权、他人 private、跨 workspace、已软删或默认被排除的
  visitor 行返回 `(nil, nil)`，不返回 not-found 错误（与现有 store / 基线 `findById`
  返回 `undefined` 的惯例一致）。硬删 / 批量删除返回 `RowsAffected`；restore /
  softDelete / purge 返回实际改变 / 删除的行。

### 3.2 写入与关联

- `Create` 固定写入 `user_id = options.UserID`，`workspace_id = normalized(options.WorkspaceID)`；
  `id` 为空时生成 `tpc_<12>`；`created_at`/`updated_at`/`accessed_at` 使用 `Clock`。
  `agent_id` / `group_id` / `session_id` 的空串归一为 SQL NULL（基线 `create.ts:63-65`
  的 `|| null`）。`Status` 非 nil 时校验 `TOPIC_STATUSES`；`Visibility` 非 nil 时校验
  `private|public`。
- **关联校验（最小实现）**：`Create` / `Update` 对非空 `session_id`、`agent_id`、
  `group_id` 做存在性与范围校验，必须在调用者同一 personal/workspace 作用域可见，
  否则返回 `ErrReferenceViolation`（`Update` 校验失败不改行）。`sessions` 无
  visibility / 软删列：personal 要求 `user_id=caller AND workspace_id IS NULL`，
  workspace 要求 `workspace_id=ws`；`agents` / `chat_groups` 使用与 topics 相同的
  workspace + visibility + `is_deleted IS NOT TRUE` 作用域。`project_id` 与
  `project_working_directory_id` 仅依赖数据库 FK（缺行映射 `ErrReferenceViolation`，
  非法 uuid 映射 `ErrInvalidInput`）。`Create`/`BatchCreate` 在单个事务中完成校验与写入；
  `Update` 在事务中校验后更新；`BatchCreate` 任一失败整体回滚。
- **删除清理**：`Delete` / `BatchDelete` / `DeleteAll` 只删 `topics` 行，`messages`、
  `threads`、`topic_shares` 等子表及可能文件由 PostgreSQL `ON DELETE CASCADE / SET NULL`
  处理（测试覆盖 messages/threads 级联）；`Purge` 同样依赖 FK 级联。软删不写子表、
  不删除子表，子表随父 topic 在软删期间被基线查询隐藏、在 purge 时级联清除。
- **Update**：`Update` 总是设置 `updated_at = Clock()`（空 patch 也推进，与基线
  `update.ts:120` 一致），按字段写 `UPDATE ... RETURNING`，metadata 是整列替换；
  `UpdateMetadata` 在 `SELECT ... FOR UPDATE` 行锁下合并 metadata（保留未涉及键，
  `onboardingSession` 对象浅合并），**不**推进 `updated_at`（与基线
  `update.ts:224-285` 一致）。`MarkRead` 仅在 `status = 'unread'` 时改为 `active` 并
  推进 `updated_at`，否则返回 `(nil, nil)`。
- **model/provider/metadata 副作用**：基线 `update` 在 model/provider 变化时清除
  metadata `reasoningConfig`、status→running 时写 `runStartedAt`、并保留
  `ownedWorktrees`/`lastSettledOperationId`/丢弃 `conversationMode`；本实现未复制这些
  server-owned 元数据副作用（见缺口）。

### 3.3 Query（列表）

`Query` 对应 `TopicModel.query` 主要路径：

1. 公共条件：`ownership` + `notChannelTopic`（`trigger IS NULL OR trigger <> 'channel'`）。
2. 分支优先级：`OpenedByTopicID`（非空）> `GroupID`（非空）> `AgentID`（非空）>
   `ContainerID` fallback。
   - `OpenedByTopicID`：`metadata -> 'openedBy' ->> 'topicId' = $` 且
     `COALESCE(metadata -> 'openedBy' ->> 'detachedAt', '') = ''`（不使用 jsonb null test，
     遵守 `models/topic/index.ts` 的 pg_search 限制）；`OpenedByAgentIDs != nil` 时过滤
     `agent_id IS NULL OR IN (...)`（空非 nil 切片 => 仅 `agent_id IS NULL`）；同时
     `AgentID` 非空时追加 `agent_id = $`。
   - `GroupID`：`group_id = $`。
   - `AgentID`：`(agent_id = $agent OR (LegacySessionID 非空 AND agent_id IS NULL AND
     session_id = $legacy) OR (IsInbox AND session_id IS NULL AND group_id IS NULL AND
     agent_id IS NULL))`；`EditingAgentID`/`EditingGroupID` 只在该分支作为
     `metadata ->> 'editingAgentId'/'editingGroupId'` 追加。
   - fallback：`ContainerID` 非空匹配 `session_id = $ OR group_id = $`；nil / 空串匹配
     `session_id IS NULL AND group_id IS NULL`（基线 `matchContainer`）。
3. 过滤：`IncludeTriggers` 优先于 `ExcludeTriggers`；`Triggers` 正向；`ExcludeStatuses`
   保留 NULL status；`Statuses` 为原生正向扩展；`Favorite` 为原生过滤扩展；`OnlyMine`
   追加 `user_id = caller`。所有过滤都参与 `total` 与分页。
4. 排序：默认 `favorite DESC, updated_at DESC, id ASC`；`sortBy=status` 为
   `favorite DESC, <statusSortRank> ASC, updated_at DESC, id ASC`。rank 与基线一致：
   waitingForHuman(0)、failed(1)、unread(2)、running(3)、scheduled(4)、active/其它/NULL(5)、
   completed(6)、archived(7)。**差异**：基线使用 `COALESCE(最新 message.updated_at,
   topics.updated_at)` 作为 activity，并读取 `agent_operations` 的 live marker 将活跃
   运行提升到 rank 3；本层未接入 messages/agent_operations，改用 `topics.updated_at`，
   且无 live marker 分支。`id ASC` 是本层为确定性分页追加的 tie-breaker（基线未声明
   tie-breaker）。
5. 分页：`Current` 0-based、默认 0；`PageSize` 默认 9999（`PageSize==0` 取默认）；负值或
   未知 `SortBy` 返回 `ErrInvalidInput`。结果返回整行 `TopicRecord`（包含基线 slim
   per-branch projection 省略的列）；`Total` 是 LIMIT/OFFSET 前同条件计数。基线
   `withDetails` 的 firstUserMessage/messageCount 子查询不在范围内。

### 3.4 硬删 / 批量删除 / 软删 / 恢复 / 清除

- `Delete` / `BatchDelete`：`DELETE ... WHERE id IN (...) AND ownership`（等价基线
  `deleteTopic` / `batchDelete`，自动排除 trashed / visitor / 越权）。返回影响行数。
- `DeleteAll`：`DELETE ... WHERE mine`（基线 `deleteAll`，workspace 只删本人行、排除
  visitor 与已 trashed）。
- `BatchDeleteBySessionID` / `BatchDeleteByGroupID` / `BatchDeleteByAgentID`：分别按
  `session_id`（nil/空 => `session_id IS NULL`）、`group_id`、`agent_id` 过滤，
  再按 `restrictToCreator ? mine : ownership` 限定范围（基线 `delete.ts:30-98`）。
- `SoftDelete` / `SoftDeleteBySessionID` / `SoftDeleteByGroupID` / `SoftDeleteAll`：
  `UPDATE ... SET deleted_at = $stamp, is_deleted = true WHERE ... RETURNING`；只匹配
  live 行（`ownership`/`mine` 含 `is_deleted IS NOT TRUE`），已 trashed 行不重复 stamp
  且保留原 `deleted_at`；`RestrictToCreator=true` 使用 `mine`，否则 `ownership`。
  `SoftDeleteOptions.DeletedAt` 为零值时取 store `Clock`。**不**写 `trash_items` 注册表。
- `Restore`：`UPDATE ... SET deleted_at = NULL, is_deleted = NULL WHERE id IN (...) AND
  trashScope AND is_deleted IS TRUE RETURNING`；保留原 `updated_at`/字段；仅恢复
  trashScope 内（workspace + visibility + visitor 排除）的已软删行，已 live 行不动。
- `FindTrashedByIDs`：`SELECT ... WHERE id IN (...) AND trashScope AND is_deleted IS TRUE`；
  输入去重并保持输入顺序（原生扩展）。
- `Purge`：`DELETE ... WHERE id IN (...) AND trashScope AND is_deleted IS TRUE RETURNING id`；
  仅硬删已软删行（restore 竞争时安全），live 行不动；FK 级联由 PostgreSQL 执行。
- 空 id 输入在 `FindByIDs`、`BatchDelete`、`SoftDelete`、`Restore`、
  `FindTrashedByIDs`、`Purge`、`BatchCreate` 上不访问数据库（关闭连接池测试）。

### 3.5 错误映射

`conversation/store` 返回类型化错误且不暴露 SQL / 绑定值：

| 错误 | 触发 |
| --- | --- |
| `ErrNilDB` | store 为 nil 或 db 为 nil；所有方法在验证参数前返回 |
| `ErrInvalidInput` | 调用方校验失败（缺 user id、未知 status/visibility、未知 sortBy、负分页、JSON 编码失败）或 PG `23502/23514/22001/22003/22P02/22007/22008/22012`（含非法 uuid / 数值转换） |
| `ErrConflict` / `ErrClientIDConflict` / `ErrTopicIDConflict` | PG `23505` / `23P01`；约束 `topics_client_id_user_id_unique`、`topics_pkey` 追加具体 sentinel |
| `ErrReferenceViolation` | 关联校验未命中，或 PG `23503`（FK 缺行/越权） |
| `ErrDatabase` | 其它数据库错误 |
| `context.Canceled` / `context.DeadlineExceeded` | 上下文取消/超时原样包装，`errors.Is` 可判断 |

`*store.Error` 的 `Error()` 只输出操作名、分类、SQLSTATE、约束名；`Cause()` 保留原始
driver error 供诊断，不用于不可信输出。`errors.Is` 同时匹配 `ErrConflict` 与具体冲突
sentinel。

## 4. 基线差异与缺口

> 注：以下 1–7 条保留 L3-31 交付时的缺口记录；其中 TopicComment/TopicDocument（§8）、TopicAnalysis 与 Topic 其余查询（§14/§15）、TrashService 与统一跨域 TrashService（§9/§18）、edge/cmd 装配等已由后续任务补齐。当前实现以本文后续章节与 `internal/edge/assembly/README.md` 为准。

范围外/未实现（按基线能力列出，后续任务继续补齐）：

1. **其它表与 API**：`messages`（§6）、`threads` 与 `topic_shares`（§7）、`topic_comments`/`topic_documents`（§8）、`topic_analyses`（§14）已交付；`topic_goals` 仍未实现，`topic_analyses` 无基线 ConnectRPC（以域内 store/app 暴露）。
2. **TopicModel 其它方法**：`queryTopics`（recent/statuses feed）、`queryByKeyword`（BM25
   全文）、`queryRecent`、`rank`、`countTopics`、`getCronTopicsGroupedByCronJob`、
   `findByAgentAndDocumentTrigger`、`findRunInitiators`、`findByWebhookThread`、
   `findRecentByBotThread`、`findOwnersByIds`、`findShareVisitorTopicIds`、`listChildTopicAgentIds`、
   `queryBySender`/`countMessagesBySender`/`countShareVisitors`、`resolveConversationMode`、
   `settleRunningStatus`、`recomputeUsage`、`updateModelPin`、`settleRunningOperation`/
   `appendRunningOperationChild`/`patchRunningOperation`/`removeRunningOperationChild`/
   `updateRunningOperationAssistantMessage`/`takeRunningOperation`/`isRunningOperationAlive`、
   task-callback reservation、scheduledRun、memoryExtractor、ownedWorktree 系列。
3. **删除/回收站变体**：`batchDeleteIncludingTrashed`、`SoftDeleteByAgentID`（含 inbox
   exists 分支）、`SoftDeleteByParents` 未实现；`SoftDeleteBySessionID`/`GroupID` 已实现。
   **TrashService 编排**：已在 LOBE-764（conversation 5 类 roots）与 LOBE-824（统一跨域 TrashService）交付，写 `trash_items` 注册表、cascade/purge 与 registry prune；仍延后后台定时 sweep worker 与部分外部副作用清理。
4. **权限层**：不检查 workspace 成员/角色（Admin/Owner/Viewer）、RBAC resource
   permission、`assertWorkspaceRowManageable`、`assertCanUse/ViewConversationTargets`、
   `resolveContext` 的 agent/session 双向解析与 `topicParentsVisibleTo` /
   parent visibility 过滤；workspace 成员身份与 `WorkspaceID` 可信性由上层保证。因此
   workspace `Delete` / `BatchDelete` 在模型层与基线 `ownership()` 一致，可删可见的
   队友 public 行（路由层才做角色校验）。
5. **关联校验**：`session_id` / `agent_id` / `group_id` 做最小作用域存在校验；
   `project_id` / `project_working_directory_id` 仅靠 FK（不检查 project 可见性），
   且不执行基线 `create`/`update` 的 `joinTopicAgentsToProjects` best-effort 关联写入。
6. **元数据副作用**：`Update` 不复制基线 model/provider 变更清 `reasoningConfig`、
   `status='running'` 写 `runStartedAt`、保留 `ownedWorktrees` /
   `lastSettledOperationId`、丢弃 `conversationMode`；`UpdateMetadata` 保留嵌套
   `onboardingSession` 浅合并与通用 key 合并，但不处理 ownedWorktree claim /
   reasoning pin 迁移 / `onlyIf` 选项 / `status: 'running'` 选项。`Update` 不接受
   `runOperationId` 守卫。
7. **列表差异**：activity 用 `topics.updated_at`（无 messages 最新时间）；status rank
   无 `agent_operations` live marker 分支；无 `withDetails`（firstUserMessage /
   messageCount / description / cost / tokenUsage 计算）；返回整行而非基线分支裁剪
   projection；`Favorite` 与 `Statuses` 正向过滤为原生扩展；追加 `id ASC` tie-breaker；
   `PageSize` 上限 100 属于 API 层未在 store 强制。
8. **软删/回收站读取**：没有 `IncludeTrashed` 选项；回收站读取用独立
   `FindTrashedByIDs` / `Restore` / `Purge`。`DeleteAll`/`SoftDeleteAll` 只作用于
   `mine`（与基线一致），不包含 workspace 队友行。
9. **其它**：`BatchCreate` 与 `Create` 使用相同完整字段/校验（基线 `batchInsert` 只写
   子集列）；`FindByIDs`/`FindTrashedByIDs` 保持输入顺序并去重（基线未规定顺序）；
   `Purge` 返回删掉 id 的数据库顺序（未排序）。

## 5. 测试与门禁

真实 PG 测试位于本目录 `*_test.go`，使用临时数据库
`lobe_native_conversation_store_<pid>_<random>_main`：`TestMain` 创建临时库、执行
Goose 全量迁移、测试结束 `DROP DATABASE ... WITH (FORCE)` 并检查无同 prefix 残留；不触碰
`lobechat_test_hl`。若高并发/资源紧张出现 `SQLSTATE 53200`，串行 `-p 1` 复跑即可。

覆盖矩阵：

| 测试 | 覆盖 |
| --- | --- |
| `core/TestTopicStatusAndVisibilityValidation`、`TestNormalizeTopicQuerySortBy`、`TestMergeTopicMetadata` | 枚举校验、sort 归一化、metadata 合并及输入不变性 |
| `store/TestTopicStoreCreateFindUpdateRoundTrip` | 创建（全字段、自动 `tpc_` id、Clock 时间戳、默认 favorite=false/status=NULL）、按 id/ids 读取、更新（全字段、Clear NULL、空 patch 推进 updated_at）、`MarkRead`、`UpdateMetadata`（嵌套合并、不推进 updated_at）、不存在行返回 nil,nil |
| `store/TestTopicStoreJSONNullAndNULLRoundTrip` | SQL NULL vs JSON null vs 非对象 JSON vs `{}` 的 metadata/cost/usage/editorData 映射、nullable 指针 NULL |
| `store/TestTopicStoreCreateExplicitIDAndBatchCreate` | 显式 id、批量插入顺序/时间戳、失败批处理整体回滚 |
| `store/TestTopicStoreScopeIsolationPersonalAndWorkspace` | personal / workspace / 跨用户 / 跨 workspace / 他人 private / legacy owner / NULL visibility / 空白 workspace 归一 / deleted_at-only / `is_deleted` 三值 / share visitor 默认排除与 opt-in / FindByIDs 顺序去重 |
| `store/TestTopicStoreQueryDefaultOrderingAndFilters` | 默认 containerless 分支、favorite 排序与过滤、container session/group、agent + legacy + inbox、editing target、trigger include/exclude/triggers、statuses、ExcludeStatuses 保留 NULL、openedByTopicId 与 openedByAgentIds（nil / 空 / 列表 / 窄化 agent）、notChannelTopic |
| `store/TestTopicStoreQueryStatusSortAndPagination` | status 排序优先级（含 favorite 优先、NULL/未知 rank=5）、分页 total/offset/越界、负分页/未知 sort 错误 |
| `store/TestTopicStoreQueryWorkspaceScopeAndOnlyMine` | workspace 查询可见性（public/own private）、OnlyMine、visitor opt-in、personal/ws2/trashed/channel 排除 |
| `store/TestTopicStoreDeleteBatchDeleteAndCascade` | 跨用户/visitor/trashed 不删、硬删、幂等重复删、messages/threads 级联、BatchDelete、DeleteAll 仅本人 live |
| `store/TestTopicStoreWorkspaceDeleteAndBatchDeleteScopes` | workspace 删他人 private/跨空间/personal 被拒、队友 public 按基线 ownership 可删、BatchDelete、DeleteAll 仅 mine |
| `store/TestTopicStoreBatchDeleteByParent` | 按 session/group/agent 硬删、restrictToCreator 与全量、nil session 分支 |
| `store/TestTopicStoreSoftDeleteRestoreFindTrashedAndPurge` | 软删只匹配 live、已 trashed 不重 stamp、子表保留、FindTrashedByIDs、Restore 清两列、live 不动、Purge 仅删 trashed 并级联、空输入 |
| `store/TestTopicStoreBulkSoftDeleteRestrictAndVisibility` | workspace restrictToCreator、ownership 软删范围、SoftDeleteAll mine、restore 的 trashScope/visibility、SoftDeleteBySession/Group、跨用户 purge |
| `store/TestTopicStoreReferenceValidationAndErrorMapping` | 跨用户/跨空间/他人 private session、agent、group 拒绝；项目 FK 23503；非法 uuid 22P02；非法 enum；client_id/user 唯一冲突与 `topics_pkey` 唯一冲突；SQL/值不泄漏；typed Error 字段 |
| `store/TestTopicStoreNilDatabaseAllMethods`、`TestTopicStoreCanceledContext`、`TestTopicStoreEmptyInputsDoNotQuery` | nil db 与 nil receiver 全部方法 ErrNilDB；取消上下文传播；关闭连接池上空输入不查询 |

门禁命令（交付前全部通过；详见提交报告）：

```bash
go test -p 1 -count=1 ./internal/domain/conversation/...
go vet ./internal/domain/conversation/...
golangci-lint run ./internal/domain/conversation/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 14. Topic 剩余能力、Owned worktree 与 TopicAnalysis 持久化（LOBE-798）

### 14.1 基线映射与 schema

基线 `b1258adbb883ad7c4c02cef0f00a926326dab012`；实现覆盖
`apps/server/src/routers/lambda/topic/{queries,create,update,remove,operationReads,ownedWorktree}.ts`、
`packages/database/src/models/topic/{find,list,scheduledRun,runningOperation,ownedWorktree}.ts`、
`packages/database/src/models/agentOperation.ts`、`file.ts`、
`repositories/topic/{index,duplicate,move}.ts`、`repositories/topicImporter/index.ts`、
`services/topicReference/index.ts`、`services/worktreeCleanup/{index,receipt}.ts` 与
`models/topicAnalysis.ts`。

| 基线过程 | 原生实现 | 说明 |
| --- | --- | --- |
| `topic.countTopics` / `TopicModel.count` | `TopicStore.Count` | ownership + `notShareVisitor` + `notChannelTopic`；agent/container/startDate/endDate/range（RFC3339 或 `YYYY-MM-DD`，date-only end 覆盖整日；不可解析忽略如 dayjs） |
| `topic.hasTopics` | `TopicStore.Count` + `HasTopics` handler | 保留基线返回 `count === 0` 语义（`no_topics`） |
| `topic.hasTopicFiles` / `FileModel.hasFilesByTopicIds` | `TopicStore.HasTopicFiles` | `messages_files`→`messages`→`files`，caller user + files workspace/visibility/live scope |
| `topic.getMaxTaskDuration` / `AgentOperationModel.getMaxDurationSeconds` | `TopicStore.MaxTaskDuration` | agent_operations 当前 scope，started/completed 非空、created_at >= 一年前当日起点，`EXTRACT(EPOCH)` |
| `topic.rankTopics` / `TopicModel.rank` | `TopicStore.Rank` | visible live 非 channel topic，按消息计数降序（仅 >0），默认 10，handler 上限 50，`topics.id` tie-break |
| `topic.recentTopics` / `TopicModel.queryRecent` | `TopicStore.Recent` | 活动时间 `COALESCE(max message updated_at, topics.updated_at)`；agent/group/inbox 过滤；agent 头像/title/背景（inbox 兜底）；group 标题与成员头像；legacy session→agent 解析；runtime migration 未执行 |
| `topic.searchTopics` / `TopicModel.queryByKeyword` | `TopicStore.QueryByKeyword` | ParadeDB `pg_search` BM25：`topics.title @@@` + `messages.content @@@`（非 tool、非空白内容），scope 优先级 group>agent>container（显式 null container 匹配无 session/group），onlyMine；`sanitizeBm25Query` 去 boolean/hyphen→空格/48 词上限/Tantivy 转义；FTS candidate prefilter 未复制 |
| `topic.getTopicTranscript` / `MessageModel.queryTopicTranscript` | `TopicStore.QueryTopicTranscript` | 旧→新按 created_at,id；`message_plugins` tool_call_id/error 关联；usage 列空时回退 metadata.usage；tools 仅数组；total 为分页前计数；不按 thread 过滤（与基线一致） |
| `TopicReferenceService.findTopic` / `getTopicContext` | `TopicStore.FindViewableTopic` + `QueryTopicMessagesForContext` + `app.TopicReadService` | workspace 未命中回退 personal；historySummary 优先输出摘要，否则最后 30 条非空主消息 `# Topic` 格式 |
| `topic.getTopicTranscriptOperation` | `app.TopicReadService.GetTopicTranscriptOperation` + `TopicStore.FindAgentOperation`/`IsNamedInConversation` | 操作须 `PrincipalInternal` + `hetero:ingest` + operationID；校验 user/workspace/status=running；仅本会话或 user 主消息提及（bare 或 markdown `\_`，`^\w+$`）可达；thread 消息不计提及 |
| `topic.cloneTopic` / `forkTopic` / `TopicRepository.duplicate` | `TopicStore.DuplicateTopic` | 整 topic 或祖先前缀复制；copy 重置 usage/cost rollup、剥离 `credentialAllowances`/`credentialRequests`、client_id=null、metadata `copied` 标记、工具 id 重映射、plugin 复制并 clamp 255；消息时间按 copy 时刻单调递增；LOBE-829 起统一复制 `messages_files`/`message_translates`/`message_tts`/`message_queries`/`message_query_chunks`/`message_chunks`（源行按 `buildWorkspaceWhere` 作用域过滤，query/query_chunk 重映射 UUID，目标写 caller/workspace、client_id NULL） |
| `topic.branchTopicAtMessage` / `TopicRepository.branchAtMessage` | `TopicStore.BranchAtMessage` | 仅 user 边界；复制祖先链与链上 assistant 的 tool 子消息；保留 `conversationMode/boundDeviceId/heteroEffort/reasoningConfig/repos/workingDirectory/workingDirectoryConfig` 并写 `editedFrom`；校验并复制 message_groups（`mg_`+20 位 md5 确定性 id）并删除未引用组；tool id 为 `toolu_`+24 位 md5；边界消息替换 content/editor_data；LOBE-829 起 message 子表与 Clone/Fork 共用同一复制原语 |
| `topic.importTopic` / `TopicImporterRepo.importTopic` | `TopicStore.ImportTopic` | 支持消息数组与 `{version,messages,title}` ExportedTopic；过滤 system；角色/字段映射；无 parentId 信息时线性串联；tool 消息写 message_plugins；clamp apiName/identifier 255 |
| `topic.updateTopicModel` / `TopicModel.updateModelPin` | `TopicStore.UpdateModelPin` | 行锁；丢弃旧 `reasoningConfig`；应用 heteroEffort/heteroSpeed 与显式 reasoningConfig；写 model/provider/updated_at；LOBE-829 起在写入前经 `model/core.TranslateLegacyReasoningConfig` 做 per-model legacy effort key 迁移（模型卡 key 优先、单 key 迁移、冲突丢弃并保留 generic `reasoningEffort`，重复调用幂等） |
| `topic.batchMoveTopics` / `TopicRepository.batchMoveToAgent` | `TopicStore.BatchMoveToAgent` | 目标 agent scope 校验；事务更新 topics（agent_id、session_id=NULL、updated_at）、messages、threads；`project_agents` on-conflict-do-nothing 加入（镜像 joinTopicAgentsToProjects）；goal handoff 未实现 |
| `topic.cancelRateLimitContinuation` / `TopicModel.cancelRateLimitContinuation` | `TopicStore.CancelRateLimitContinuation` | 行锁；running→busy；非 scheduled 或 kind!=resume_after_rate_limit→unchanged；claim truthy→busy；否则清 `scheduledRun` 置 status=failed |
| `topic.settleRunningOperation` / `TopicModel.settleRunningOperation` | `TopicStore.SettleRunningOperation` | 先查 agent_operations 属主（他人→not_owner）；行锁 root/child 匹配；rejectInFlight 状态集合 `running/waiting_for_async_tool/waiting_for_client`；root 清 marker 写 lastSettledOperationId，仅 running 改状态；child 从 childOperations 移除；`corrected`（lastSettledOperationId 匹配+unread→active）与 `missing`/`conflict` |
| `topic.issueWorktreeReceipt` / `issueWorktreeReceipt` | `app.TopicWorktreeService.IssueReceipt` | `KEY_VAULTS_SECRET` HMAC-SHA256 base64url，domain `lobehub:owned-worktree:v1:<userId>:<nonce>`；无 secret 返回 nil |
| `topic.discardOwnedWorktree` / `keepOwnedWorktree` / `claimLocalWorktreeCleanups` / `reportOwnedWorktreeCleanup` / `restoreOwnedWorktree` | `app.TopicWorktreeService` + `TopicStore` owned-worktree 方法 | 行锁读写 `metadata.ownedWorktrees`；claim/keep/record/restore 状态机、`attestedOwnerToken` 常量时间校验并剥离 ownerNonce、pending/keptDirty/removed/failed/kept 迁移、stale 10 分钟 claim、live/other-topic in-use 守卫、branchMissing 回退 source 元数据与清理触发保留；设备 gateway 执行改为记录 `unreachable`→`pending(deviceOffline)`；restore 无 gateway 返回 `unreachable` / `needsLocal` |
| `TopicAnalysisModel`（`save`/`snapshotTopicUsage`/`findByTopic`/`findByTopicVersion`/`setReview`/`listReviewed`） | `TopicAnalysisStore` + `app.TopicAnalysisService` | `topic_analyses` 全列；snapshot fence（eligible assistant/user 非空内容未删、无更新消息）；同 `(topic_id,taxonomy_version)` upsert 保留 review；`review` 按 human/judge 合并/清除且不动 updated_at；`listReviewed` 按 review 时间 greatest/source 过滤、`(reviewedAt,id)` keyset cursor、非法 cursor 拒绝；scoped 与 unscoped 两个入口 |

### 14.2 作用域、错误与级联

- `TopicAnalysisStore.Save` 在基线 fence 外新增 topic 归属 fence（`topicOwnershipSQL`），
  跨用户/跨 workspace 写入静默拒绝（返回 nil），与读取 `FindByTopic` 的
  `user_id + workspace_id` 作用域一致；`ListReviewed` 实例方法同 scope，包级
  `ListReviewedTopicAnalyses` 保留基线系统级无 scope 语义用于校准任务。
- 新增 sentinel：`ErrConversationContextNotFound` / `ErrConversationContextInvalid` /
  `ErrTopicMessageNotFound` / `ErrImportNoValidMessages`；`Error` 仍只暴露 op/分类/
  SQLSTATE/约束名，不泄漏 SQL/绑定值。API 映射：上下文缺失/分支消息缺失→NotFound，
  group/multi-agent session→InvalidArgument，导入无有效消息→InvalidArgument，
  operation 缺失→NotFound、inactive→FailedPrecondition、越权→PermissionDenied。
- owned worktree 与 topic_analyses 均沿用 topics/users/workspaces FK CASCADE；
  `topic_analyses` 删除 topic/user/workspace 自动删除分析（PG 测试覆盖），review 保留
  重新分析（upsert 不覆盖 review 列）。
- worktree `metadata.ownedWorktrees` 解析兼容历史 `workingDirectoryConfig.git.autoCreated`
  与 `sessionPath` 回填；`resolveOwnedWorktrees` 语义与
  `packages/types/src/ownedWorktree.ts` 对齐（路径尾斜杠等价、device 补齐、receipt
  attestation 仅 creator 可携带）。

### 14.3 差异与缺口

- `SearchTopics` 默认依赖 `pg_search` 扩展与基线 BM25 索引（0093 迁移）；LOBE-813
  新增 `pg_search` 不可用时的 `QueryByKeywordLike` 回退，`FtsSearchCandidateSource`
  预筛仍延后（依赖非 pg_search provider 外部仓储）。
- `RecentTopics` 未执行运行期 `AgentMigrationRepo.migrateAgentId`（after-response）与
  未持久化 operation 的 runtime 元数据读取；`Recent` 与 `Rank` 的 tie-break 增加
  `topics.id` 确定性排序。
- 查询/读取沿用既有 conversation 域作用域；LOBE-813 在 `GetTopicContext` 叠加了
  workspace member 活跃性、agent/group 的 `canViewTopic` 资源权限与 restricted
  knowledge base 守卫（其余读取 RPC 保持既有 scoped-store 行为）；workspace→personal
  回退已实现。
- LOBE-829 起 `CloneTopic`/`ForkTopic`/`BranchAtMessage` 均复制
  `messages`/`message_plugins`/`messages_files`/`message_translates`/`message_tts`/
  `message_queries`/`message_query_chunks`/`message_chunks`（workspace 模式包含同 workspace
  其他成员创建的子行，personal 模式仅本人 `workspace_id IS NULL` 行），`BranchAtMessage`
  另复制 `message_groups`。分支 tool id/group id 使用基线 md5 前缀
  （`toolu_`+24 位 / `mg_`+20 位），tool_call_id 的跨行借用种子仍为简化实现。
- `UpdateModelPin` 已移植 `translateLegacyReasoningConfig` per-model legacy reasoning
  key 迁移（见 §14.1）；`BatchMoveToAgent` 已在 LOBE-813 补齐 goal handoff（见 §15）；
  `SettleRunningOperation`
  未实现 `AgentStateManager`（Redis/runtime）未持久化标记兜底与 `settleWaitingForHuman`
  （router 固定 false）；`GetTopicTranscriptOperation` 只做 DB operation 行校验，
  未复验 OIDC user active、workspace membership 与 `AI_MODEL_INVOKE` RBAC，也未在本域
  挂载 internal token 认证链（由 edge middleware 装配负责）。
- Owned worktree 的设备 gateway 调用（`cleanupOwnedWorktree`/`restoreOwnedWorktree`）
  不在本轮：无 gateway 时 cleanup 记录 `unreachable`/`pending(deviceOffline)`，restore
  返回 `unreachable`（无 device 时文案 `Restore it from the desktop app`）或 `needsLocal`；
  `reportOwnedWorktreeCleanup` 的设备可操作/creator 守卫与 workspace RBAC 未在 store 复刻。
- `topic_analyses` 基线没有 ConnectRPC；原生以 `app.TopicAnalysisService`（+ store）
  暴露相同能力，未新增 proto 服务。
- 未实现：`importHeteroSessions` / `getHeteroSessionImportStatus`（依赖 hetero session
  importer 运行时）、实时推送/Redis 运行态、AgentRuntime/工作流/LLM 自动摘要、统一跨域
  TrashService 清理钩子、edge/`cmd/lobe-core` 新 RPC 装配。

### 14.4 真实 PG 测试

`lobe_native_conversation_store_*` 临时库（Goose 全量迁移，结束 DROP 查残留，不触碰
`lobechat_test_hl`，`-p 1`）：

- `topic_remaining_store_test.go`
  - `TestTopicCountHasFilesRankSearchAndRecent`：Count 过滤/日期（含 date-only end 与
    range）、HasTopicFiles（file/trashed/cross-user）、Rank、pg_search BM25 title/content
    搜索与 boolean-only 拒绝、explicit-null container scope、Recent agent/group/inbox/
    virtual/visitor 过滤与排序。
  - `TestTopicMaxTaskDurationAndOperations`：最大任务时长（一年窗口/跨用户）、operation
    读取。
  - `TestTopicTranscriptContextAndNamedReachability`：workspace→personal 回退、transcript
    分页/总数/plugin/metadata.usage fallback/tools、named in conversation（bare/escaped/
    partial/trashed/thread/self）。
  - `TestTopicCloneForkBranchAndImport`：clone 复制/usage 重置/凭据元数据剥离/copied 标记/
    plugin 与 tool id 重映射、fork 前缀与缺失边界、branch 非 user 拒绝/链复制/editedFrom/
    content 替换、import 两种 JSON 形态/linear chain/plugin/system 过滤/非法与跨 scope。
  - `TestTopicMaintenanceModelMoveCancelSettle`：UpdateModelPin（reasoningConfig 丢弃/
    pin 应用/missing）、BatchMoveToAgent（跨 scope 拒绝/topics+messages+threads+
    project_agents）、CancelRateLimitContinuation（cancelled/busy/unchanged/claimed）、
    SettleRunningOperation（not_owner/in_flight/conflict/child/root/corrected/missing）。
- `topic_worktree_analysis_store_test.go`
  - `TestTopicOwnedWorktreeReceiptDiscardKeepAndClaim`：HMAC receipt（含无 secret）、
    attested token 仅 creator、running topic hold、discard local claim/二次 claim、
    keep、pending 无 device 与 device-bound 领取、live topic 清理/跳过、同目录其他 live
    topic 阻塞。
  - `TestTopicOwnedWorktreeRecordResultAndRestore`：dirty/dirty+submodule、locked、
    unreachable(outdated)、failed、restore pending/stale/running busy/keptDirty/
    removed(local/needsLocal/unreachable)/branchless branchMissing 回退/unknown refused/
    显式 result 清理。
  - `TestTopicAnalysisStoreSaveReviewListAndCascade`：Save 插入/upsert/字段 null、
    作用域读写与跨用户保存拒绝、snapshot fence（新消息/消息删除后重新当前）、多版本、
    SnapshotTopicUsage（计数/rollup/unmeasured/missing）、SetReview 合并/清除/保留
    updated_at/重分析保留 review、ListReviewed scoped/unscoped/source 过滤/分页 cursor/
    非法 cursor/排序、topic/workspace/user 级联。

门禁：

```bash
go test -p 1 -count=1 ./internal/domain/conversation/...
go vet ./internal/domain/conversation/...
golangci-lint run ./internal/domain/conversation/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```


## 6. Message 持久化（L3 conversation Message 粗粒度）

本轮新增 `MessageStore`（`public.messages`，schema `db/schema.sql:3462-3501`，PK `:7401`，
FK `:21178-21290`，索引 `messages_user_id_idx`/`messages_topic_id_created_at_idx`/
`messages_client_id_user_unique` 等）与 `core/message.go` 无 I/O 规则；未新增迁移、未改动
Topic 存储。

### 6.1 导出 API

```go
// core/message.go
type MessageRole string
func IsValidMessageRole(value string) bool
func SanitizeNullBytes(value string) string
func PrepareCreateMessageUsage(usage, metadata map[string]any) (metadataOut, usageOut map[string]any)
func MergeMessageMetadata(existing, patch map[string]any) map[string]any
func MergeMessageMetadataWithUsage(existing, patch, explicitUsage map[string]any) (merged, usage map[string]any)
func ExtractMessageToolCallIDs(tools any) []string

// store/message_records.go
type MessageStoreOptions struct { UserID string; WorkspaceID *string; IncludeShareVisitor bool; Clock func() time.Time }
type MessageRecord struct { /* public.messages 全部列，可空列指针；metadata/usage map；其余 jsonb any */ }
func (r *MessageRecord) SoftDeleted() bool
type CreateMessageInput struct { /* 可写列 + 可选显式 id/CreatedAt/UpdatedAt */ }
type MessageUpdate struct { /* tri-state Optional; Role/Content/EditorData/Summary/Reasoning/Search/Metadata/Usage/Model/Provider/Error/Tools/TraceID/ObservationID */ }
type MessageCursor struct { CreatedAt time.Time; ID string }
type QueryMessagesParams struct { TopicID, SessionID, GroupID, ThreadID, AgentID, ParentID, Role, MessageGroupID *string; Before *MessageCursor; Current, PageSize int }
type QueryMessagesResult struct { Items []*MessageRecord; Total int64 }
type MessageTreeNode struct { ID string; ParentID, MessageGroupID *string }
type MessageSoftDeleteOptions struct { DeletedAt time.Time }
type SoftDeletedMessage struct { ID string; ParentID, TopicID, ProjectID *string; Role string; Content *string; OwnerID *string; IsCompanion bool; ChildIDs []string }
type RestoreMessageEntry struct { ID string; ChildIDs []string }
const DefaultMessageQueryPageSize = 1000

// store
func NewMessageStore(db *sql.DB, opts MessageStoreOptions) *MessageStore
func (s *MessageStore) Create(ctx, CreateMessageInput) (*MessageRecord, error)
func (s *MessageStore) BatchCreate(ctx, []CreateMessageInput) ([]*MessageRecord, error)
func (s *MessageStore) FindByID(ctx, id string) (*MessageRecord, error)
func (s *MessageStore) FindByIDs(ctx, ids []string) ([]*MessageRecord, error)
func (s *MessageStore) FindByClientID(ctx, clientID string) (*MessageRecord, error)
func (s *MessageStore) Query(ctx, QueryMessagesParams) (QueryMessagesResult, error)
func (s *MessageStore) QueryBySessionID(ctx, sessionID *string) ([]*MessageRecord, error)
func (s *MessageStore) QueryTopicMessageTree(ctx, topicID string, threadID *string) ([]MessageTreeNode, error)
func (s *MessageStore) Children(ctx, parentID string) ([]*MessageRecord, error)
func (s *MessageStore) IsDescendantOf(ctx, topicID, ancestorID, descendantID string) (bool, error)
func (s *MessageStore) Update(ctx, id string, MessageUpdate) (*MessageRecord, error)
func (s *MessageStore) UpdateMetadata(ctx, id string, patch map[string]any) (*MessageRecord, error)
func (s *MessageStore) Delete(ctx, id string) (int64, error)
func (s *MessageStore) DeleteMany(ctx, ids []string) (int64, error)
func (s *MessageStore) DeleteAll(ctx) (int64, error)
func (s *MessageStore) SoftDelete(ctx, ids []string, MessageSoftDeleteOptions) ([]*SoftDeletedMessage, error)
func (s *MessageStore) Restore(ctx, entries []RestoreMessageEntry) ([]*MessageRecord, error)
func (s *MessageStore) FindTrashedByIDs(ctx, ids []string) ([]*MessageRecord, error)
func (s *MessageStore) Purge(ctx, ids []string) ([]string, error)
```

### 6.2 基线映射、作用域与语义

- 基线：`packages/database/src/models/message/{index,scope,write,update,query,queryWithWhere,
  lookup,delete,trash,spine}.ts`、`apps/server/src/routers/lambda/message.ts`、类型
  `packages/types/src/message/**`、工具 `utils/workspace.ts` / `utils/softDelete.ts` /
  `utils/shareVisitor.ts`、`packages/utils/src/sanitizeNullBytes.ts`、
  `packages/const/src/utils/merge.ts`。
- **作用域**：personal `messages.user_id=caller AND messages.workspace_id IS NULL`；workspace
  `messages.workspace_id=ws`（messages 无 visibility 列，与基线一致；成员资格/角色由上层
  保证）。`messageWorkspaceScope` 额外要求 `topic_id IS NULL` 或父 topic 在调用者范围可见
  （live + workspace visibility）；`ownership` 再排除父 topic `sender_id IS NOT NULL` 的
  agent-share visitor 消息（`IncludeShareVisitor` 可 opt-in）。`trashScope` 按基线**不含**
  topic fence，只按 user/workspace + visitor 过滤。
- **创建**：验证角色在 8 个基线值（user/system/assistant/tool/task/supervisor/verify/
  taskCallback）；缺省 `msg_<18>`（`kernel.NewPrefixedIDSize(NamespaceMessages,18)`）；默认
  favorite=false；content 做 NUL/双重转义清洗；`metadata.usage` 提升到独立 `usage` 列并从
  metadata 移除（显式 usage 优先）；非空 `group_id` 清空 `session_id`；引用
  topic/session/agent/group/thread/parent/quota/message_group 必须在调用者范围存在，否则
  `ErrReferenceViolation`；`created_at/updated_at` 取 Clock 或输入，`accessed_at=Clock`。
- **更新**：`Update` 不推进 `updated_at`（基线 MessageModel.update 不写 updated_at）；空
  patch 返回当前行；metadata 深度合并（数组替换）、`metadata.usage` 提升并清理、usage 可
  显式清 NULL；`UpdateMetadata` 在 `FOR UPDATE` 行锁下合并且不推进 `updated_at`。
- **Query**：分支顺序 thread > group > 标准（topic/session/agent）；默认四类容器列均按
  `IS NULL` 匹配（`session_id='inbox'` 等同 NULL）；agent 条件支持 `agents_to_sessions`
  关联 session 与 inbox-slug legacy 根消息；thread 条件按 thread.type（continuation 取
  主线截至 source、standalone 只取 source、isolation 不取父级）；原生过滤 ParentID/Role/
  MessageGroupID；默认排除 `message_group_id IS NOT NULL`（指定 MessageGroupID 时返回该组）；
  分页按 newest-first 取 `LIMIT/OFFSET` 再反转为页内 created_at ascending，并做 topic 页
  首轮 user 对齐；Total 是 LIMIT/OFFSET 前计数（含 Before）。`Before` 为
  `(created_at,id)` 严格小于游标。
- **树/父子**：`QueryTopicMessageTree` 返回 `id/parent_id/message_group_id`（含分组消息、
  默认主线 thread_id IS NULL）；`Children` 返回 live 直接子消息；`IsDescendantOf` 使用与
  基线 `isMessageDescendantOf` 相同的递归 CTE。
- **硬删/批量删/deleteAll**：`Delete` 按 `deleteMessage` 把目标子消息重挂到目标 parent，
  并按 `messages.tools[].id` 查 `message_plugins.tool_call_id` 拉取工具伴随消息一起删除；
  `DeleteMany` 按 `deleteMessages` 仅对可见 id 计算最终祖先并重挂子消息后再删；`DeleteAll`
  按 `deleteAllMessages` 删除 ownership 范围内 live 行（workspace 模式覆盖可见 workspace
  行，与基线一致）。FK 级联清理 message_plugins/translates/tts/files 等子表。
- **软删/恢复/purge**：`SoftDelete` 写 `deleted_at` + `is_deleted=true`（共用 stamp），拉
  工具伴随、重挂子消息并返回 `SoftDeletedMessage`（含 ChildIDs/OwnerID/ProjectID/
  IsCompanion）；`Restore` 清两列为 NULL 并按 entries.child_ids 重挂子消息；`FindTrashedByIDs`
  仅返回 trashScope 内 `is_deleted IS TRUE` 且保持输入顺序去重；`Purge` 仅硬删 trashed 行。
- **错误映射**：`ErrNilDB`、`ErrInvalidInput`（角色非法/JSON 编码/PG 22xxx/23502/23514/
  23514/22001）、`ErrConflict`（含 `ErrMessageClientIDConflict` =
  `message_client_id_user_unique`、`ErrMessageIDConflict` = `messages_pkey`）、
  `ErrReferenceViolation`（引用缺失/越权或 23503）、`ErrDatabase`；`Error()` 只输出
  op/分类/SQLSTATE/约束名，不含 SQL 或绑定值；context 取消/超时包装可 `errors.Is`。

### 6.3 测试与缺口

真实 PG 测试（复用 `lobe_native_conversation_store_*` 临时库 harness）：
`TestMessageStoreCreateFindUpdateRoundTrip`（全字段/默认/usage 提升/深度合并/显式清 NULL/
updated_at 不变/空 patch）、`TestMessageStoreCreateValidationConflictsAndBatch`（角色/越权
引用/visitor opt-in/唯一冲突/长值 invalid/批量顺序与回滚）、
`TestMessageStoreScopeVisibilityAndContext`（personal/workspace/private topic/visitor/
trashed topic/trashed 消息/FindByIDs 顺序/取消）、
`TestMessageStoreQueryPaginationAndBefore`、`TestMessageStoreQueryTopicSessionGroupAndThread`、
`TestMessageStoreQueryRoundAlignment`、`TestMessageStoreQueryAgentBranch`、
`TestMessageStoreQueryTreeChildrenAndDescendant`、`TestMessageStoreDeleteSingleAndBatch`、
`TestMessageStoreDeleteAll`、`TestMessageStoreSoftDeleteRestoreAndPurge`、
`TestMessageStoreNilDBClosedAndCanceled`。

LOBE-823 补齐（`message_relations.go` / `message_mutation.go` / `message_compression_*.go` /
`message_search.go` / `message_payloads.go` / `message_analytics.go` / `message_cursor*.go`）：
`message_plugins`、`messages_files`（caller-visible files，不可见输出墓碑）、
`message_translates`、`message_tts`、`message_queries`、`message_query_chunks`、`message_chunks`、
`message_groups`、task thread 的批量关系装配（`Relations`，子表均受 user/workspace 与可见父消息
JOIN 双重约束）；`AddFilesToMessage` 幂等；插件/工具消息更新（state 顶层合并、content/metadata
深合并、heterogeneous snapshot 乐观序号、plugin+父 tools 工具参数原子更新、plugin 更新 clamp）；
`message_groups` metadata 合并；消息压缩组创建/最终化/取消/成员向前分页；`GetMessagesByCursor`
round-boundary cursor；`ListAll/Count/CountByTopic/CountWords/TopicStats/RankModels/GetHeatmaps/
GetTokenHeatmaps`；`GetReasonings/GetMessageOrigin/GetToolResultPayload(s)/GetInterventionSnapshot`；
`SearchInTopic/SearchMessages/SearchByKeyword`（可移植 ILIKE 子串，exact 用 POSIX 全词 `~`，
不是 pg_search BM25）；`RemoveMessageQuery/RemoveMessagesByAssistant/RemoveMessagesByGroup`；
`TopicStore.BranchAtMessage` 复制 `message_translates`/`message_tts`/`message_queries`/
`message_query_chunks`/`message_chunks`，group/tool 确定性 id 改用基线 md5 前缀。

注意：`message_query_chunks.id` 是 Drizzle 的 `messageId` 列（schema 无 `message_id` 列），
关系查询按此映射。

明确延后/fail-closed：translate/TTS/RAG 生成写入、模型摘要调用、IM 渠道消息（Channel 有独立
store）、Work summaries/artifacts 投影、group node 虚拟合成、topic usage 重算；TrashService 注册/清理已由 LOBE-764/824 补齐；外部端口默认 `FailClosedExternalMessagePort` 返回 `ErrExternalServiceUnavailable`。
完整缺口与 API 限制见 `api/README.md` §7 与 LOBE-823 交付报告。


## 7. Thread 与 TopicShare 持久化（L3 conversation 域 B）

基线 `2d31a0f26ad`（schema 冻结 `db/schema.sql`）。新增 `ThreadStore`、`TopicShareStore`
与纯规则 `core/thread.go` / `core/topic_share.go`；未新增迁移，未改动 Topic/Message
已交付存储行为。

### 7.1 导出 API

```go
// core/thread.go / core/topic_share.go
func IsValidThreadType(value string) bool
func IsValidThreadStatus(value string) bool
func DefaultThreadStatus(value *string) (string, bool)
func NormalizeThreadQueryType(value string) (string, bool)
func IsValidTopicShareVisibility(value string) bool
func ResolveTopicShareVisibility(value *string) (string, bool)
func CanAccessTopicShare(visibility, ownerID, callerUserID string) bool

// store/thread_records.go / store/topic_share_records.go
type ThreadStoreOptions struct { UserID string; WorkspaceID *string; IncludeShareVisitor bool; Clock func() time.Time }
type ThreadRecord struct { ID, Type, TopicID, UserID string; Status, Title, Content, SourceMessageID, ParentThreadID, ClientID, AgentID, GroupID, WorkspaceID *string; EditorData any; Metadata map[string]any; LastActiveAt, DeletedAt *time.Time; AccessedAt, CreatedAt, UpdatedAt time.Time; IsDeleted *bool }
type CreateThreadInput struct { ID string; Title, Content *string; EditorData any; Type, Status, TopicID, SourceMessageID, ParentThreadID, ClientID, AgentID, GroupID *string; Metadata map[string]any }
type ThreadUpdate struct { Title, Content, EditorData, Type, Status, SourceMessageID, ParentThreadID, ClientID, AgentID, GroupID, Metadata Optional[...] }
type QueryThreadsParams struct { TopicID, ParentThreadID, AgentID, GroupID *string; Types, Statuses []string; Current, PageSize int }
type QueryThreadsResult struct { Items []*ThreadRecord; Total int64 }
const DefaultThreadQueryPageSize = 100

type TopicShareStoreOptions struct { UserID string; WorkspaceID *string; IncludeShareVisitor bool; Clock func() time.Time }
type TopicShareRecord struct { ID, TopicID, UserID, Visibility string; PageViewCount int32; AccessedAt, CreatedAt, UpdatedAt time.Time; WorkspaceID *string }
type TopicShareAccessRecord struct { ShareID, TopicID, OwnerID, Visibility string; PageViewCount int32; WorkspaceID, Title, AgentID, GroupID *string }

// store/thread_store.go / thread_query.go / topic_share_store.go
func NewThreadStore(db *sql.DB, opts ThreadStoreOptions) *ThreadStore
func (s *ThreadStore) Create(ctx, CreateThreadInput) (*ThreadRecord, error)
func (s *ThreadStore) FindByID(ctx, id string) (*ThreadRecord, error)
func (s *ThreadStore) Query(ctx, QueryThreadsParams) (QueryThreadsResult, error)
func (s *ThreadStore) Update(ctx, id string, patch ThreadUpdate) (*ThreadRecord, error)
func (s *ThreadStore) Delete(ctx, id string) (int64, error)
func (s *ThreadStore) DeleteAll(ctx) (int64, error)

func NewTopicShareStore(db *sql.DB, opts TopicShareStoreOptions) *TopicShareStore
func (s *TopicShareStore) Enable(ctx, topicID string, visibility *string) (*TopicShareRecord, error)
func (s *TopicShareStore) GetByTopicID(ctx, topicID string) (*TopicShareRecord, error)
func (s *TopicShareStore) UpdateVisibility(ctx, topicID string, visibility *string) (*TopicShareRecord, error)
func (s *TopicShareStore) DeleteByTopicID(ctx, topicID string) (int64, error)
func (s *TopicShareStore) FindByShareID(ctx, shareID string) (*TopicShareAccessRecord, error)
func (s *TopicShareStore) IncrementPageView(ctx, shareID string) (*TopicShareRecord, error)
```

### 7.2 基线映射

- 表：`db/schema.sql:4770-4799` `public.threads`（PK `threads_pkey` `:7965-7970`，
  唯一 `threads_client_id_user_id_unique` `:14999-15003`，索引 topic/parent/agent/group/
  user/workspace/type）；`db/schema.sql:4890-4900` `public.topic_shares`（PK
  `topic_shares_pkey` `:8005-8010`，唯一 `topic_shares_topic_id_unique`
  `:15188-15192`，索引 user/workspace）。`threads` 无 visibility 列、有软删双列；
  `topic_shares.visibility` 是分享语义 `private|link`，不是 workspace 行可见性。
- 基线模型：`packages/database/src/models/thread.ts`（`create`、`findById`、`query`、
  `queryByTopicId`、`update`、`delete`、`deleteAll`、`mine`、`ownership`）；
  `packages/database/src/models/topicShare.ts`（`create`、`getByTopicId`、
  `updateVisibility`、`deleteByTopicId`、`findByShareId`、
  `findByShareIdWithAccessCheck`、`incrementPageViewCount`）；路由
  `apps/server/src/routers/lambda/thread.ts` 与 `topic/share.ts`；守卫
  `_helpers/topicShareGuard.ts`、`_helpers/conversationResourceGuard.ts`；类型
  `types/src/topic/thread.ts`、`schemas/topic.ts`（`THREAD_TYPE`、`THREAD_STATUS`、
  `createThreadSchema`、`updateThreadSchema`）、`types/src/topic/topic.ts`
  （`ShareVisibility`）。工具 `utils/workspace.ts` `buildWorkspacePayload` /
  `buildWorkspaceWhere`、`utils/softDelete.ts` `notTrashed`、`utils/shareVisitor.ts`。

### 7.3 语义与差异

- **作用域**：`ThreadStore` 按 per-request `UserID`/`WorkspaceID` 构造；personal 要求
  `threads.user_id=caller AND threads.workspace_id IS NULL`，workspace 要求
  `threads.workspace_id=ws` 且 `is_deleted IS NOT TRUE`，并叠加 live 可见父 topic 的
  ownership fence（private 仅本人、visitor 主题默认排除、trashed 主题隐藏线程）。
  `TopicShareStore` 管理面按 `topic_shares.user_id/workspace_id` 作用域再加同一 topic
  fence；`FindByShareID`/`IncrementPageView` 按公开 share id 无用户作用域解析，由调用者
  应用 `CanAccessTopicShare`（owner 或 link）。`DeleteByTopicID` 先校验 topic 可见性，
  missing/不可见返回 `ErrTopicNotFound`，可见无 share 返回 0。
- **Thread 写入**：`ThreadStore.Create` 生成 `thd_<16>`（`kernel.NamespaceThreads`），
  `status` 缺省 `active`，`created_at/updated_at/accessed_at/last_active_at` 取 store
  Clock，空白 `source_message_id`/`parent_thread_id`/`agent_id`/`group_id` 统一写 NULL；
  校验 type/status 基线枚举、禁止自引用为 parent，并校验 topic、source message、parent
  thread、agent、group 在调用者作用域存在（缺失/越域返回 `ErrReferenceViolation`）。
  `Update` 支持 tri-state 清 NULL（type 不可清，status 可清），始终推进 `updated_at`；
  空白 `Update` 也推进 `updated_at`。`Delete`/`DeleteAll` 硬删，`DeleteAll` 仅删本人
  (`threads.user_id=caller`) live 线程。未复制基线 `queryByTopicId` 的 subagent
  aggregate / onboarding-filter / `agent_operations` trigger 排除与
  `claimForRun`/`settleRun`/`attachRunOperation` 并发 CAS 方法；未实现 `removeChildren`
  选项、RBAC 角色与 `assertWorkspaceRowManageable`；未校验 parent 环（仅 self-parent）。
- **Thread Query**：按 `updated_at DESC, id ASC` 排序；过滤支持 topic、parent/agent/group
  三态（nil=不过滤，present 空串匹配 SQL NULL）、types/statuses 正向过滤；分页
  `Current` 0-based 与 `PageSize` 默认 100（API 层 >100 拒绝）；返回整行 `ThreadRecord`
  与 LIMIT/OFFSET 前 `Total`。未复制基线 `queryByTopicId` 的 metrics/filter 与 view 投影。
- **TopicShare**：`Enable` 校验 topic 可见后生成 22 字符 base64url(`16 random bytes`)
  share id，`visibility` 缺省 `private`，`ON CONFLICT (topic_id) DO NOTHING` 幂等返回已有
  share；owner 固定为 topic 创建者 `topics.user_id`（workspace 管理员启用队友 topic 也不
  改写）；`GetByTopicID`/`UpdateVisibility`/`DeleteByTopicID` 均受作用域与 topic fence
  保护；`FindByShareID` inner join live topic（`is_deleted IS NOT TRUE`，沿用基线
  `notTrashed`；仅 `deleted_at` 非空不算 trash）返回 title/agentId/groupId/workspaceId/
  pageViewCount；`IncrementPageView` 原子 +1 且不推进 updated_at/accessed_at。未复制基线
  findByShareId 的 agent/group 头像名称与 membership 装配、审计日志
  `recordTopicShareAudit`、agent `topicSharePolicy` 发布限制与其他 workspace RBAC 规则。
- **错误与安全**：新增 `ErrThreadIDConflict`、`ErrThreadClientIDConflict`、
  `ErrTopicShareIDConflict`、`ErrTopicShareTopicConflict`、`ErrTopicNotFound`；`Error()`
  仅输出 op/分类/SQLSTATE/约束名，不包含 SQL、绑定值或驱动消息；所有查询参数化绑定。

### 7.4 测试与缺口

真实 PG 测试（复用 `lobe_native_conversation_store_*` 临时库 harness，`-p 1`）：

- `TestThreadStoreCreateFindUpdateDeleteRoundTrip`：全字段创建/默认值/`thd_` id/时间戳/
  显式清 NULL/空 patch 推进 updated_at/校验拒绝/硬删幂等/DeleteAll 仅本人。
- `TestThreadStoreQueryFiltersPaginationAndOrdering`：排序、topic/parent/agent/group/
  type/status 过滤、分页与 total、负分页/非法枚举错误。
- `TestThreadStoreScopeIsolationPersonalAndWorkspace`：personal/workspace/跨用户/跨
  workspace/private topic/visitor 默认与 opt-in/trashed topic/软删线程隔离、DeleteAll
  范围。
- `TestThreadStoreReferencesConflictsAndErrors`：topic/source message/parent/agent/group
  缺失与越域引用、`threads_pkey` 与 `threads_client_id_user_id_unique` 冲突、无效类型/
  状态/自引用、错误不泄漏 SQL/绑定值。
- `TestTopicShareStoreEnableGetUpdateDisable`：默认 private/link、22 字符 token、幂等
  enable、owner 保持 topic 创建者、workspace 可见性隔离、get/update/disable、
  missing/trashed/visitor topic 错误。
- `TestTopicShareStoreAccessMetadataAndPageView`：metadata 字段、trashed 与
  deleted_at-only 语义、无用户作用域查找、page view +1 不改时间戳。
- `TestThreadStoreNilDatabaseAndCanceledContext`、
  `TestTopicShareStoreNilDatabaseCanceledAndErrors`：nil DB/空输入/canceled context。
- `TestConflictSentinelsThreadAndTopicShare`：冲突约束 sentinel 与错误脱敏。

本交付当时未在范围（后续已交付）：TopicComment/TopicDocument（§8）、TrashService 与统一跨域 TrashService（§9/§18）、TopicAnalysis 与 worktree 投影（§14/§15）；当前仍延后：TopicShare 公开访问 HTTP 路由、TopicGoal、实时编辑锁。conversation 域 9/9 服务均已由 `internal/edge/assembly/runtime.go` 挂载。


## 8. TopicComment 与 TopicDocument 持久化（L3 conversation 域 D 粗粒度）

本轮基线 `321af90f25b8e93e7a64a8478eba362706484077`；新增
`store/topic_comment_{records,scope,store,query}.go`、`store/topic_document_store.go`、对应
`store/topic_comment_*_test.go` / `topic_document_store_test.go`、`core/topic_comment.go` /
`core/topic_document.go`、`app/topic_comment_{ports,service}.go` /
`app/topic_document_{ports,service}.go`。

### 8.1 Schema 与基线映射

| 对象 | 真实 PG schema（`db/schema.sql`） | 基线模型 / 路由 / 工具 |
| --- | --- | --- |
| `public.topic_comments` | `db/schema.sql:4849-4871`：`id` PK、`topic_id`、`message_id`、`parent_comment_id` 自引用、`author_user_id`、`workspace_id NOT NULL`、`content`、`editor_data jsonb`、`client_id`、`anchor_preview jsonb`、`deleted_at`（墓碑）、`moderated_at` / `moderated_by_user_id` / `moderation_expires_at`（可恢复审核）、`created_at` / `updated_at`；CHECK `anchored_requires_preview`、`deleted_not_recoverable`、`moderation_window_consistent`、`reply_has_no_anchor`；唯一索引 `(topic_id, author_user_id, client_id)` `:15132-15135`；分页/聚合索引 `:15097-15156`；FK `:22630-22698`（`topic_id`/`workspace_id` CASCADE、`message_id`/`author_user_id`/`moderated_by_user_id` SET NULL、`parent_comment_id` NO ACTION、mention 行 CASCADE） | `packages/database/src/schemas/topicComment.ts`、`packages/database/src/models/topicComment.ts`、`packages/types/src/topic` 的 `TopicCommentItem`、`apps/server/src/routers/lambda/topicComment.ts`、`apps/server/src/routers/lambda/_helpers/topicCommentAccess.ts` |
| `public.topic_comment_mentions` | `db/schema.sql:4836-4844`：`id uuid DEFAULT gen_random_uuid()`、`comment_id`、`mentioned_user_id`、`workspace_id`、`created_at`；唯一 `(comment_id, mentioned_user_id)` `:15076-15079`；FK `:22630-22650`（comment/workspace/user CASCADE） | `validateMentionedUserIds` / `extractMentionedUserIds`（router）、`TopicCommentModel.createWithMentions` 的 mention 写入/diff |
| `public.topic_documents` | `db/schema.sql:4877-4884`：`document_id`、`topic_id`、`user_id`、`created_at`、`workspace_id`（可空）；PK `(document_id, topic_id)` `:7997-8001`；索引 `:15160-15184`；FK `:22702-22730`（document/topic/user/workspace CASCADE） | `packages/database/src/models/topicDocument.ts`、`packages/database/src/schemas/topic.ts`（`topicDocuments`）、`apps/server/src/routers/lambda/notebook.ts` |
| `public.documents`（只读投影） | `db/schema.sql:2288-2316`：`id`、`title`、`content`、`description`、`file_type`、`metadata`、`total_char_count`、`total_line_count`、`user_id`、`workspace_id`、`visibility DEFAULT 'public'`、`deleted_at`、`is_deleted`、`created_at` / `updated_at`；普通访问作用域排除 `metadata ? 'agentShare'` | `utils/workspace.ts`（`buildWorkspaceWhere`）、`utils/documentVisibility.ts`（`documentMatchesAccessScope`）、`packages/const/src/agentDocument.ts`（`MARKDOWN_DOCUMENT_FILE_TYPES`、`AGENT_DOCUMENT_FILE_TYPE`、`CUSTOM_DOCUMENT_FILE_TYPE`） |

### 8.2 导出 API

```go
// TopicCommentStore（per-request：UserID + 必填 WorkspaceID；缺失 workspace → ErrInvalidInput）
func NewTopicCommentStore(db *sql.DB, opts TopicCommentStoreOptions) *TopicCommentStore
func (s *TopicCommentStore) Create(ctx, CreateTopicCommentInput) (CreateTopicCommentResult, error)
func (s *TopicCommentStore) FindByID(ctx, id, TopicCommentReadOptions) (*TopicCommentRecord, error)
func (s *TopicCommentStore) Update(ctx, id, UpdateTopicCommentInput) (*UpdateTopicCommentResult, error)
func (s *TopicCommentStore) Delete(ctx, id) (string, error) // "hard" | "soft" | ""
func (s *TopicCommentStore) ModerateRemove(ctx, id) (*TopicCommentRecord, error)
func (s *TopicCommentStore) RestoreModerated(ctx, id) (*TopicCommentRecord, error)
func (s *TopicCommentStore) RestoreModeratedWithOverride(ctx, id, allowAnyModerator bool) (*TopicCommentRecord, error)
func (s *TopicCommentStore) ListThreads(ctx, ListTopicCommentThreadsParams, TopicCommentReadOptions) (TopicCommentThreadPage, error)
func (s *TopicCommentStore) ListReplies(ctx, ListTopicCommentRepliesParams, TopicCommentReadOptions) (TopicCommentReplyPage, error)
func (s *TopicCommentStore) Summary(ctx, topicID) (TopicCommentSummary, error)
func (s *TopicCommentStore) ListMentions(ctx, commentID) ([]*TopicCommentMentionRecord, error)

// TopicDocumentStore（per-request：UserID + 可空 WorkspaceID + AccessScope）
func NewTopicDocumentStore(db *sql.DB, opts TopicDocumentStoreOptions) *TopicDocumentStore
func (s *TopicDocumentStore) Associate(ctx, documentID, topicID) (*TopicDocumentAssociationRecord, error)
func (s *TopicDocumentStore) Create(ctx, CreateTopicDocumentInput) (*CreateTopicDocumentResult, error)
func (s *TopicDocumentStore) Disassociate(ctx, documentID, topicID) (int64, error)
func (s *TopicDocumentStore) GetAssociation(ctx, documentID, topicID) (*TopicDocumentAssociationRecord, error)
func (s *TopicDocumentStore) FindByTopicID(ctx, topicID, filterType *string) ([]*TopicDocumentRecord, error)
func (s *TopicDocumentStore) ListByTopic(ctx, ListTopicDocumentsParams) (*TopicDocumentPage, error)
func (s *TopicDocumentStore) FindVerbatimTwin(ctx, FindTopicDocumentTwinParams) (*TopicDocumentRecord, error)
func (s *TopicDocumentStore) FindTopicIDsByDocumentID(ctx, documentID) ([]string, error)
func (s *TopicDocumentStore) DeleteByTopicID(ctx, topicID) (int64, error)
func (s *TopicDocumentStore) DeleteByDocumentID(ctx, documentID) (int64, error)
```

### 8.3 作用域、规则与差异

- **TopicComment 作用域**：评论仅支持 workspace 模式（`workspace_id NOT NULL`），personal
  actor 传入必须失败；所有读写经 `topicFenceSQL` 要求父 topic 仍 live、workspace 可见、
  `sender_id IS NULL`（排除 visitor）。写路径在事务内 `SELECT … FOR UPDATE` 锁 topic；
  `FindByID`/`Update`/`Delete`/`List*`/`Summary` 同样不越过父 topic 可见性。
  personal/跨 workspace/private 他人 topic/visitor/trashed/已删 topic 统一不可见或
  `ErrTopicNotFound`，不泄露存在性。
- **创建**：校验 topic/clientId（trim、≤255）/content（trim、≤10000 UTF-16 单元）/
  editorData JSON ≤128 KiB；显式 id 不可写，生成 `tcm_<12>`；`client_id` 在
  `(topic_id, author_user_id, client_id)` 唯一键上 `ON CONFLICT DO NOTHING` 幂等返回已有行
  `IsDuplicate=true`（同一 clientId 另一作者/另一 topic 可建新行）。单层回复：
  parent 必须为同 topic/workspace 的顶层评论，reply 不可带 `message_id`；锚定 message 必须
  同 topic 且未删，服务端快照 `anchor_preview {excerpt, role}`（excerpt 直接取 message
  content 并 surrogate-safe 截断 200 UTF-16 单元，未复制基线 conversation-flow 的 assistant
  最终文本语义选择）。mention 目标由 `editorData` `type=mention && metadata.type=member`
  提取，store 二次校验为 active workspace_members 且剔除本人、去重保序。
- **更新/删除/审核**：更新严格 author-only 且仅 live 未审核行，始终推进 `updated_at`；
  `editor_data` 显式清空写 SQL NULL，mention 集按新 editorData 做插入/删除 diff。
  删除为基线混合语义：有任意结构回复（含墓碑/审核子行）→ 墓碑化（`content=''`、
  `editor_data=NULL`、写 `deleted_at`/`updated_at`、清 mentions），根行保留；无回复 →
  硬删；删除最后一条回复时同事务 GC 空闲根墓碑，结构删除通过根行 `FOR UPDATE` 串行化。
  审核 `ModerateRemove`（仅对他人 active 行，写 30 天窗口且不改 `updated_at`）与
  `RestoreModerated`/`RestoreModeratedWithOverride`（窗口内；默认仅记录的 moderator 本人
  可恢复，`allowAnyModerator=true` 供 `topic_comment:restore:all` RBAC 调用；过期返回
  `ErrModerationExpired`；恢复不改 `updated_at`）。审核读取谓词与基线一致：未审核行
  可见；审核行仅作者可见，或顶层行存在 live 未审核回复时线程结构可见（API 层统一抹掉
  审核行 content/editorData，且 proto 不暴露 moderator 身份）。
- **列表/汇总**：`ListThreads` 根分页按 `(created_at DESC, id DESC)`，`ListReplies` 按
  `(created_at ASC, id ASC)`，游标为 `RFC3339Nano|id` 的稳定 keyset；线程 limit 默认 20、
  回复 limit 默认 50（API 限制 1..50）；`message_id` 过滤三态由调用者传入；回复 `total`
  仅在首页返回且只计 live 未审核回复；threads 的 `reply_count` 同样只计 live 未审核回复；
  `Summary` 的 `total` 只计 live 未审核行，`count_by_message` 仅统计带 `message_id` 的根
  （含被 live 回复保活的锚定墓碑），故每消息计数等于线程数。
- **TopicDocument 作用域**：junction `topic_documents` 无 visibility 列，personal 作用域
  `user_id=caller AND workspace_id IS NULL`，workspace 作用域 `workspace_id=ws`（团队共享）；
  联合的 `documents` 按 `buildWorkspaceWhere`（workspace 可见性：NULL/public 全可见，
  private/owner 仅创建者）叠加 `is_deleted IS NOT TRUE` 与作用域
  `DocumentAccessScope`：ordinary 排除 `metadata ? 'agentShare'`，agentShare 精确匹配
  `metadata.agentShare` 的 shareId/visitorUserId/topicId（并锁定到对应 visitor topic，
  允许 `sender_id IS NOT NULL` 的父 topic）；所有关联/读取要求父 topic live 可见。
  `Create` 与 `FindVerbatimTwin` 按 `findVerbatimTwin` 语义复用同 title/content/等价
  kind 的文档（plain kind 集合互通，note/report/agent/plan 严格同类型），普通 scope 剥离
  调用方伪造的 `agentShare`，agentShare scope 写入服务端 provenance。
  `Associate` 在事务内校验 topic + document 可见后 `ON CONFLICT (document_id, topic_id)
  DO NOTHING` 幂等返回已有行（`workspace_id` 来自调用者作用域）；`Disassociate` 要求
  当前作用域可见文档才计数删除；`GetAssociation`/`ListDocumentTopics` 亦受文档可见性与
  topic fence 保护。`FindByTopicID` 按 `topic_documents.created_at DESC, documents.id ASC`
  返回基线 `NotebookDocument` 字段集（含 `associated_at`），`type` 过滤采用基线等价集
  （`markdown`/`text/markdown`/`text/x-markdown`/`agent/document`/`custom/document` 互通；
  `article`/`note`/`report`/`agent/plan` 等严格同类型）。文档翻回 private 后自动从队友
  列表与关联查询消失。`DeleteByTopicID`/`DeleteByDocumentID` 校验文档可见后删除；
  topic/document 硬删由 FK 级联清理 junction。`ListByTopic` 提供 `(associated_at DESC,
  document_id ASC)` keyset 分页（default 50/max 200，返回 `next_cursor` 与匹配总数），
  `FindByTopicID` 保留全量兼容入口。
- **错误与信息脱敏**：新增 `ErrDocumentNotFound`、`ErrModerationExpired`；冲突/引用/
  无效输入分类复用既有 `Error` 类型（仅 op/分类/SQLSTATE/约束名，不含 SQL、绑定值、
  驱动消息）。`context.Canceled/DeadlineExceeded` 透传；nil DB → `ErrNilDB`。
- **本轮缺口（LOBE-829 后）**：mention 通知投递与 “mentions of me” 查询、`WatchEvents`
  流式事件、TopicAnalysis/TopicGoal/Workflow、实时编辑锁不在范围；assistant 锚定摘录未复制
  conversation-flow 语义；文档更新/删除本体由 knowledge/Notebook 服务承担。TrashService
  注册/清理与 edge 路由/中间件/`cmd/lobe-core` 装配已由后续任务补齐（当前 conversation
  域 9/9 服务已挂载）；RBAC 审核、`findVerbatimTwin` 去重创建、agentShare 作用域与文档
  列表分页已补齐。

### 8.4 真实 PG 测试

复用 `lobe_native_conversation_store_*` 临时库（Goose 全量迁移，结束 DROP 并检查残留，
不触碰 `lobechat_test_hl`，`-p 1`）：

| 测试 | 覆盖 |
| --- | --- |
| `TestTopicCommentStoreCreateFindUpdateDeleteRoundTrip` | 创建全字段/trim/`tcm_` id/时间戳、幂等 clientId、跨作者/topic 隔离、mention 过滤 diff、锚定 preview（含 emoji 边界截断/role）、回复单层/锚点/缺失引用/跨 topic 校验、更新校验/清 editorData、跨 user/workspace/personal/visitor 可见性、硬删/非作者/缺失 no-op、nil DB |
| `TestTopicCommentStoreThreadsRepliesPaginationSummaryAndTombstoneGC` | 线程/回复游标分页、message 过滤、回复计数、summary 总数与按消息计数、墓碑删除/冻结更新/重复删除、最后回复 GC 根、审核移除/仅记录 moderator 恢复/过期窗口、 moderated 读取谓词 |
| `TestTopicCommentStoreCascadeAndFKBehavior` | 删除锚定 message 后 `message_id` 置 NULL 保留 `anchor_preview`、删除 topic 级联评论/mention、硬删后幂等键复用、错误不泄露 SQL/绑定值 |
| `TestTopicDocumentStoreAssociateGetListDisassociateAndScope` | personal/workspace 关联往返与幂等、缺失/跨 scope/private/visitor/trashed/agentShare 文档与 topic 校验、按关联时间排序投影、metadata/字段、类型等价过滤、文档翻 private 隐藏、反向 topic 列表、解挂/批量删除幂等与可见性、topic/document 级联、nil DB |
| `TestTopicCommentStoreModerationOverride` | 记录 moderator 恢复、RBAC `allowAnyModerator=true` 恢复他人审核、`false` 严格拒绝、过期窗口、审核行读取谓词 |
| `TestTopicDocumentStoreCreateTwinPaginationAndAgentShareScope` | `findVerbatimTwin` 等价/区分 kind、去重复用、创建 UTF-16 统计与 provenance 清洗、keyset 分页/总数/同时间 tie-break、非法游标/limit、agentShare share/visitor/topic 精确隔离与创建 provenance |
| `TestDuplicateAndBranchCopyMessageSubtables` | Clone/Fork/Branch 复制 `messages_files`/`message_translates`/`message_tts`/`message_queries`/`message_query_chunks`/`message_chunks`，workspace 角色作用域（含跨成员行）与 personal 过滤，query UUID 重映射，源行不变 |
| `TestUpdateModelPinMigratesLegacyReasoningKeys` | per-model legacy reasoning 迁移、幂等、未知模型单 key/冲突、generic 保留、无 legacy 透传、省略 reasoningConfig 丢弃旧 pin |

## 9. TrashService 回收站持久化（L3 conversation 域 E）

本轮新增 `store/trash_records.go`、`store/trash_store.go`、`store/trash_restore.go`、
`store/trash_purge.go`、`store/trash_resources.go`，并在 `topic_delete.go`、
`message_delete.go`、`thread_trash.go`、`topic_comment_trash.go`、
`topic_document_trash.go` 中把既有软删/恢复/删除/purge 路径与 `public.trash_items`
事务化联动；无新增 schema/migration。

### 9.1 Schema 与基线映射

| 对象 | 真实 PG schema（`db/schema.sql`） | 基线模型 / 文档 |
| --- | --- | --- |
| `public.trash_items` | `db/schema.sql:4950-4966`：`id uuid DEFAULT gen_random_uuid()` PK、`resource_type`、`resource_id`、`title`、`meta jsonb`、`root_id uuid` 自引用 `ON DELETE CASCADE`、`user_id NOT NULL`、`workspace_id`、`deleted_by_user_id`、`deleted_at NOT NULL DEFAULT now()`、`expires_at NOT NULL`、`created_at`、`project_id`；唯一 `(resource_type, resource_id)` `:15361-15364`；root 列表索引 `:15354-15361` / `:15382-15385`、过期索引 `:15347-15350`；FK `:22814-22842` | `packages/database/src/models/trash.ts`（`registerMany` upsert/child DO NOTHING/30 天 TTL/private snapshot）、`packages/database/src/schemas/trash.ts`、`docs/development/soft-delete-recycle-bin-design.md` |
| `public.topics` / `messages` / `threads` | 均带 `deleted_at` + `is_deleted`（含于 `TRASH_AWARE_TABLES`）；`messages.topic_id` / `threads.topic_id` / `topic_comments.topic_id` / `topic_documents.topic_id` FK 均 `ON DELETE CASCADE`，`messages.parent_id` / `threads.parent_thread_id` `ON DELETE SET NULL` | `models/topic/trash.ts`、`models/message/trash.ts`、`apps/server/src/services/trash/{index,handlers/topic,handlers/message}.ts` |
| `public.topic_comments` | `deleted_at` 墓碑 + `moderated_at`/`moderated_by_user_id`/`moderation_expires_at`；无 `is_deleted`；`topic_comment_mentions` FK CASCADE；`parent_comment_id` FK NO ACTION | `TopicCommentStore.ModerateRemove` / `RestoreModerated`；本轮将 moderation 可恢复路径注册到 `trash_items` |
| `public.topic_documents` | junction 无软删列，PK `(document_id, topic_id)`；topic/document FK CASCADE | 基线不单独入库；本轮支持 `topicDocument` 暂存：以 `<topic_id>:<document_id>` 为 `resource_id`，`meta={topicId,documentId,userId,workspaceId?,createdAt}`，事务内删除 junction 行并注册 root，恢复时重建 |

### 9.2 导出 API

```go
type TrashStoreOptions struct { UserID string; WorkspaceID *string; Clock func() time.Time }
func NewTrashStore(db *sql.DB, opts TrashStoreOptions) *TrashStore
func (s *TrashStore) List(ctx, TrashListParams) (TrashListResult, error)
func (s *TrashStore) CountByType(ctx, resourceTypes []string) (map[string]int64, error)
func (s *TrashStore) Restore(ctx, itemIDs []string) ([]*TrashItemRecord, error)
func (s *TrashStore) Purge(ctx, itemIDs []string) (TrashPurgeResult, error)
func (s *TrashStore) Empty(ctx, EmptyTrashParams) (EmptyTrashResult, error)
func (s *TrashStore) TrashResources(ctx, resources []TrashResourceSpec) ([]*TrashItemRecord, error)
func (s *TrashStore) FindRootsByIDs(ctx, ids []string) ([]*TrashItemRecord, error)
func (s *TrashStore) FindRootByResource(ctx, resourceType, resourceID string) (*TrashItemRecord, error)

// 既有 store 扩展/联动
func (s *TopicStore) SoftDelete* / Restore / Purge / Delete*  // 同步注册/清理 trash_items
func (s *MessageStore) SoftDelete / Restore / Purge / Delete* // 注册 root + tool companion child
func (s *ThreadStore) SoftDelete / Restore / Purge / FindTrashedByIDs
func (s *TopicCommentStore) ModerateRemove / RestoreModerated // 注册/移除 topicComment root
func (s *TopicDocumentStore) trashAssociationTx / restoreAssociationTx // 内部暂存/恢复
```

`TrashItemRecord` 镜像整行 `public.trash_items`；`meta` 解码为 JSON object；
标题按 `core.TrashTitle` trim/截断（message/comment 120 runes，topic/thread/doc 原长度）。

### 9.3 事务、幂等与作用域

- **注册**：root `INSERT … ON CONFLICT (resource_type, resource_id) DO UPDATE`（刷新
  `deleted_at`/`deleted_by_user_id`/`expires_at`/`meta`/`title`，强制 `root_id=NULL`，
  保留首次 `project_id`），`WHERE` 限定 user/workspace 相同，避免跨 scope 抢占冲突行；
  child `ON CONFLICT DO NOTHING` 保留“先独立入回收站”的子项。`expires_at = deleted_at + 30d`。
- **同事务联动**：Topic `SoftDelete*` 在 stamp 事务内注册 root；Message `SoftDelete` 在
  重挂子节点/stamp 事务内注册每请求 message root，并把它拉入的 tool-result companion
  作为 `root_id` child（`meta.messageTree={parentId,childIds}`）；Thread `SoftDelete`
  同事务注册；`TopicCommentStore.ModerateRemove` 同事务注册（窗口 30d）；TopicDocument
  暂存删除 junction + 注册同一事务。任一注册失败整体回滚（含源表 stamp/重挂/暂存删除）。
- **恢复**：按 `trash_items.id` 批量原子恢复；请求项必须为 caller 可管理的 root
  （缺失/越域/子项 → `ErrTrashItemNotFound`）。依赖项（message 的 trashed parent/topic、
  thread 的 trashed topic/parent、comment topic、topicDocument topic/document）在单事务内
  多轮重试；无进展则 `ErrTrashParentTrashed` 全批回滚。恢复清除源表软删/审核字段并移除
  对应 registry root；message root 连同其 companion child 一并恢复并回挂
  `meta.messageTree.childIds`。评论超审核窗口返回 `ErrModerationExpired`。
- **彻底删除 / 清空**：`Purge` 原子校验并删除 roots：topic 仅删 `is_deleted IS TRUE`
  行（FK 级联 messages/threads/topic_comments/topic_documents），并在删除前清理其下所有
  子资源（含此前独立入 bin 的 message/thread/comment roots）的 registry 行；message root
  连同 companion child 删除；thread/comment 仅删仍 trashed/审核中的源行；comment 有回复时
  返回 `ErrTrashPurgeBlocked`；topicDocument 仅移除 registry（关联在暂存时已删）。
  `Empty` 按 `(deleted_at,id)` 取最多 `limit`（默认 200、上限 1000）根原子 purge，
  返回 `removed_item_ids`/`purged_count`/`has_more`；`expired_only=true` 仅匹配
  `expires_at <= now`。
- **批次入 bin**：`TrashResources` 支持 `topic`/`message`/`thread`/`topicComment`
  （owner moderation，不能审核自己的评论）/`topicDocument`（`<topic_id>:<document_id>`）；
  同请求去重后按序处理，已由 caller 入 bin 的资源幂等返回原 root；任一资源缺失、不可见
  或由他人入 bin 则整批回滚并返回 `ErrReferenceViolation`。
- **作用域/越权**：`trash_items` 统一按
  `COALESCE(deleted_by_user_id, user_id)=caller` + personal `user_id=caller AND
  workspace_id IS NULL` / workspace `workspace_id=ws` 过滤。`List`/`Count` 仅返回
  caller 删除的 roots（children 不列出），`Restore`/`Purge`/`Empty` 对越域 id 一律
  NotFound 且不泄露存在性；`TrashResources` 的源资源校验复用各 store 既有
  personal/workspace/visibility/private/visitor/agentShare 作用域。
- **硬删路径清理**：Topic/Message/Thread 的现有硬删（含 batch/DeleteAll）与 comment
  Delete、topicDocument Disassociate/DeleteBy* 均在同事务清理对应 registry 行；删除 root
  时未同时删除的 children 会被提升为独立 root，避免误丢其它回收站条目。
- **错误**：新增 `ErrTrashItemNotFound`、`ErrTrashParentTrashed`、`ErrTrashPurgeBlocked`；
  现有 `Error` 仍仅暴露 op/分类/SQLSTATE/约束名，不泄漏 SQL/绑定值/驱动消息。

### 9.4 差异与缺口

- **无统一跨域 TrashService**：agent 域现有 `TrashAgents` 直接写同一 `trash_items`
  （`agent` root + `topic`/`message` child）；本域 `TrashService` 仅识别 conversation 5 类
  roots，不列出/操作 agent/widget/task 等类型。agent 软删级联下新增的 thread/comment/
  topicDocument 子项不会由 agent purge 清理，需后续共享 TrashService/扩展清理端口。
- **workspace 角色/RBAC 未接入**：`kernel.ActorContext` 无 workspace role，本轮统一
  “本人按下删除的 roots 才可见/可恢复/可 purge”，未复制基线 owner/admin 管理他人
  public roots 与 private side snapshot（`meta.private` 未写入）。
- **Topic 子表注册策略**：与基线一致，topic 软删不逐个 stamp/注册 messages/threads/
  comments/topic_documents（由父可见性隐藏、purge 时 FK 级联并在同事务清理其 registry
  行）；未实现 `removeFiles` / worktree / inbound webhook 等外部副作用清理。
- **TopicComment**：`DeleteTopicComment` 的 soft tombstone 语义保持不可恢复（内容已抹空）；
  仅 `ModerateRemove`（审核恢复窗口）进入 `trash_items`；LOBE-829 已接入 owner/RBAC
  `ModerateRemoveTopicComment` 与 `DeleteTopicComment` 审核分支。
- **TopicDocument**：以暂存行实现独立入 bin/恢复，非基线行为；文档/知识域删除导致的
  junction 级联不会主动清理本域已暂存的 `topicDocument` registry 行（需 prune/扩展）。
- **过期清理**：提供 `Empty(expired_only=true)`，未实现后台定时 sweep worker 与批量
  时间预算。
- **未在范围**：S3/File 清理、worktree/inbound webhook 外部副作用、RBAC 定时任务；统一跨域 TrashService 与 edge/cmd 装配已由 LOBE-824 补齐（见 §18）。

### 9.5 真实 PG 测试

复用 `lobe_native_conversation_store_*` 临时库（Goose 全量迁移，结束 DROP 并查残留，
不触碰 `lobechat_test_hl`，`-p 1`）：

| 测试 | 覆盖 |
| --- | --- |
| `TestTrashStoreTopicAndMessageRegistrationRestoreIdempotence` | topic 软删注册/30d 过期/重复软删幂等/跨用户 list+restore+purge 拒绝/恢复/TrashResources 幂等；message root + tool companion child 注册/meta messageTree/列表不计 child/恢复回挂/purge 级联 |
| `TestTrashStoreCascadeAndAssociatedTableConsistency` | topic 软删隐藏 message/thread/comment/topic_document；恢复后关联恢复；purge topic 清理全部子表+独立 message root registry；硬删 topic 清理级联 message registry |
| `TestTrashStoreThreadCommentDocumentAndParentGuard` | thread/comment/topicDocument 批量入 bin、列表/计数、逆序恢复与关联时间重建；children+topic 同批入 bin；parentTrashed 拒绝并回滚；多轮依赖恢复；带回复审核评论 purge 阻塞与移除回复后 purge |
| `TestTrashStoreExpiryEmptyAndAtomicBatchRollback` | 过期筛选/批量 limit+has_more；缺失 id 批量 purge/restore 全批回滚；message 在 trashed topic 下 parentTrashed 回滚与同批依赖恢复 |
| `TestTrashStoreRegistrationFailureRollsBackSourceMutation` | `trash_items` 触发器强制失败：topic/message/thread 软删与 topicDocument 暂存全部回滚（源行无 stamp、junction 保留、registry 0 行） |
| `TestTrashStoreWorkspaceIsolationAndOwnership` | workspace 本人删除归属；队友/其它 workspace/personal 不可 list/count/restore/purge；跨 scope TrashResources 拒绝且不修改源行 |

## 10. Channel 持久化（L3 conversation 域 F，LOBE-776）

### 10.1 文件与表映射

| 文件 | 职责 |
| --- | --- |
| `channel_records.go` | 7 张表的记录结构（Channel/Member/Message/Thread/Reaction/Pin/Favorite）、创建与 patch 输入、查询参数、列投影与扫描、JSONB/JSON string array 编解码 |
| `channel_scope.go` | `ChannelStore` 构造与 options、personal/workspace 边界 SQL、活跃 user 成员访问解析、引用校验（users/agents/projects/channels/成员 id）、行锁递增 channel `sequence`/`version` |
| `channel_errors.go` | Channel 专属 sentinel、not-found/forbidden/state 错误构造、唯一约束名 → 冲突 sentinel 映射 |
| `channel_store.go` | `channels` CRUD/列表/软删/恢复/purge + `channel_members` 增删改查、owner 守卫、角色提升/成员再激活 |
| `channel_message_store.go` | `channel_messages` 发送/读取/列表/编辑/删除、sequence 分配、sessionless 成员引用校验 |
| `channel_thread_store.go` | `channel_threads` CRUD/软删、thread 归档拦截、`channel_message_reactions`、`channel_message_pins`（5 条上限） |
| `channel_favorite_store.go` | `channel_message_favorites` 快照写入、按用户隔离的删除与分页列表 |

表：`public.channels`、`public.channel_members`、`public.channel_messages`、
`public.channel_threads`、`public.channel_message_reactions`、
`public.channel_message_pins`、`public.channel_message_favorites`（字段/约束/索引严格按
`db/schema.sql`，无新迁移）。ID 生成：channel `chn_<12>`、thread `cht_<12>`；member/
message/reaction/pin/favorite 使用 PG `gen_random_uuid()`（message 支持显式合法 uuid）。

### 10.2 作用域与权限

- Store options 为 `UserID` + `WorkspaceID`；personal 边界 `workspace_id IS NULL`，
  workspace 边界 `workspace_id = ws`。在边界内还要求 caller 在目标频道存在
  `actor_type='user' AND user_id=caller AND status='active'` 的 `channel_members` 行；
  非成员/跨域/已软删频道统一 `ErrChannelNotFound` 或 `(nil,nil)`（不泄露存在性），
  成员存在但角色/所有权不足返回 `ErrChannelForbidden`。
- 创建频道同事务写入 caller owner 成员；之后成员仅通过 owner/admin 角色管理，仅 owner
  可授予/修改 owner；`ensureOtherActiveOwner` 阻止最后一个 active owner 被移除/降级/
  设为非 active。成员个人字段（nickname/remark/pinned/hidden/section_id/section_sort/
  pinned_at/last_read_sequence/metadata）允许本人更新；role/status/name/description/
  config 需 owner/admin。
- 消息/线程：消息作者或 owner/admin 可编辑/删除；线程创建者或 owner/admin 可更新/软删；
  频道 archived 状态拒绝发送新消息（`ErrChannelArchived`），归档 thread 拒绝新回复
  （`ErrChannelThreadArchived`）；所有引用的 thread/reply/member 必须属于同一频道。
- 唯一/冲突 sentinel：`ErrChannelIDConflict`、`ErrChannelDirectConflict`、
  `ErrChannelAgentPairConflict`、`ErrChannelMemberIDConflict`、
  `ErrChannelMemberUserConflict`、`ErrChannelMessageIDConflict`、
  `ErrChannelMessageRequestKeyConflict`、`ErrChannelMessageSequenceConflict`、
  `ErrChannelThreadIDConflict`、`ErrChannelThreadRootConflict`、
  `ErrChannelReactionConflict`、`ErrChannelPinConflict`、`ErrChannelFavoriteConflict`，
  均同时 `errors.Is(err, ErrConflict)`；`ErrChannelPinLimitReached`、`ErrChannelArchived`、
  `ErrChannelThreadArchived`、`ErrChannelForbidden` 为状态/权限 sentinel。
- 级联策略：`Purge` 依次删除 thread 消息、threads、剩余消息、channel（FK 级联
  members/grants/jobs；favorites 的 `channel_id`/`message_id` SET NULL 保留快照）；
  `DeleteMessage` 清理 rooted threads/thread 消息并依赖 FK 清理 reactions/pins、置空
  favorites.message_id；`SoftDelete` 只标记 channel 软删，`Restore` 清两列；`SoftDeleteThread`
  仅标记 thread 软删，允许同 root 新建 live thread（partial unique index）。

### 10.3 差异与缺口

- `channel_members` 的 `section_id` 只做 FK 约束，没有 `channel_sections` 表的管理 store/
  RPC；member 更新可通过 id 绑定已有 section。
- `channel_messages` 无 attachments/files/mentions 通知/jobs 路由投递实现；
  `channel_message_files`、`channel_jobs`、`channel_*_grants`、`channel_audit` 不在本轮。
- 消息发送方固定为当前认证用户（`user_id=caller`），未实现 Agent 身份发消息/回复
  （`routing_status='reply'` 被拒绝）；`routing_status/source/reason/attempt` 作为可写元
  数据保存但不执行决策路由。
- 加入成员校验目标 user 存在及 workspace 成员（LOBE-830 见 §19）；agent 目标校验
  caller 作用域内 agent；workspace 成员/RBAC 围栏与 `viewer` 写限制已补齐。
- 频道软删/线程软删现于事务内注册 `trash_items`（channel root + channelThread child）
  并接入统一 TrashDomainPort（LOBE-830 见 §19）；purge 清理 registry 与源行。
- 读取到未知枚举/非法时间戳会返回映射错误（API 侧 Internal）；写侧在 store/app/API
  三层拒绝未知枚举。

### 10.4 真实 PG 测试

复用 `lobe_native_conversation_store_*` 临时库（Goose 全量迁移，结束 DROP 并查残留，
不触碰 `lobechat_test_hl`，`-p 1`）：

| 测试 | 覆盖 |
| --- | --- |
| `TestChannelStoreChannelCRUDScopeAndConflicts` | 频道全字段/默认值/生成 id、project/agent/peer 引用校验、direct 必须 private、direct/agent pair/id 唯一冲突、非成员与跨用户隔离、成员加入/自助更新/管理员提升/owner 授予守卫、成员过滤/再激活、频道过滤/分页、更新清 NULL、软删/恢复/owner 守卫、workspace 边界隔离 |
| `TestChannelStoreMemberGuardsAndAgentMembers` | 最后 owner 不可退出/降级/清 role、admin 不能触碰 owner、owner 转移与退出、admin 自退、agent 成员 shape/config 校验、再激活与冲突、agent role/config 清空拒绝、成员 misc 字段、缺失 user 引用 |
| `TestChannelStoreMessagesThreadsReactionsPinsCascade` | 消息 sequence/version/requestKey/显式 id 冲突、成员 mention/reply 校验、routing reply 拒绝、分页/游标/过滤、作者 vs owner 编辑/删除权限、thread root 唯一/引用/follower/归档回复拒绝、软删 thread 后重建、reaction 唯一/列举/删除、pin 上限 5/重复/thread 消息拒绝/取消 pin、favorite 唯一/用户隔离/快照、删除根消息级联 thread+消息+reaction+pin+favorite SET NULL、purge 级联与 favorite 保留、跨 workspace 隔离/archived 发送拒绝/读取仍可用 |

### 10.5 门禁

```bash
go test -p 1 -count=1 ./internal/domain/conversation/...
go vet ./internal/domain/conversation/...
golangci-lint run ./internal/domain/conversation/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 11. Channel Ops 持久化（L3 conversation 域 G，LOBE-783）

### 11.1 文件与表映射

| 文件 | 职责 |
| --- | --- |
| `channel_ops_records.go` | 7 张表记录结构、输入/查询参数、列投影与扫描（sections/message files/member grants/agent grants/credential grants/jobs/audit） |
| `channel_section_store.go` | `channel_sections` 创建/读取/全量列表/更新/删除/事务重排；scope 内名称唯一、`sort` 重排；删除经 FK 置空 `channel_members.section_id` |
| `channel_file_store.go` | `channel_message_files` 挂载/解除/列表；校验 files 行在 caller scope 未软删、消息作者或 owner/admin 权限、sort_order 递增/显式值、联表返回文件元数据、维护 channel/message version |
| `channel_grant_store.go` | `channel_member_grants` 与 `channel_agent_grants` 创建/查询/分页过滤/decision/revoke、状态机与 live scope 唯一；device owner / agent owner 权限守卫 |
| `channel_credential_grant_store.go` | `channel_credential_grants` 创建/读取/分页过滤/撤销/resolve；scope 约束、过期校验、使用计数/最后使用元数据、grantor/频道成员权限与 workspace 边界 |
| `channel_job_store.go` | `channel_jobs` 创建（queued，不执行）/读取/分页过滤/状态迁移/取消；同频道 member/message/thread/requester 校验、delivery 与 operation 唯一、终态守卫、取消 publication_revoked |
| `channel_audit_store.go` | `channel_audit` 只追加（owner/admin）与分页过滤查询（活跃成员），无更新/删除方法 |
| `channel_errors.go`（扩展） | 新增 Section/File/Grant/Job sentinel 与约束名冲突映射 |
| `channel_store.go`（修改） | `Purge` 先清理 jobs/grants 再清 thread/message，避免 `channel_jobs_thread_fk` 等 NO ACTION FK 阻塞 |

表：`public.channel_sections`、`public.channel_message_files`、`public.channel_member_grants`、
`public.channel_agent_grants`、`public.channel_credential_grants`、`public.channel_jobs`、
`public.channel_audit`（字段/约束/索引按 `db/schema.sql`，无新迁移）。

### 11.2 作用域/权限/错误语义

- 所有频道内操作要求 caller 在同 scope 频道为 `actor_type='user' AND status='active'`
  成员；非成员/跨域返回 `ErrChannelNotFound` 或 `(nil,nil)`；角色/所有权不足返回
  `ErrChannelForbidden`。
- Sections 仅 `user_id=caller` 且 personal `workspace_id IS NULL` / workspace
  `workspace_id=ws`；名称在 scope 内唯一（应用层冲突 `ErrChannelSectionNameConflict`），
  `ReorderSections` 要求 id 无重复且覆盖 scope 全部 section，否则 `ErrInvalidInput` /
  `ErrChannelSectionNotFound`。
- Files：消息作者或 owner/admin 可挂/解；files 引用需 `files.user_id=caller` 且同
  workspace 边界、`is_deleted IS NOT TRUE`；重复 `(message_id,file_id)` 映射
  `ErrChannelMessageFileConflict`，缺失消息 `ErrChannelMessageNotFound`；删除消息/频道
  由 FK CASCADE 清理附件。
- Member grants：requested_by 为 caller 成员行，device_owner 必须为同频道活跃 user 成员；
  member 唯一冲突 `ErrChannelMemberGrantConflict`；仅 device owner 可决定（批准/拒绝）和
  撤销；非 pending 决定/非可撤销状态返回 `ErrChannelGrantNotDecidable`；已撤销撤销幂等。
- Agent grants：目标必须为同频道 agent 成员，owner 由 `agents.user_id` 派生；grantee/thread
  必须属于同频道；live `(member, coalesce(grantee), coalesce(thread))` 在 pending/approved
  唯一（`ErrChannelAgentGrantConflict`）；仅 owner 可决定/撤销；revoked 行释放 live scope。
- credential grants：grantor=caller，workspace=store scope；scope 约束
  `once` 禁止 `expires_at`、`thread` 需 channel+thread、`channel` 需 channel 且不得带 thread、
  `agent` 禁止 channel/thread；`expires_at` 必须晚于当前时钟；agent/channel/thread/requester
  引用按 scope 校验；live scope 唯一（revoked 与 once 除外）；仅 grantor 可 Get/List/Revoke，
  resolve 允许 grantor 或绑定频道活跃成员，revoked/expired 分别返回
  `ErrChannelCredentialGrantRevoked` / `ErrChannelCredentialGrantExpired`，成功递增
  `use_count` 并写 `last_used_at/last_used_by/last_operation_id`。
- Jobs：目标 agent 成员、message、thread、requester 必须同频道；requester 缺省为 caller
  成员，显式指定其他 requester 需 owner/admin；`(message_id,member_id)` 唯一
  `ErrChannelJobDeliveryConflict`，operation_id 唯一 `ErrChannelJobOperationConflict`，
  (channel_id,id) 唯一 `ErrChannelJobConflict`；状态机 only queued→running/failed/cancelled/
  merged、running→completed/failed/cancelled/silent，终态不可迁移 `ErrChannelJobTerminal`；
  running 首次设置 claimed_at；cancelled/failed 设置 publication_revoked；取消幂等于已取消；
  requester 用户或 owner/admin 可管理。
- Audit：仅 owner/admin 追加，空 event/target 拒绝，details 默认 `{}`；活跃成员分页查询
  event/target 过滤；无更新/删除入口。
- 冲突/状态/引用/非法输入均沿用 `ErrConflict`/`ErrInvalidInput`/`ErrReferenceViolation`
  分类及 sentinel，供 API 映射稳定 Connect 码，不泄露 SQL/绑定值。

### 11.3 真实 PG 测试与缺口

| 测试 | 覆盖 |
| --- | --- |
| `TestChannelStoreSectionsCRUDScopeReorderAndUnique` | chunk/唯一名称/personal-workspace 隔离/列表排序/更新/重复重排错误/完整重排/删除与 member.section_id FK SET NULL |
| `TestChannelStoreMessageFilesAttachPermissionMetadataCascade` | 挂载元数据联表/自动递增与显式 sort_order/重复冲突/文件所有权与软删引用/作者或 owner 权限/解除/非成员隔离/消息删除级联 |
| `TestChannelStoreMemberAndAgentGrantsPermissionsAndConflicts` | member grant 创建/pending/冲突/device owner 守卫/decide/revoke/幂等/分页过滤；agent grant owner 派生/引用校验/live scope 唯一/owner 守卫/decide/revoke/释放 scope |
| `TestChannelStoreCredentialGrantsScopeRevokeExpiryAndIsolation` | 四种 scope 约束/重复 live 冲突/invalid 输入/引用缺失/非成员隔离/once 可重复/resolve 使用计数与频道成员权限/撤销与幂等/重建/可控时钟过期/Query 默认过滤与 includeExpired/workspace 隔离 |
| `TestChannelStoreJobsAuditLifecycleCascadeAndIsolation` | job 创建默认值/引用校验/delivery 冲突/非成员与跨 requester 权限/Get/Query 过滤分页/状态迁移与终态/blocked 元数据/取消幂等/权限；audit 追加权限/空输入/默认 details/查询过滤分页/非成员隔离/purge 级联清理 jobs+audit+grants+attachments |

缺口：sections/message files 列表分页已由 LOBE-830 补齐（见 §19）；jobs 仅持久化状态不
执行/不 claim/不调度 worker；audit 无外部分发/导出；credential 值本身不入库
（仅 grant 元数据）；member/agent grant 冻结 schema 无 expiry 列（仅
credential grant 按 `expires_at` 过期）；channel/channelThread 已通过
ChannelTrashPort 接入统一 TrashService（见 §19）；服务已由
`internal/edge/assembly/runtime.go` 挂载。

## 12. Meeting 持久化（L3 conversation 域 H，LOBE-788）

### 12.1 文件与表映射

| 文件 | 职责 |
| --- | --- |
| `meeting_records.go` | 四张表记录结构、Create/Update/Patch/Query 参数、列投影与扫描、JSONB minutes 字段编解码、分页默认/上限常量 |
| `meeting_scope.go` | personal/workspace 可读与可管理 scope（含活跃 workspace 成员围栏）、requireWriteAccess（role >= member）、meeting 可见/可管理锁、分页/枚举过滤校验、音频文件与文档可见性校验、speaker 引用解析、minutes 引用 segment 归属校验 |
| `meeting_store.go` | `meetings` 创建/读取/detail/分页过滤/更新/删除、全部生命周期迁移（pause/resume/finish/attachAudio/completeRefinement/start+complete+failRefine/start+failMinutes/completeMinutes）、`local_audio_path` 脱敏、FK 级联 |
| `meeting_speaker_store.go` | `meeting_speakers` 创建/读取/分页列表/更新 label+display_name/删除（FK SET NULL 清 segment.speaker_id） |
| `meeting_segment_store.go` | `meeting_segments` 单条创建/批量 append upsert/读取/分页过滤（source/speaker）/更新（speaker/时间轴/text）/删除，speaker label 首次使用自动建行；删除/更新触及 meeting.updated_at |
| `meeting_minutes_store.go` | `meeting_minutes` 读取/分页过滤（meeting/document）/Save upsert patch/Update 乐观并发版本（expected_updated_at）/Delete，patch 三态与文档/引用校验，Save 在 summarizing 时推进 ready |
| `meeting_errors.go` | 新增 Meeting sentinel（NotFound/SpeakerNotFound/SegmentNotFound/MinutesNotFound/Forbidden/State/MinutesVersionConflict/AudioNotFound 与约束冲突）并接入 `errors.go` conflictSentinels |

表：`public.meetings`（`db/schema.sql:3319-3339`，FK user/workspace/audio_file、索引
user+workspace+created_at / workspace+created_at / audio_file_id）、`public.meeting_speakers`
（`:3304-3312`，唯一 `(meeting_id,label)`）、`public.meeting_segments`（`:3285-3297`，
唯一 `(meeting_id,source,seq)`、speaker_id FK SET NULL）、`public.meeting_minutes`
（`:3265-3278`，唯一 `meeting_id`、document_id FK SET NULL、chapters/decisions/action_items/
keywords JSONB 默认 `[]`）；无新迁移。

### 12.2 作用域/权限/错误语义

- Scope：personal `user_id=caller AND workspace_id IS NULL`；workspace 沿用
  `buildWorkspaceWhere` 可见性（`visibility IS NULL OR public OR (private/owner AND
  user_id=caller)`）并叠加 `workspace_members` 活跃成员（`deleted_at IS NULL`）围栏；
  non-member 读为空/NotFound。写操作在 workspace 模式要求活跃成员角色
  `member/admin/owner`（viewer 与 non-member 返回 `ErrMeetingForbidden`），personal 模式放行。
- 归属：所有 meeting 写入（update/delete/生命周期/音频/speaker/segment/minutes）先
  `SELECT ... FOR UPDATE` 锁定 `manageable` meeting（readable AND user_id=caller）；不存在、
  不可见或非创建者返回 `(nil,nil)`（API NotFound）；子资源更新/删除同样先锁 meeting 再按
  `(meeting_id,id)` 操作。
- 子资源围栏：Find/Query speaker/segment 要求 meeting 可见，否则 `ErrMeetingNotFound`；
  minutes Get/List 走 readable meeting join，不可见不返回；`local_audio_path` 在读取时对
  非创建者脱敏为 nil。
- 状态机：pause `recording→paused`；resume `paused→recording`；finish 仅 live
  （`recording/paused`），有 audio（file 或 local）→transcribing 否则 uploading；
  attach audio 清空另一位置且 `uploading→transcribing`；completeRefinement
  `transcribing→summarizing`；startRefine 允许 failed/ready/transcribing 且清 error；
  completeRefine 仅 transcribing、替换全部 refine 片段并推进 ready/summarizing；failRefine
  仅 transcribing→failed 写 error；startMinutes 允许 ready/summarizing 且清 error；
  completeMinutes 要求 ready/summarizing 并保存 minutes→ready+清 error；failMinutes 要求
  ready/summarizing 并写 error 保持 ready；非法迁移 `ErrMeetingState`。
- 校验：title trim 1..255；platform web/desktop；realtime cloud/local/none；refine cloud/local；
  language auto/en/zh；visibility private/public；segment source realtime/refine，
  `0 <= start_ms <= end_ms <= 86400000`，seq>=0，text<=10000，append 批<=500；speaker label
  trim 1..64、display_name<=255（空白清空）；minutes chapters/decisions/action_items 各<=200，
  chapter title 1..255 + segmentIds<=200，decision text<=2000，action item id<=64/text<=2000/
  status suggested/created/dismissed/可选字段长度约束，keywords<=50 且每项 1..64，
  summary<=20000、model<=255；audio local path<=4096；`error` code/stage 枚举校验。
- 冲突/引用：`meetings_pkey`→ErrMeetingIDConflict；speaker pkey/label unique→
  ErrMeetingSpeakerIDConflict/ErrMeetingSpeakerLabelConflict；segment pkey/seq unique→
  ErrMeetingSegmentIDConflict/ErrMeetingSegmentSeqConflict；minutes pkey/meeting unique→
  ErrMeetingMinutesIDConflict/ErrMeetingMinutesMeetingConflict；均包装 ErrConflict。缺失/越域
  引用返回 ErrReferenceViolation（音频文件缺失 ErrMeetingAudioNotFound，document 缺失
  ErrDocumentNotFound）；minutes 乐观并发失败 ErrMeetingMinutesVersionConflict（包装
  ErrConflict）。
- 级联：删除 meeting 由 FK 删除 speakers/segments/minutes；删除 speaker 由 FK 置空
  `meeting_segments.speaker_id`；删除 minutes 仅删分钟行保留 meeting。

### 12.3 真实 PG 测试与缺口

| 测试 | 覆盖 |
| --- | --- |
| `TestMeetingStoreMeetingsCRUDScopePaginationLifecycle` | meetings CRUD/默认值与显式字段/创建校验/ID 冲突、personal/workspace 可见性与活跃成员围栏、private/public 过滤、分页/limit/offset/非法过滤、viewer/non-member 写权限、creator-only 更新/删除、local_audio_path 脱敏、detail 默认 realtime→refine 切换、pause/resume/finish/attachAudio 校验（缺/双/非音频/越域文件）、refine 替换/失败重试、minutes 完成/失败/保存状态推进、删除级联子表与重复删除 |
| `TestMeetingStoreSpeakersAndSegments` | speaker 创建/重复 label/id 生成/越权/分页/更新 label+display_name+清空/冲突/删除；segment 创建校验/来源/时间轴/text/speaker 归属与双引用、append 批内后写覆盖与重试幂等/空批/超限/自动建 speaker、列表过滤 source/speaker/排序/分页、更新 speaker/时间轴/text/越域 speaker/清空 speaker、删除 speaker FK SET NULL、删除 segment |
| `TestMeetingStoreMinutesSaveUpdateVersionListDelete` | minutes 校验（chapters/decisions/action items/keywords/summary/model/doc/cited segment 越域）、Save 新建/局部 patch 保留/清空字段与列表、document 可见性（越域/软删/agentShare）、Update 乐观并发（成功/陈旧冲突/空 patch/缺失/越域）、Get/List 过滤分页隔离、Delete 幂等与 meeting 保留 |

缺口：音频文件对象存储/URL/删除回收、restricted knowledge base 守卫、真实转写/纪要生成、
外部会议平台、实时推送、日历邀请未实现；服务已由 `internal/edge/assembly/runtime.go` 挂载，meeting 类型暂未纳入统一跨域 TrashService；minutes
引用 segment 归属与 document 可见性为原生加固；speaker/segment/minutes 列表分页为原生扩展。

## 13. Contacts / ContactRequests / Tags / EmojiPacks 持久化（L3 conversation 域 I，LOBE-792）

### 13.1 文件与表映射

| 文件 | 职责 |
| --- | --- |
| `contact_records.go` | `ContactStore` options/record/输入/查询参数/列投影与扫描；`phones text[]` 经 `to_json(phones)::text` 读取、写入用 `jsonb_array_elements_text` 还原为 `text[]`；请求/tag/assignment 记录与扫描 |
| `contact_store.go` | `public.user_contacts` CRUD/分页过滤列表；user/agent 类型校验、目标 user 存在/不可加自己校验、agent 按 caller 作用域可见性校验、phones/metadata/remark 归一化、scope 隔离、唯一冲突 |
| `contact_request_store.go` | `public.user_contact_requests` 发送（含同 scope 双向 pending 检查与 advisory lock 串行化、反向 pending 自动接受）、查询、接受/拒绝/取消状态机；接受时事务内写双向 `user_contacts` |
| `contact_tag_store.go` | `public.user_contact_tags` CRUD/列表/唯一名称；`public.user_contact_tag_assignments` 分配/解除/按联系人查标签/按标签查联系人；标签与联系人归属+当前 scope 双重校验 |
| `contact_errors.go` | 新增 Contact/Request/Tag/EmojiPack sentinel、`contactConflictSentinels` 约束名映射（通过 `errors.go` 的 `conflictSentinels` 汇入）与错误构造 helper |
| `emoji_pack_store.go` | `public.user_emoji_packs` 列表/添加/更新排序/移除；联表 `public.emoji_packs` 读取 pack 元数据、联表 `public.custom_emojis` 读取 emoji 元数据（不读写图片/对象存储）；pack 可见性与 workspace scope 校验 |
| `core/contact.go` | contact/request/tag/emoji pack 枚举校验与长度限额（remark 64、request message 200、tag name 64、color 32，UTF-16 计数） |

冻结 schema 对象：`public.user_contacts`、`public.user_contact_requests`、
`public.user_contact_tags`、`public.user_contact_tag_assignments`、
`public.user_emoji_packs`，以及只读元数据来源 `public.emoji_packs`、`public.custom_emojis`；
无新迁移。

### 13.2 作用域、状态机、冲突与级联

- **Store scope**：`ContactStoreOptions{UserID, WorkspaceID, Clock}`；`user_contacts` 与
  `user_contact_requests` 在 personal 下要求 `workspace_id IS NULL`，在 workspace 下要求
  `workspace_id = actor.workspace_id`，同时 `user_contacts` 限定 `user_id = caller`、
  requests 限定 caller 为 requester 或 addressee；跨用户/跨 scope/不存在统一按 NotFound
  处理（查询返回 nil/空/0，写入返回 `ErrContactNotFound`/`ErrContactRequestNotFound`）。
- **联系人**：`CreateContact` 校验 `type` 仅 `user`/`agent`，user 需存在的
  `contact_user_id` 且不可为自己、agent 需在 caller 当前作用域可见且未软删的 agent /
  未删除 agent（personal 仅本人 personal agent，workspace 按 visibility/user 规则），
  `remark` trim + 64 UTF-16 上限，`phones`/`metadata` JSONB 往返；`UpdateContact` 支持
  tri-state 清空 remark/description/phones/metadata，始终推进 `updated_at`；
  `QueryContacts` 支持 `type`、`tag_id`（仅 caller 本人的 tag/assignment）、`query`
  （remark/description/contact_user_id/agent_id ILIKE）、`current/page_size` 分页，按
  `(created_at DESC, id ASC)` 排序并返回 total；`DeleteContact` 仅删 caller 当前 scope 行，
  tag assignments 由 FK CASCADE 清理。
- **请求状态机**：`pending → accepted | declined | cancelled`。`SendContactRequest` 在事务内
  先校验 addressee 存在且非自己、message trim + 200 UTF-16 上限，按无序 pair + scope 取
  `pg_advisory_xact_lock`；如 caller 已有对应联系人 → `ErrContactAlreadyExists`；如已有
  caller 发出的 pending → 幂等返回原请求；如对方有 pending → 立即接受并创建双向联系人；
  否则插入 pending（`source` JSONB 保留）。`Accept` 仅 addressee 且 pending，事务内条件
  更新 `status='accepted'`、写 `responded_at/updated_at` 并 `ON CONFLICT DO NOTHING` 写入
  两条互向 `user_contacts`；`Decline` 仅 addressee、`Cancel` 仅 requester；非 pending 状态
  迁移返回 `ErrContactRequestNotPending`，非当事人返回 `ErrContactRequestNotFound`。两个
  partial unique pending 索引冲突映射 `ErrContactRequestPendingConflict`。
- **标签**：`user_contact_tags` 按 `user_id=caller` 隔离（schema 无 workspace 列，personal
  资产），名称 trim 非空 + 64 UTF-16 上限、`(user_id,name)` 唯一冲突映射
  `ErrContactTagNameConflict`；color 可清空；列表按 `(sort_order, created_at, id)` 分页。
  `AssignContactTag` 事务内校验 tag 属 caller 且 contact 在 caller 当前 scope，唯一
  `(tag_id, contact_id)` 冲突映射 `ErrContactTagAssignmentConflict`；`UnassignContactTag`
  要求双方均属 caller 当前 scope（否则 NotFound），assignment 不存在返回 0；删除 tag 或
  删除 contact 均由 FK CASCADE 清理 assignments；`ListTagsForContact`/`ListTagContacts`
  遵循 caller scope（workspace 联系人不会出现在 personal 标签列表）。
- **Emoji pack**：`EmojiPackStoreOptions{UserID, WorkspaceID, Clock}`；`user_emoji_packs`
  行仅按 `user_id=caller` 读写，联表 `emoji_packs` 返回完整 pack 元数据。pack 可访问条件
  （List/Get/Add 共用）：`removed_at IS NULL` 且 `(scope='user' AND user_id=caller) OR
  (scope='workspace' AND workspace_id=actor.workspace_id) OR visibility='public'`；List
  只展示可访问 pack 且默认隐藏 `removed_at` 非空 pack（`IncludeRemoved=true` 可见），
  scope/kind 过滤与分页（按 `u.sort_order, u.created_at, u.id`）。`GetEmojiPack` 额外读取
  `custom_emojis` 中 `removed_at IS NULL` 的元数据（id/pack_id/user_id/file_hash/name/
  keywords/bound_emojis/animated/width/height/sort_order/timestamps），按
  `(sort_order, created_at, id)` 排序，返回 `in_user_packs/sort_order`；不读取也不写入
  图片字节、对象存储或 files 表。重复添加冲突映射 `ErrEmojiPackConflict`；缺失/越权
  pack 返回 `ErrEmojiPackNotFound`；更新/删除不存在的 picker entry 返回
  `ErrEmojiPackEntryNotFound` 或影响 0 行；删除 `emoji_packs`/workspace/user 由 FK CASCADE
  清理 `user_emoji_packs` 与 `custom_emojis`。
- **错误分类**：新增 sentinel `ErrContactNotFound`、`ErrContactAlreadyExists`、
  `ErrContactUserConflict`、`ErrContactAgentConflict`、`ErrContactRequestNotFound`、
  `ErrContactRequestNotPending`、`ErrContactRequestPendingConflict`、`ErrContactTagNotFound`、
  `ErrContactTagNameConflict`、`ErrContactTagAssignmentConflict`、`ErrEmojiPackNotFound`、
  `ErrEmojiPackConflict`、`ErrEmojiPackEntryNotFound`；`Error` 仍仅含 op/分类/SQLSTATE/
  约束名，不泄漏 SQL/绑定值/驱动消息。

### 13.3 基线差异与缺口

- 基线 `ContactModel` 的 `scopeRole`（workspace member/external 角色判定、colleague vs
  external 展示差异、external contact 成员配对校验、`openTo`/`removeExternal`/
  `listExternalWorkspaces`）、`search`/`relationTo`/`listPeople`/`provide 地址簿 card`
  语义未复制；本轮严格按 `user_id=caller + workspace_id` 存储边界实现单用户 CRUD，不依赖
  `workspace_members`。
- `CreateContact` 为低层地址簿 CRUD，直接创建单条 caller 记录，不强制“只由接受请求产生”
  也不自动生成反向联系人；`AcceptContactRequest` 按基线写双向联系人；`DeleteContact` 只删
  caller 自己的单条记录（基线 `removeUser` 删除双向记录）。跨 workspace 邀请的接受按本轮
  strict scope 要求在请求所属 workspace scope 进行（基线允许 addressee 从 personal 接受
  workspace 邀请）。
- 请求接受未触发基线 `openContactConversation`/通知推送/实时好友状态；`SendContactRequest`
  未校验 `source` 中 `channelId/messageId` 是否由对方真实分享（仅保存 JSONB），也未实现
  `notifyContactRequestAfterResponse`/`notifyContactsChangedAfterResponse`。
- 联系人 agent 条目仅支持 caller 当前 scope 可见的 agent，未解析 `agent_shares` link
  share slug/shareId 加入他人 Agent；未实现 `available`/Agent 资料内联投影（RPC 返回
  `user_contacts` 行字段而非 `ContactUserProfile`/`ContactAgentProfile` 聚合）。
- 标签为 personal 资产（schema 无 `workspace_id`），跨 workspace 共用；未实现基线
  未落表的高级分组/批量排序/颜色校验（仅 trim + 长度上限）；分配未限制跨 workspace 的
  联系人集合（按当前 scope 可见性校验）。
- EmojiPack 在 LOBE-792 只覆盖 picker 关联与只读元数据；LOBE-830（见 §19）补齐
  pack/emoji CRUD、批量创建、favorites 隐式 pack、`global_files` 元数据行、发现分享
  列表与 `GetEmojiPack` 分页；仍不做图片处理/缩略图/对象存储上传。
- 未在范围：通知/推送发送、实时好友状态、外部 IM 同步、emoji 文件/对象存储上传、
  头像图片处理、workspace RBAC/角色校验、edge/`cmd/lobe-core` 装配、统一跨域 TrashService。

### 13.4 真实 PG 测试

复用 `lobe_native_conversation_store_*` 临时库（Goose 全量迁移，结束 DROP 并查残留，
不触碰 `lobechat_test_hl`，`-p 1`）：

| 测试 | 覆盖 |
| --- | --- |
| `TestContactStoreCRUDListScopeAndCascade` | user/agent 联系人全字段/默认值/trim/phones JSON 往返/metadata、重复 user/agent 冲突、self/缺失目标/非法类型/超长 remark、更新 tri-state 清空与 updated_at、跨用户/跨 workspace 读写删除隔离、列表分页/type/query 过滤、删除目标用户级联 |
| `TestContactRequestStoreStateMachineScopeAndAcceptance` | 发送 trim/source/默认 pending、校验 self/缺失用户/超长 message、pending 幂等、反向 pending 自动接受并创建双向联系人、已有联系人冲突、接受/拒绝/取消状态机与非法迁移/非当事人、列表 direction/status/分页过滤、workspace request 与 personal 隔离、接受后 workspace 联系人隔离、user/workspace 删除级联 |
| `TestContactTagStoreCRUDUniqueAssignmentsAndCascade` | tag 创建/trim/color/sort/紧唯一名称用户隔离、非法输入、列表排序分页、更新重名冲突/清 color/排序、跨用户 tag 读写删除、assignment 唯一/归属/跨 scope/跨用户、按联系人查标签、按标签查联系人及 workspace 隔离、QueryContacts tag 过滤、解除幂等、tag/contact 删除级联 assignments |
| `TestEmojiPackStoreListGetMetadataAccessAndCascade` | pack 可访问条件（own user/public/当前 workspace）、removed 隐藏、Add 冲突/越权/缺失、列表排序/scope/kind/分页过滤、Get 元数据与 emoji 排序/排除 removed/字段映射/in_user_packs/sort_order、跨用户与跨 workspace 私有 pack 拒绝、picker 更新排序与归属、Remove 幂等、include_removed、pack/workspace/user 删除级联 `custom_emojis`/`user_emoji_packs` |

门禁：

```bash
go test -p 1 -count=1 ./internal/domain/conversation/...
go vet ./internal/domain/conversation/...
golangci-lint run ./internal/domain/conversation/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```


## 15. Topic 收尾：Feed / pg_like / Goal Handoff（LOBE-813）

### 15.1 导出 API

```go
type QueryTopicFeedParams struct {
    PageSize        int
    PageSizeSet     bool // false=默认 200；true 时 0 返回空（基线 limit(0)）
    Statuses        []string
    WithLastMessage bool
}
type QueryTopicFeedItem struct {
    Topic                *TopicRecord
    LastAssistantMessage *string
    ParentVisibility     *string
    RunStartedAt         *time.Time
}
func (s *TopicStore) QueryTopicFeed(ctx context.Context, params QueryTopicFeedParams) ([]QueryTopicFeedItem, error)
func (s *TopicStore) QueryByKeywordLike(ctx context.Context, keyword string, scope TopicKeywordScope) ([]*TopicRecord, error)
func IsPgSearchUnavailable(err error) bool
func (s *TopicStore) QueryTopicContentIDs(ctx context.Context, topicID string) ([]string, error)
type BatchMoveTopicsResult struct { MovedTopicIDs, MovedGoalIDs []string }
func (s *TopicStore) BatchMoveTopics(ctx context.Context, topicIDs []string, targetAgentID string) (BatchMoveTopicsResult, error)
func (s *TopicStore) BatchMoveToAgent(ctx context.Context, topicIDs []string, targetAgentID string) ([]string, error)
```

### 15.2 Feed（queryTopics / withLastMessage）

- `QueryTopicFeed` 镜像基线 `TopicModel.queryTopics`：caller ownership（personal
  `user_id + workspace_id IS NULL`；workspace `workspace_id` + public/own private
  visibility）+ notShareVisitor + notChannel + visibleParentWhere（无父级通过；
  group/agent 父级须在 caller scope 可见且未软删）+ 可选 status 过滤；按
  `topics.updated_at DESC, topics.id ASC` 排序。
- `withLastMessage` 相关子查询取每个 topic 最近一条 `role='assistant'` 且
  `content <> ''` 的消息（跳过空 content/tool 消息），`left(content, 2001)` 后按 2000
  字符截断并追加 `…`；消息子查询使用 caller message scope（workspace/user + live）。
- `parentVisibility` = `COALESCE(chat_groups.visibility, agents.visibility)`；
  `runStartedAt` 对齐基线：`status='running'` 取最近 top-level running operation
  `started_at`，否则 `metadata.runStartedAt`（安全正则校验）；`active`/NULL 状态读取
  `metadata.runningOperation` 指向的 live operation（unbounded 或 6h 内 created）或新鲜
  孤儿 marker stamp；其它为 NULL。
- `bot` metadata 行通过一次批量查询附带 `metadata.botCreator`（首个 user 消息
  `metadata->'botSender'`，缺失为 null）。

### 15.3 Search 回退与 Goal Handoff

- `QueryByKeywordLike`：`sanitizeKeywordTerms` 去 boolean 词/连字符/48 词上限；每个词
  必须命中 title 或同一条 message content（ILIKE，大小写不敏感，转义 `% _ \`），
  保持 group>agent>container scope、onlyMine、channel/visitor 排除与排序合并语义。
  `IsPgSearchUnavailable` 识别 SQLSTATE 42883/42704/58P01 及 `@@@`/pg_search 缺失；
  API 在 BM25 失败时自动回退。
- `BatchMoveTopics`：在原 topics/messages/threads/project_agents 事务内追加 goal
  handoff：锁定绑定已移动 topic 的非终态 goals（ownership：personal `user_id +
  workspace_id IS NULL`；workspace `workspace_id` + public/own private，`is_deleted IS NOT TRUE`）；
  workspace 非 creator 需 owner/admin（否则 `ErrPermissionDenied`）；goal owner 必须能用
  目标 agent（跨用户时 workspace 匹配 + public 或 owner 自己）；public workspace goal
  不能交给 private agent（`ErrInvalidInput`）；更新 `goals.agent_id` 并删除失效
  `model/provider`（无 `config.taskAgentId` 时同时删除 `taskModel/taskProvider`）；
  无 dedicated executor 时把通过 `goal_nodes.task_id` 绑定的未完成 tasks 迁移到目标
  agent（`assignee_agent_id`，config 写入目标 agent 的 model/provider 快照或清除旧
  override）；`managerState.consumed` 且旧管理 topic 不属于目标 agent 时新建
  `trigger='goal_supervision'` 的 `Goal management: <title>` topic，更新
  `managerState.topicId` 并把旧 id 追加到 `previousTopicIds`；返回随迁 goal ids。
- `QueryTopicContentIDs`：合并 `topic_documents.document_id` 与
  `messages_files.file_id`（按 topic 消息 join），去重排序，供 GetTopicContext 的
  restricted KB 守卫使用。

### 15.4 真实 PG 测试

`lobe_native_conversation_store_*` 临时库（Goose 全量迁移，结束 DROP 查残留，不触碰
`lobechat_test_hl`，`-p 1`）：

| 测试 | 覆盖 |
| --- | --- |
| `TestTopicFeedLastMessageParentVisibilityAndRunStart` | personal/workspace feed；最后非空 assistant 选择、2000 截断与恰好 2000 不截断、空/tool 跳过；parentVisibility public/private；channel/visitor/软删/不可见父级排除；botCreator；running operation 与 metadata.runStartedAt；status 过滤；pageSize 默认/0/2 |
| `TestQueryByKeywordLikeFallbackWithRealPG` | 大小写不敏感 title/content 匹配、agent/group scope、通配符转义、多词同条 AND、boolean-only 拒绝、跨用户隔离 |
| `TestQueryTopicContentIDs` | topic_documents 与 messages_files 合并去重 |
| `TestBatchMoveTopicsGoalHandoffWithRealPG` | goal agent 迁移、planning/task override 清理、未完成 task 跟随与目标 model 快照、completed task 不动、dedicated executor task 不动、终态/已在目标 goal 不动、managerState 管理会话重建与 previousTopicIds |
| `TestBatchMoveTopicsGoalHandoffWorkspaceGuards` | workspace 普通成员移动他人 goal→ErrPermissionDenied；public goal→private agent→ErrInvalidInput；owner 成功并迁移 goal |

### 15.5 差异与缺口

- `QueryTopics` 新增 RPC 覆盖基线管理 feed；`GetTopics` 既有行为不变（未加 withDetails/
  activity 排序/agent_operations live marker status rank）。
- FTS candidate prefilter 仍延后（非 pg_search provider 的外部仓储）。
- Goal handoff 未复制 baseline `assertGoalModelRunnable` 的模型可用性校验（目标 agent
  model/provider 直接作为 task 快照）；未写 goal event / task activity 审计事件；
  `moveConversationTo` 仅在 `managerState.consumed` 时重建管理会话，未在未消费/在途 turn
  时做 `settleInFlight` 阻断（本层无 AgentRuntime 状态）。
- 其余 LOBE-798 报告缺口（hetero importer、设备 worktree gateway、Redis 兜底、LLM
  摘要、legacy reasoning key 迁移、branch 其它子表复制）保持延后，见交付报告映射表。

## 16. Contacts 关系聚合与 workspace external 收尾（LOBE-818）

### 16.1 导出 API（`store/contact_relationship_store.go`）

```go
const (
    ContactScopeRolePersonal = "personal"
    ContactScopeRoleMember   = "member"
    ContactScopeRoleExternal = "external"
)
type ContactUserProfileRecord struct { ID string; Username, FullName, Avatar *string }
type ContactAgentProfileRecord struct { AgentID string; Avatar, BackgroundColor, Description, Name *string; Owner *ContactUserProfileRecord; ShareID string; Slug, Title *string }
type ContactWorkspaceRecord struct { ID, Name string; Avatar *string }
type AddressBookItemRecord struct { Type string; User *ContactUserProfileRecord; Agent *ContactAgentProfileRecord; Available, External, OpenedToMe bool; CreatedAt time.Time; Remark *string; ContactID string; WorkspaceID *string }
type ContactSearchResultRecord struct { Type, Relation string; User *ContactUserProfileRecord; Agent *ContactAgentProfileRecord }
type ContactProfileRecord struct { User *ContactUserProfileRecord; Relation string; SharedAgents []*ContactAgentProfileRecord }
type ListPeopleResult struct { People []*ContactUserProfileRecord; HasMore bool }

func (s *ContactStore) ScopeRole(ctx) (role, memberRole string, err error)
func (s *ContactStore) ListAddressBook(ctx) ([]*AddressBookItemRecord, error)
func (s *ContactStore) SearchContacts(ctx, query string) ([]*ContactSearchResultRecord, error)
func (s *ContactStore) ContactRelation(ctx, userID string) (string, error)
func (s *ContactStore) ListPeople(ctx, limit int, query *string) (ListPeopleResult, error)
func (s *ContactStore) ContactProfile(ctx, userID string) (*ContactProfileRecord, error)
func (s *ContactStore) ResolveAgentShare(ctx, share string) (*ContactAgentProfileRecord, string, error)
func (s *ContactStore) ListExternalWorkspaces(ctx) ([]*ContactWorkspaceRecord, error)
func (s *ContactStore) OpenToExternal(ctx, externalUserID string) error
func (s *ContactStore) RemoveExternal(ctx, externalUserID string) error
```

`ContactRecord` 增加只读聚合字段 `UserProfile`/`AgentProfile`/`AgentAvailable`/
`ExternalOpenedToMe`，由 `CreateContact`/`FindContact`/`UpdateContact`/`QueryContacts`
hydration 填充；`CreateContactInput` 增加 `AgentShare`。新增 sentinel：
`ErrContactForbidden`（包装 `ErrPermissionDenied`）、`ErrContactUserNotFound`、
`ErrContactShareNotFound`、`ErrContactMemberConflict`（包装 `ErrContactAlreadyExists`/
`ErrConflict`）。

### 16.2 角色、聚合与写语义

- **Scope role**：personal 直接返回 personal；workspace 先查 `workspace_members`
  （`deleted_at IS NULL`）返回 member + 原始 role，否则查 `user_contacts` 中本人
  `type='user'` 且 `workspace_id=ws` 的行返回 external；都没有返回
  `ErrContactForbidden`。`requireMemberRole` 按 owner(4)/admin(3)/member(2)/viewer(1)
  校验；`CreateContact`、`SendContactRequest`、`OpenToExternal` 至少 member，
  `RemoveExternal` 至少 admin。
- **外部联系人**：`isExternalUser` 要求非活跃成员且存在本人 workspace 用户行。
  `OpenToExternal` 双向插入（`ON CONFLICT DO NOTHING`，幂等）；`RemoveExternal` 事务内
  删除 `user_contacts` 中 `workspace_id=ws AND (user_id=external OR contact_user_id=external)`
  并取消 `workspace_id=ws AND addressee_id=external AND status='pending'` 的请求。
- **聚合读取**：`ListAddressBook` 按基线 `ContactModel.list`：member 的
  `listExternals` 聚合所有非成员外部联系人（按 contact user 去重、`openedToMe` 取本人
  是否有配对行、remark/contact_id 取本人行）并按 created_at 逆序；personal/external 的
  `listOwnPeople`（external 额外要求目标仍是活跃成员）；agent 条目仅 personal/member
  可见，`available` 计算 `share.visibility='link' OR (visibility='card' AND 存在未撤销
  agent_share_grants 行)` 且 `agents.is_deleted IS NOT TRUE`。`SearchContacts` 解析
  `@handle`、`/a/<slug>` 与 share UUID，仅查 `visibility='link'` 且未软删 Agent；external
  返回空。`ListPeople` 成员合并其他活跃成员（ILIKE 查询）与已 opened 的 external，
  external 仅返回已配对活跃成员；limit 1..100、默认 50，返回 hasMore。
  `ContactProfile` 返回 user profile、relation 与 `agents.user_id=userID AND
  share.visibility='link'` 的 Agent（按 share created_at desc）。`ListExternalWorkspaces`
  独立于当前 scope：`user_contacts.user_id=caller AND type='user' AND workspace_id IS NOT
  NULL`、配对对象仍是活跃成员、caller 自己不是活跃成员，按 workspace name/id 排序去重。
- **请求**：`SendContactRequest` 拒绝 external/权限不足/workspace 成员目标；workspace
  请求写入当前 workspace。`AcceptContactRequest`/`DeclineContactRequest`/
  `CancelContactRequest` 按 id+当事人（不要求当前 scope 匹配），accept 时校验
  requester 仍为活跃成员、addressee 非成员，按 `request.WorkspaceID`（nil 即 personal）
  事务写双向联系人。`FindContactRequest` 允许 addressee 在个人空间读 workspace 邀请，
  requester 仍须 scope 匹配。`QueryContactRequests`：personal 含本人双向 personal 请求 +
  发给本人的 workspace 邀请；member 仅含本人从该 workspace 发出的请求；external 返回空。
- **写/删**：`CreateContact` user 在 caller scope 检查双向 pair 冲突后写 caller 行
  （保留 notes）与反向默认行；workspace 成员拒绝目标为活跃成员；agent 支持
  `AgentShare` 或 `AgentID` 作为 link share handle 解析，拒绝自己 Agent。`DeleteContact`
  user 删除当前 scope 内双向行（`user_contacts` FK 级联 tag assignments），agent 按 scope
  删除共享条目；重复删除已删除 id 幂等返回 0，存在但跨用户/跨 scope 的行返回
  `ErrContactNotFound`。`QueryContacts` 对 external 追加
  `type='user' AND EXISTS(active member target)` 过滤。

### 16.3 真实 PG 测试与缺口

- `contact_relationship_store_test.go`：
  `TestContactRelationshipStoreRolesAddressBookProfilesAndExternal` 覆盖 personal/member/
  external/forbidden 角色、workspace 邀请接受、external 隔离、address book 聚合与
  openedToMe、openToExternal 幂等/权限/失败、Agent link/card share 解析与 available
  grant、search/relation/listPeople/profile/externalWorkspaces、removeExternal 清理配对与
  取消 pending；`TestContactStoreBidirectionalDeleteAndWorkspaceInvitationSemantics` 覆盖
  双向 Create/Delete 与 tag 级联、workspace 成员目标冲突、viewer/external 拒绝、requester
  离组/已是成员/个人空间 decline+cancel+accept 邀请、共享 workspace agent 删除。
- 既有 `contact_store_test.go`/`emoji_pack_store_test.go` 回归通过（workspace 场景补充
  `workspace_members` fixture 并按新语义调整期望）。
- 缺口（不在本轮范围）：通知/推送、实时好友状态、外部 IM 同步、`openContactConversation`、
  contact card/Channel card 校验与 card grant 写入、emoji pack/custom emoji 写入/对象
  存储、workspace RBAC 新体系、edge/`cmd/lobe-core` 装配与统一跨域 TrashService。

## 17. FTS Sync Outbox 写入（LOBE-819）

基线 `capture_fts_search_sync_change` 对 `messages` / `topics` 的触发器语义在本层由
`internal/platform/ftsoutbox` 与 `fts_outbox.go` 在业务事务内复刻。所有入队均经
`queue.EnqueueSQLTx` 写 `fts_search_sync_outbox`（`ON CONFLICT (entity, document_id)`
合并、priority 取 LEAST、分配新 revision），业务写失败或 outbox 失败时整体回滚。

### 17.1 覆盖矩阵

| 实体 | 写入路径 | 入队 |
| --- | --- | --- |
| `messages` | `MessageStore.Create` / `BatchCreate`（`insertMessage`） | 仅 `role <> 'tool'` 且 content/summary 含非空白时入队 `messages:<id>` 10 |
| `messages` | `MessageStore.Update`（Role/Content/Summary） | 仅旧/新至少一方可搜索且搜索列实际变化时入队；`user_id`/`workspace_id` 变化为 0，否则 10；同值更新与 metadata/usage/model 等非触发列不写入 outbox |
| `messages` | `Delete` / `DeleteMany` / `DeleteAll` / `Purge` | 同事务收集将被 FK 级联删除的 message（含 message_groups 闭包）并入队 0 |
| `messages` | `MessageStore` 软删/恢复、`parent_id` re-parent | 不入队（v2 触发器列不含 `deleted_at`/`is_deleted`/`updated_at`/`parent_id`） |
| `topics` | `Create` / `BatchCreate`（`insertTopic`）、`BranchAtMessage`、`DuplicateTopic`、`ImportTopic`、goal handoff | `topics:<id>` 10 |
| `topics` | `Update`（触发列）、`MarkRead`、`CancelRateLimitContinuation`、`SettleRunningOperation`、`BatchMoveTopics` | 仅搜索列实际变化时入队 10；ownership 变化 0；同值更新/仅 metadata/model/provider 不触发 |
| `topics` | `Delete` / `BatchDelete` / `DeleteAll` / `Purge` | 同事务入队 `topics:<id>` 0，并由 `ftsoutbox.CollectCascadeTx` 展开 topic → thread/message_group → message，级联 message 入队 0 |
| 跨域 | `ThreadStore.Delete` / `DeleteAll` / `Purge` | 线程级联 message 入队 0；agent transfer/purge、workspace delete 的 hook 见对应域 README |

### 17.2 语义与测试

- `BatchMoveTopics` 移动话题及其消息时，旧/新 ownership、`agent_id`、`session_id`
  变化按基线比较；只有搜索状态满足且搜索列实际变化的 message 入队（tool/空白消息排除）。
- `BranchAtMessage` 的边界消息先复制入队 10，再按新 content 实际变化追加 revision；
  重复写/重复删除由 upsert 合并为单行。
- `fts_outbox_test.go`（真实 PG）覆盖：消息创建/更新/同值/非投影列/软删/恢复/硬删与
  重复删除、tool 与 NBSP/空白可搜索性转换、话题创建/更新/MarkRead/软删/恢复/硬删与
  message/tool 级联、BatchMoveTopics、thread 级联删除，以及故障触发器下
  message/topic 的 create/update/delete 全部回滚。

## 18. 统一跨域 TrashStore / Registry（LOBE-824）

- **选项扩展**：`TrashStoreOptions` 新增 `WorkspaceRole`（`owner`/`admin`/`member`/
  `viewer`）与 `SupportedTypes`（缺省 conversation 5 类，handler 传入 9 类统一集合）；
  新增 `ResolveWorkspaceRole(ctx, db, workspaceID, userID)`，无 active
  `workspace_members` 行返回 `ErrPermissionDenied`。
- **可见性/私有侧**（`trash_visibility.go`）：`trashPrivateRootSQL()` 先读
  `trash_items.meta->>'private'` 快照；无快照时回退 live 检查（agent/topic/message/
  thread/topicComment/topicDocument/document/file/knowledgeBase + project），源行或
  project 缺失 fail-closed 为 private。workspace `public` 侧 = `workspace_id=ws AND NOT
  private`（任意成员可列/计数），`private` 侧 = 本人删除且 private，未指定 visibility =
  本人删除两侧；personal 忽略 visibility 且仅本人 personal roots。owner/admin 的
  `trashManageScopeSQL` 可恢复/purge 他人 public roots，private roots 始终仅删除者本人
  可管理；`CheckEmptyAccess` 禁止非 manager 清空 public 侧。
- **跨域 registry API**（`trash_unified.go`）：`FindRootsInScope`（含不可管理 root 以便
  区分 NotFound / PermissionDenied）、`FindManageableRootIDs`、`FindPrivateRootIDs`、
  `FindChildrenByRootID`、`RemoveRootByID`、`ListRootCandidates`；全局函数
  `ListExpiredTrashRoots(ctx, db, now, limit, types)` 与 `PruneOrphanTrashRoots(ctx, db,
  types)` 供后台 sweep 使用（按 type 的源表 `is_deleted IS TRUE` / 关联源存在性判断）。
- **元数据快照**：`registerTrashRootTx` 在 workspace 注册 root 后以同一 SQL 私有表达式
  回写 `meta.private`；后续父资源可见性变化不移动已入 bin root 的半区。
- **Legacy 兼容**：直接构造 `NewTrashStore`（不传 `SupportedTypes`）仍只识别 conversation
  5 类；`List`/`CountByType` 的 `Visibility` 为空时与旧作用域一致；`Restore`/`Purge`
  对 conversation-only service 仍走原原子批量路径。
- **测试**：`trash_visibility_test.go` 真实 PG 覆盖 private 快照、parent 后续改 public
  不移侧、owner/member 列表与计数、owner 恢复他人 public root、owner 拒绝他人 private root、
  member purge 他人 public root 拒绝、公共侧 empty 权限；既有 `trash_store_test.go` 全部
  回归通过。

## 19. EmojiPack CRUD / Channel RBAC+Trash / ChannelOps 分页持久化（LOBE-830）

### 19.1 文件与表映射

| 文件 | 职责 |
| --- | --- |
| `core/emoji_pack.go` | emoji pack title/name/keywords/bound_emojis 校验与限额（title/name 64 UTF-16，list 64 项，batch 120 项） |
| `store/emoji_pack_crud_store.go` | `emoji_packs`/`custom_emojis`/`global_files` 写侧：pack create/rename/soft-delete/visibility、可访问 pack 发现列表（live emoji + global_files url/file_type + owned/in_user_packs）、隐式 favorites pack、custom emoji create/batch/update/soft-delete、Save to favorites、Resolve（含 removed）、GetEmojiPackPage |
| `store/emoji_pack_store.go`（扩展） | `GetEmojiPackPage` 可选分页、emoji 联表 `global_files` 元数据、新 sentinel 映射 |
| `store/channel_scope.go`（扩展） | workspace active membership EXISTS 围栏、`requireWorkspaceWriteAccess`（workspace role member+）、目标 workspace 成员校验 |
| `store/channel_*.go`（扩展） | 所有写路径 workspace RBAC 校验；sections/credential grants scope SQL 叠加围栏；sections/files `Query*Page` 分页（默认 50、1..100 上限由 API 校验） |
| `store/channel_trash.go` | channel/channelThread 统一 Trash 注册原语与 restore/purge 端口原语；registry root/child、private 快照、parentTrashed、creator/owner 权限 |
| `store/trash_visibility.go`/`trash_unified.go`/`trash_records.go` | `trashPrivateRootSQL` 新增 channel/channelThread live 私有回退；orphan prune 新增二者；`validateTrashEntry` 接受统一资源类型 |
| `wiring/channel_trash_port.go` | `ChannelTrashPortFactory`/`TrashDomainPort` 实现 channel/channelThread；错误映射 NotFound/parentTrashed/permissionDenied |
| `api/emoji_pack_handler.go`（扩展） | 新增 12 个 RPC handler、批量逐项结果、Get pagination、参数/枚举校验 |
| `api/channel_ops_handler.go`（扩展） | sections/files 分页参数与 total 输出 |

冻结 schema 对象：`emoji_packs`、`custom_emojis`、`user_emoji_packs`、`global_files`、
`files`（只读引用）、`trash_items`、`workspace_members`（只读校验）及既有 channel 表；
无新迁移。

### 19.2 作用域/语义要点

- **EmojiPack scope**：pack 可读仍为 own user/current workspace/public 且 live；
  写（rename/delete/visibility/custom emoji/save/update/delete）要求 caller 为 user-owned
  pack 所有者或当前 workspace pack；跨用户/跨 workspace 私有 pack 不可见→NotFound。
  favorites pack 每个 user 最多一个 live（partial unique index 兜底），首次隐式创建
  title=`Favorites`；`DeleteEmojiPack` 对 favorites 返回 `ErrEmojiPackFavoritesProtected`。
  `DeleteEmojiPack`/`DeleteCustomEmoji` 均软删（`removed_at`），列表默认隐藏但
  `ResolveCustomEmojis` 仍返回历史 token（含 pack 被隐藏的 emoji），字段含
  `global_files.url`/`file_type` metadata。
- **global_files**：`CreateCustomEmoji` 在事务内按 `file_id` 读取 caller 作用域 live
  `files` 行（`workspaceScopeQualified`、`is_deleted IS NOT TRUE`），拒绝 `file_hash` 为空；
  或接受显式 `file_hash`/`file_type`/`size`/`url` 元数据。随后 `INSERT ... ON CONFLICT
  (hash_id) DO NOTHING` 写 `global_files`（creator=caller），再写 `custom_emojis`；
  同一 caller live emoji 相同 `file_hash` 返回已存在项 `created=false`；pack 内短码唯一
  冲突映射 `ErrEmojiNameConflict`（AlreadyExists）。批量 120 项内逐项独立事务、逐项结果。
- **Channel workspace RBAC**：personal 行为不变；workspace 读路径要求 active
  `workspace_members`（缺失即空/NotFound 隐藏），写路径要求角色 member/admin/owner
  （viewer 返回 `ErrChannelForbidden`→PermissionDenied）；sections/credential grants
  查询同样要求 active 成员；`AddChannelMember` 目标 user 必须 active workspace 成员
  （否则 ErrReferenceViolation→NotFound）。
- **Channel Trash**：`SoftDelete` 在 channel 事务内 stamp 所有 live threads 并写
  `trash_items` channel root + channelThread children，`registerTrashRootTx` 回写
  `meta.private`（channel visibility private / agent private / project private）；独立
  `SoftDeleteThread`/`TrashChannelThread` 写 channelThread root（meta.channelId）；
  `Restore` 恢复 registry children 并清理 root/child registry；`Purge` 清理源表级联与
  channel/channelThread registry。port 的 `RestoreRoot`/`PurgeRoot` 复用这些 store 原语，
  `RestoreChannelThreadFromTrash` 在 parent channel 仍 trashed 时返回
  `ErrChannelParentTrashed`→`parentTrashed`；非 creator 且非 owner/admin 返回 forbidden；
  runtime 已注入 channel port factory。
- **ChannelOps 分页**：`QuerySectionsPage`（`ORDER BY sort ASC NULLS LAST, created_at ASC,
  id ASC`）与 `QueryMessageFilesPage`（`ORDER BY cmf.sort_order ASC, cmf.id ASC`，权限同
  `QueryMessageFiles`）返回 `{Items, Total}`；API 默认 pageSize=50、显式 1..100、
  current>=0，越界 InvalidArgument。
- **Grant expiry**：冻结 schema 只有 `channel_credential_grants.expires_at`；
  已有 store/app/API 继续执行未来时间/once 禁 expiry/解析过期拒绝/列表过滤与
  includeExpired/Get `expired` 计算；member/agent grant 表无 expiry 列，保持不新增迁移
  与伪列，README/report 明示该 schema 限制。

### 19.3 真实 PG 测试

| 测试 | 覆盖 |
| --- | --- |
| `store/emoji_pack_crud_store_test.go` | pack CRUD/重命名/可见性/软删/favorites 保护；favorites 隐式创建；files/显式元数据 `global_files` 行；hash 去重/名称冲突/坏输入；custom emoji 更新/清空列表/软删/幂等；Save 去重；Resolve 顺序/removed/跨用户；Get 分页；发现列表过滤/分页/owned/in_user_packs |
| `store/channel_rbac_trash_store_test.go` | workspace 非成员/viewer/member 权限矩阵、软删 workspace 成员、AddMember 目标校验、sections workspace 围栏；channel/thread trash root+child 注册、TTL 30 天、幂等、private 快照、Restore/Purge registry 清理、standalone thread restore/purge、parentTrashed、非 owner 拒绝 |
| `api/emoji_pack_crud_api_test.go` | 新 EmojiPack RPC ConnectRPC 全链路、批量逐项成功/去重/缺失文件、Get 分页/InvalidArgument、发现过滤、favorites 保护 FailedPrecondition、历史 token resolve、未认证/nil DB |
| `api/channel_rbac_pagination_api_test.go` | Channel/ChannelOps workspace member/viewer/non-member 权限、sections/files 分页与 total/InvalidArgument、credential grant workspace 围栏 |
| `api/unified_trash_channel_pg_test.go` | ChannelService 软删自动入统一 bin、channel/channelThread TrashResources 幂等、List/Restore/Purge、非 owner PermissionDenied、parentTrashed、workspace public/private 侧与 owner/member 权限、重复 purge NotFound |

临时库 `lobe_native_conversation_store_*`/`api_*` 测试结束 DROP 并检查残留；不触碰
`lobechat_test_hl`。
