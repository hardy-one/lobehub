# knowledge/wiring — Document writeFlow 与 Chunk 真实 PostgreSQL 适配器（L3 Knowledge app B / L3-21）

本包把 `internal/domain/knowledge/app` 的 Document 写入/删除端口接到真实 PostgreSQL store：
`DocumentLookup`、`ResourceMetaReader`、`DocumentWriter`、`RoomWriter`、`DocumentDeleter`，
并补齐 WriteFlow 的 `ResourcePermissionWriter`、`ResourcePermissionRemover`、
`WorkspacePermissionsReader`、`KnowledgeBaseAccess`、`DocumentContentAccessChecker`
真实权限 / 访问控制适配器，以及生产级 `NewDocumentWriteContext` 装配、默认
`MarkdownSnapshotBuilder` 与 `ImmediateAfterResponse`。`app` 的编排与端口契约保持不变；
mention 通知投递与 plan 限额等仍由调用方注入。

基线事实来自只读基线 `5270b46b30a`（`/home/hardy/Workspace/LobeHub/lobehub`），
既有适配器实现基于主线 `7be1a474aeabe0eed50e1823926f56dbda6255cc`；本次新增
`KnowledgeBaseAccess` / `DocumentContentAccessChecker` 基于主线
`adf7b246de0ca7880eb14fb6907c793f7fdc1ec9`（基线 `5270b46b30a`）。

L3-21 新增 Chunk 编排的真实接线（基于主线 `27e83f5bff34c8f41b79d30c7b88a5a327d4523a`）：
`ChunkFileStore`、`AsyncTaskStore`、`ContentChunkWorker` 与 `NewChunkService` 工厂，把
`app.ChunkService` / `app.ContentChunk` 接到真实 PostgreSQL `FileStore` / `AsyncTaskStore`
与 `platform/workerclient.Client.ChunkDocument`。既有 Document writeFlow 适配器与文档行为不变，
详见 §9。

LOBE-815（基线 `2466f136fd2a4405d9f758618c5897960b7c7a5e`）补齐 `RoomWriter` 与
`DocumentWriter` 写侧闭环：事务内 `document_history` 追加/autosave/restore save_source、
accepted-view mention diff、KB mirror file 与 `files` 行同步、edit lock、`expectedUpdatedAt`
`FOR UPDATE` 并发守卫、Work 版本登记与 resource-event hook。协同 room 投影仍为缺口。
## 1. 导出 API

```go
func NewDocumentLookup(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *DocumentLookup
func (l *DocumentLookup) FindByID(ctx context.Context, id string) (*app.DocumentRecord, error)
func (l *DocumentLookup) FindBySlug(ctx context.Context, slug string) (*app.DocumentRecord, error)
func (l *DocumentLookup) FindByIDs(ctx context.Context, ids []string) ([]*app.DocumentRecord, error)
func (l *DocumentLookup) IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error)

func NewResourceMetaReader(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *ResourceMetaReader
func (r *ResourceMetaReader) GetResourceMeta(ctx context.Context, resourceType app.ResourceType, resourceID string) (*app.ResourceMeta, error)

func NewDocumentWriter(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *DocumentWriter
func (w *DocumentWriter) CreateDocument(ctx context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error)

func NewRoomWriter(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *RoomWriter
func NewRoomWriterWithOptions(db *sql.DB, actor app.Actor, opts ...RoomWriterOption) *RoomWriter
func WithRoomWriterCallerAgentVisibility(visibility store.CallerAgentVisibility) RoomWriterOption
func WithRoomWriterEditLockChecker(checker app.DocumentEditLockChecker) RoomWriterOption
func WithRoomWriterCharLimitChecker(checker core.DocumentCharLimitChecker) RoomWriterOption
func (w *RoomWriter) UpdateDocumentThroughRoom(ctx context.Context, documentID string, params app.UpdateDocumentParams, actor app.Actor) (app.UpdateDocumentResult, error)

func NewDocumentDeleter(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *DocumentDeleter
func (d *DocumentDeleter) DeleteDocument(ctx context.Context, id string) (int64, error)

func NewResourcePermissionWriter(db *sql.DB, actor app.Actor) *ResourcePermissionWriter
func (w *ResourcePermissionWriter) SetAccessLevel(ctx context.Context, params app.SetAccessLevelParams) error

func NewResourcePermissionRemover(db *sql.DB, actor app.Actor) *ResourcePermissionRemover
func (r *ResourcePermissionRemover) RemoveAllResourcePermissions(ctx context.Context, workspaceID string, resourceType app.ResourceType, resourceIDs []string) error

type DocumentWriteContextOption func(*documentWriteContextOptions)
func WithSnapshotBuilder(builder core.MarkdownSnapshotBuilder) DocumentWriteContextOption
func WithAfterResponse(scheduler app.AfterResponseScheduler) DocumentWriteContextOption
func WithCharLimitChecker(checker core.DocumentCharLimitChecker) DocumentWriteContextOption
func WithMentionNotifier(notifier app.DocumentMentionNotifier) DocumentWriteContextOption
func WithEditLockChecker(checker app.DocumentEditLockChecker) DocumentWriteContextOption
func WithDocumentWorkRegistrar(registrar app.DocumentWorkRegistrar) DocumentWriteContextOption
func WithResourceEventPublisher(publisher app.ResourceEventPublisher) DocumentWriteContextOption
func WithCallerAgentVisibility(visibility store.CallerAgentVisibility) DocumentWriteContextOption
func NewDocumentWriteContext(db *sql.DB, actor app.Actor, opts ...DocumentWriteContextOption) *app.DocumentWriteContext

func NewDocumentWorkRegistrar(db *sql.DB) *DocumentWorkRegistrar
func (r *DocumentWorkRegistrar) RegisterDocumentWork(ctx context.Context, params app.DocumentWorkRegistrationParams) error

func DocumentEditLockKey(documentID string) string
func NewRedisDocumentEditLock(mgr *platformredis.Manager) *RedisDocumentEditLock
func (l *RedisDocumentEditLock) CanWriteDocument(ctx context.Context, actor app.Actor, documentID string, lockOwnerID *string) (bool, error)
type AllowAllDocumentEditLock struct{}
type NoopResourceEventPublisher struct{}

type ImmediateAfterResponse struct{}
func (ImmediateAfterResponse) ScheduleAfterResponse(work func())

func NewMarkdownSnapshotBuilder() *MarkdownSnapshotBuilder
func (b *MarkdownSnapshotBuilder) CreateMarkdownSnapshot(ctx context.Context, content string) (core.MarkdownEditorSnapshot, error)

type WorkspacePermissionsReaderOption func(*WorkspacePermissionsReader)
func WithWorkspacePermissionsClock(now func() time.Time) WorkspacePermissionsReaderOption
func NewWorkspacePermissionsReader(db *sql.DB, actor app.Actor, opts ...WorkspacePermissionsReaderOption) *WorkspacePermissionsReader
func (r *WorkspacePermissionsReader) GetWorkspaceUsersPermissions(ctx context.Context, params app.WorkspaceUsersPermissionsParams) (map[string][]string, error)

type KnowledgeBaseAccessOption func(*KnowledgeBaseAccess)
func WithKnowledgeBaseAccessClock(now func() time.Time) KnowledgeBaseAccessOption
func NewKnowledgeBaseAccess(db *sql.DB, opts ...KnowledgeBaseAccessOption) *KnowledgeBaseAccess
func (a *KnowledgeBaseAccess) AssertKnowledgeBaseBrowsable(ctx context.Context, actor app.Actor, knowledgeBaseID string) error
func (a *KnowledgeBaseAccess) AssertContentsNotInRestrictedKnowledgeBase(ctx context.Context, actor app.Actor, ids []string) error
func (a *KnowledgeBaseAccess) RestrictedKnowledgeBaseIDs(ctx context.Context, actor app.Actor) ([]string, error)
func (a *KnowledgeBaseAccess) AssertContentsNotInRestrictedKnowledgeBaseForScope(ctx context.Context, userID, workspaceID string, ids []string) error
func IsForbiddenError(err error) bool

type DocumentViewAccess string
const (
    DocumentViewAccessNone    DocumentViewAccess = "none"
    DocumentViewAccessDenied  DocumentViewAccess = "denied"
    DocumentViewAccessAllowed DocumentViewAccess = "allowed"
)
type DocumentViewAccessResolverOption func(*DocumentViewAccessResolver)
func WithDocumentViewAccessClock(now func() time.Time) DocumentViewAccessResolverOption
func NewDocumentViewAccessResolver(db *sql.DB, opts ...DocumentViewAccessResolverOption) *DocumentViewAccessResolver
func (r *DocumentViewAccessResolver) ResolveDocumentViewAccess(ctx context.Context, actor app.Actor, documentID string) (DocumentViewAccess, error)
func (r *DocumentViewAccessResolver) IsActiveWorkspaceMember(ctx context.Context, actor app.Actor) (bool, error)

type DocumentContentAccessOption func(*DocumentContentAccessChecker)
func WithDocumentContentAccessClock(now func() time.Time) DocumentContentAccessOption
func NewDocumentContentAccessChecker(db *sql.DB, opts ...DocumentContentAccessOption) *DocumentContentAccessChecker
func (c *DocumentContentAccessChecker) CanViewDocumentContent(ctx context.Context, params app.CanViewDocumentContentParams) (bool, error)
```

- 所有构造器都按请求创建不可变适配器，调用方应为每个已认证请求构造一组实例；`actor` 的
  `UserID` / `WorkspaceID` 决定 store 作用域。可选 `callerAgentVisibility` 透传
  `store.CallerAgentVisibilityPublic` 的 public-agent 收紧规则。
- 各适配器类型在编译期断言实现 `app.DocumentLookup`、`app.ResourceMetaReader`、
  `app.DocumentWriter`、`app.RoomWriter`、`app.ResourcePermissionWriter`、
  `app.ResourcePermissionRemover`、`app.DocumentDeleter`、
  `app.WorkspacePermissionsReader`、`app.KnowledgeBaseAccess`、
  `app.DocumentContentAccessChecker`，可被 `app` 的外部调用方直接使用，也可直接注入
  `app.DocumentWriteContext`；`NewDocumentWriteContext` 是标准生产装配入口。
- `KnowledgeBaseAccess` 与 `DocumentContentAccessChecker` 的端口方法自带 `actor` / `params.UserID` /
  `params.WorkspaceID` 作用域，`WithKnowledgeBaseAccessClock` / `WithDocumentContentAccessClock` 可注入
  RBAC `expires_at` 判定时钟（默认 `time.Now()`）。
- `RoomWriter.UpdateDocumentThroughRoom` 的 `actor` 参数非零时优先作为本次请求作用域；
  仅在调用方传入零值 `app.Actor{}` 时回退到构造器 `actor`。正常接线两者应一致。
- 输入 `ctx == nil` 按 `context.Background()` 处理；已取消 / 超时的 context 在任何数据库调用前
  返回 `ctx.Err()`。nil receiver、nil `*sql.DB` 返回 `store.ErrNilDB`。
- 空 `FindByID` / `FindBySlug` / `ResourceMeta` id 返回 `(nil, nil)`；空
  `IsAncestorOf` 参数返回 `(false, nil)`。

## 2. 基线 file:line 映射

| 本包实现                                                      | 基线位置                                                                                                                                                        | 说明                                                                                                                                                                        |
| ------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `DocumentLookup.FindByID`                                     | `packages/database/src/models/document.ts:373-380` `findById`                                                                                                   | 基于 `store.DocumentStore.FindByID`（summary 投影），`readScope` + 软删除 + ordinary provenance 过滤；SQL NULL 的 `knowledge_base_id` / `parent_id` / `file_id` 映射为 `""` |
| `DocumentLookup.FindBySlug`                                   | `packages/database/src/models/document.ts:518-529` `findBySlug`                                                                                                 | 基于 `store.DocumentStore.FindBySlug`（完整投影，含 `content` / `editor_data` / `pages`），未命中 / 不可见 / 回收站返回 `(nil, nil)`                                        |
| `DocumentLookup.FindByIDs`                                    | `packages/database/src/models/document.ts:382-397` `findByIds`                                                                                                  | 基于 `store.DocumentStore.FindByIDs`（去重并按输入顺序返回可见行），供批量删除预检                                                                                              |
| `DocumentLookup.IsAncestorOf`                                 | `packages/database/src/models/document.ts:399-421` `isAncestorOf`                                                                                               | 直接委托 `store.DocumentStore.IsAncestorOf`：深度上限 512、含自身、沿 `parent_id` 的递归 CTE；与基线一样不过滤作用域 / 回收站，写流在调用前已用 scoped 查找校验父节点       |
| `DocumentDeleter.DeleteDocument`                              | `apps/server/src/services/document/index.ts:643-685` `deleteDocument`（`custom/folder` 递归子节点）                                                            | 基于 `store.DocumentStore.DeleteSubtree`：硬删除调用者 ownership/visibility 作用域内根节点与可见文件夹子树，并级联删除文档/文件夹关联 files 行与注入对象存储的 released 对象（失败回滚可重试）；不 drop page room               |
| `ResourceMetaReader.GetResourceMeta`                          | `apps/server/src/services/resourcePermission/index.ts:93-127` `getResourceMeta`                                                                                 | 只实现 document；从 `store.DocumentStore` 读取 `user_id` / `visibility` / `workspace_id`，不存在或 `is_deleted IS TRUE` 返回 `(nil, nil)`                                   |
| `DocumentWriter.CreateDocument`                               | `apps/server/src/services/document/index.ts:184-304` `DocumentService.createDocument`                                                                           | 复用 `core.AssertValidDocumentParent`、`store.KnowledgeBaseStore.FindByID`、`core.MeasureDocumentCharCount`；KB 非 folder 时同事务创建 `files` mirror 行 + `knowledge_base_files` link 并回填 `file_id`；folder 仍无文件行 |
| `RoomWriter.UpdateDocumentThroughRoom`                        | `apps/server/src/services/document/index.ts:710-910` `updateDocument` + `apps/server/src/services/pageCollab/bodyWriter.ts:254-300` `updateDocumentThroughRoom` | `store.DocumentStore.UpdateDocumentAtomic` 单事务执行：scoped `FOR UPDATE` + `expectedUpdatedAt` 校验、HTML editorData 规则、history 追加/autosave 合并、mention diff、edit lock、UTF-16 写额度、files name/parentId 同步、document/file FTS outbox；collab room 投影仍不做 |
| `DocumentWorkRegistrar.RegisterDocumentWork`                  | `routers/lambda/document.ts:71-100` `registerRunDocumentWork` + `packages/database/src/models/work/document.ts` `registerDocument` + `writes.ts` `registerWorkVersion` | 按操作 scope 查找 owned `running` `agent_operations`（排除 agent-share visitor topic）、解析 root operation、解析 scoped ordinary document，单事务 upsert `works` + 追加 `work_versions` 并更新 current 投影 |
| `RedisDocumentEditLock.CanWriteDocument`                      | `apps/server/src/services/editLock/index.ts:254-274` `canWrite` | 使用 unprefixed AgentRuntime Redis 读取 `editlock:document:<id>`；无 Redis/读取错误 fail-open；无锁时仅无 `ownerId` 允许；校验 holder userId / ownerId；`AllowAllDocumentEditLock` 为默认 fail-open 实现 |
| `NoopResourceEventPublisher`                                  | `apps/server/src/services/resourceEvents/index.ts:36-55` `publishResourceEvent` | 端口层实现 `doc.updated` 事件 hook 调用；默认 no-op（Go 尚无 realtime stream transport），可按请求注入真实 publisher |
| `app.CreateDocumentFromInput` / `UpdateDocumentFromInput` / `CreateDocumentsFromInput` / `DeleteDocumentFromInput` / `DeleteDocumentsFromInput` | `apps/server/src/services/document/writeFlow.ts:150-266` + `routers/lambda/document.ts:120-270` | 通过真实适配器/端口端到端执行父 slug 解析、父 / 知识库校验、editorData 解析、字符额度、权限默认回填、移动守卫与删除预检/级联 |
| `NewDocumentWriteContext` / `RoomWriter`                      | `writeFlow.ts:27-34` `DocumentWriteContext` + `DocumentService.updateDocument:757-910` 写前检查与副作用                                                          | 按请求装配全部真实端口与默认实现；存在性、edit lock、写额度、history、mention diff、files sync 与 outbox 均在 `RoomWriter` 的单事务 prepare 内完成                                 |
| `MarkdownSnapshotBuilder`                                     | `apps/server/src/services/document/editorData.ts:12-91` + `agentDocuments/headlessEditor.ts`                                                                    | 无依赖的简化 Markdown → Lexical 形状转换（标题/段落/代码/引用/列表），非完整 CommonMark/节点 id 等价                                                                         |
| `ResourcePermissionWriter.SetAccessLevel`                    | `packages/database/src/models/resourcePermission.ts:66-92` `setAccessLevel` + `apps/server/src/routers/lambda/resourcePermission.ts:330-350`                      | 知识域内参数化 SQL（等价 `db/queries/identity/resource_permissions_write.sql` `UpsertGeneralAccessLevel`）                                                         |
| `ResourcePermissionRemover.RemoveAllResourcePermissions`      | `packages/database/src/models/resourcePermission.ts:231-233` `removeAll`                                                                                        | workspace 内按 `resource_type + resource_id IN (...)` 删除全部权限行（general access + collaborator grants），参数化占位符                                                      |
| `WorkspacePermissionsReader.GetWorkspaceUsersPermissions`    | `packages/database/src/models/rbac.ts:131-159` `getWorkspaceUsersPermissions` + `:62-128` `loadWorkspacePermissions` + `packages/const/src/rbac.ts:649-652`      | 知识域内参数化 SQL（等价 `identity/store` 的成员与 `ListEffectivePermissionCodes` 查询）+ 顶层 `identity.ResolveWorkspacePermissionCodes` 内置角色矩阵（depguard 禁止 knowledge 直接 import identity/store）                                 |
| `KnowledgeBaseAccess.AssertKnowledgeBaseBrowsable`           | `apps/server/src/services/knowledgeBaseAccess/index.ts:37-47` `assertKnowledgeBaseBrowsable` + `apps/server/src/services/resourcePermission/index.ts:93-127` `getResourceMeta`、`:214-347` `canPerformResourceAction` / `assertCanPerformResourceAction` | 无作用域读取未删除 `knowledge_bases` 元数据；workspace 不匹配或缺失返回 NOT_FOUND `"Resource not found"`；用 `identity.PermissionEvaluator` 评估 `knowledgeBase` `view`（等价 `edit` 级别），拒绝返回 FORBIDDEN `"You do not have permission to view this resource"` |
| `KnowledgeBaseAccess.AssertContentsNotInRestrictedKnowledgeBase` | `apps/server/src/services/knowledgeBaseAccess/index.ts:95-146` `getRestrictedKnowledgeBaseIds` + `:298-374` `assertContentsNotInRestrictedKnowledgeBase`                                                              | workspace 内 public KB + workspace-wide (`user_id IS NULL`) `use` row，排除 KB 创建者、`knowledge_base:update:all` 持有者与 collaborator `edit` grant；`docs_` ids 查 `documents.knowledge_base_id` / `documents.file_id → knowledge_base_files`，其余查 `knowledge_base_files.file_id`，命中返回 FORBIDDEN 文件 / 文档消息 |
| `DocumentContentAccessChecker.CanViewDocumentContent`        | `apps/server/src/services/documentAccess/index.ts:14-35` `canViewDocumentContent` + `apps/server/src/services/resourcePermission/index.ts:214-347` `canPerformResourceAction`                                              | 用 `grantedPermissions`（nil 时按基线 `??` 解析 active 成员角色 / 全局 DB 授权）+ `meta` + user/workspace 调 `identity.PermissionEvaluator` 评估 `document` `view`（基线 `effectiveAccessLevel='view'`）；拒绝返回 `false, nil`；再执行 restricted KB 检查，FORBIDDEN 映射为 `false, nil`，其余错误保留传播 |
| `KnowledgeBaseAccess.RestrictedKnowledgeBaseIDs` | `apps/server/src/services/knowledgeBaseAccess/index.ts:95-146` `getRestrictedKnowledgeBaseIds` | 导出与受限守卫相同的 restricted 集合计算（public KB + workspace-wide `use` 行，排除 KB 创建者、`knowledge_base:update:all`、collaborator `edit`）；personal/空 workspace 返回空；供 `QueryDocuments` 传入 `ExcludeKnowledgeBaseIDs` |
| `DocumentViewAccessResolver.ResolveDocumentViewAccess` | `apps/server/src/services/documentAccess/index.ts:53-77` `getDocumentForViewer` + `:14-35` `canViewDocumentContent` | 无作用域读取 live `documents` 元数据；缺失/软删/跨 workspace → `None`；同 workspace 用 identity `PermissionEvaluator`（active 成员 RBAC codes + visibility + view 级 general gate）判定 `Allowed` / `Denied`；personal 仅 owner `Allowed`、其余 `None` |
| `DocumentViewAccessResolver.IsActiveWorkspaceMember` | 基线 `resolveWorkspaceGrantedPermissions` 的成员门 | 复用 `WorkspacePermissionsReader` 的 active membership 判定；personal/空 workspace 返回 false（API 仅 workspace 路径调用），供 `QueryDocuments` / `GetFolderBreadcrumb` 拒绝非成员 |

## 3. `DocumentWriter` 行为

按 `DocumentService.createDocument` 的顺序与语义执行：

1. 读取 / 校验参数并清理 id：`knowledgeBaseId` / `parentId` 使用 Go `strings.TrimSpace`，
   空串按缺失处理（与基线 `?.trim() || undefined` 一致）。
2. 非空 `knowledgeBaseId` 时通过同作用域 `store.KnowledgeBaseStore.FindByID` 查找：
   - 不存在、不可见或已软删除 → `app.NewNotFoundError("Knowledge base not found: " + id)`；
   - workspace 作用域时，`visibility` 继承知识库 `visibility`（覆盖调用方传入值）；personal 作用域仍校验 KB 存在但不继承。
3. 非空 `parentId` 时调用 `core.AssertValidDocumentParent`，parent lookup 使用
   `store.NewDocumentParentLookup`（真实 scoped 查询），在插入前拒绝缺失父、跨知识库父、
   非 folder 父（`fileBacked=false`，创建路径没有 self/cycle 规则）。
4. metadata 去除顶层 `agentShare`；当 `knowledgeBaseId != ""` 且 `fileType == "custom/folder"`
   时补入 `knowledgeBaseId` 字段（与基线 folder metadata 一致）。
5. 默认字段：
   - `fileType` 缺省为 `core.CustomDocumentFileType`（`custom/document`）；
   - `title` 同时写入 `title` / `filename`；
   - `source="document"`、`sourceType="api"`、`pages=NULL`；
   - `totalCharCount = core.MeasureDocumentCharCount(content, nil)`（UTF-16 码元，与 JS
     `content.length` 一致；`content == nil` 时为 0）；
   - `totalLineCount = strings.Count(content, "\n") + 1`（`content == nil` 时为 0；空串为 1，
     与基线 `content?.split('\n').length || 0` 一致）。
6. `knowledgeBaseId != ""` 且 `fileType != custom/folder` 时，通过
   `store.DocumentStore.CreateWithMirrorFile` 在同一事务内创建 `files` mirror 行：
   `file_type = fileType`、`name = title`、`size = totalCharCount`、
   `url = "internal://document/placeholder"`、`metadata = 已剥离 agentShare 的 metadata`、
   `parent_id = parentId`、`visibility = 继承后的 visibility`，并写入
   `knowledge_base_files` link 与 `files` FTS outbox；`documents.file_id` 回填该 file id。
   folder 不创建 mirror 行，仍只在 `metadata` 补入 `knowledgeBaseId`。不做对象上传/`global_files`。
7. 通过 `store.DocumentStore.CreateWithMirrorFile` 插入 document（同事务写 document FTS outbox）
   并返回完整结果（含真实 `created_at` / `updated_at`）。

写前校验（KB 存在性、父守卫）均发生在写库之前，失败不会产生 `documents` / `files` 行；
mirror file 或 document 任一步失败整笔事务回滚。

## 4. `RoomWriter` 与 `DocumentWriteContext` 生产装配

`RoomWriter` 通过 `store.DocumentStore.UpdateDocumentAtomic` 在单个 PostgreSQL 事务内复刻
`DocumentService.updateDocument` 的直接行更新路径（不含 live room）：

- 事务内 `SELECT ... FOR UPDATE` 读取 scoped 当前行；缺失/不可见返回
  `app.NewNotFoundError("Document not found")`，`expectedUpdatedAt` 与锁定行毫秒版本不一致返回
  `app.NewConflictError("Document has been updated by another session")`（API → `CodeAborted`）；
- **editorData**：非 HTML 且写入携带 editorData 时保留原始值（含 diff 节点），HTML 文档丢弃写入
  的 editorData，且当前 `editor_data` 非空时在同一事务清空；
- **history**：以 `core.NormalizeEditorDataDiffNodes` 计算当前/下一 accepted view，JSON 深度相等
  时 `HistoryAppended=false`；变化时 `HistoryAppended=true`，同事务追加/合并
  `document_histories`（快照为**更新前**的 accepted view，默认 `saveSource=autosave`，
  `breakAutosaveWindow`、`saveSource`、`history` attribution 语义与基线一致，按 source trim）；
  `SavedAt` 仅在 `HistoryAppended=true` 时等于提交后的 `updated_at`，否则为 nil；
- **mention diff**：`HistoryAppended=true` 时按 accepted view 计算新增 member mention id
  （pending `add` diff 块不计，去重，排除已存在；`AddedMentionUserIDs` 不再恒空）；
- **edit lock**：仅协作文档（workspace 且 doc workspace 非空且 visibility != private）且 body 变更
  （`historyAppended || htmlTypeChanged || content 真正变化`）且 `origin != "room-projection"` 时调用
  `app.DocumentEditLockChecker.CanWriteDocument(ctx, scope, id, lockOwnerId)`；拒绝返回
  `app.NewConflictError("Document is being edited by another user")`（API → `CodeAborted`）。
  默认 Redis checker 读 `editlock:document:<id>`，Redis 缺失/异常 fail-open；
- **写额度**：`params.Content != nil || editorDataParam != nil` 时在锁定行上计算
  `previousCharCount` / `nextCharCount`（UTF-16 最大值）并调用
  `core.AssertDocumentWriteWithinLimit`；拒绝返回 `*core.DocumentCharLimitError` 且不写库；
- **字段更新**：`content` + `total_char_count` / `total_line_count`、`fileType`、`title`/`filename`、
  `metadata`（store 剥离 `agentShare`）、`parentId`（三态，显式 NULL detach）、原始 editorData；
- **files 同步**：`title` 或 `parentId` 写入且文档 `file_id` 非空时，同事务更新 `files.name` /
  `files.parent_id` / `updated_at` 并写 `files` FTS outbox；无 `file_id` 不动 files；
- **outbox**：document 行发生更新（含仅 historyAppended 触发的 `updated_at` 推进）时同事务写
  `documents` outbox；无字段且无 history 时不调用更新、不推进 `updated_at`、返回当前
  `UpdatedAt`、`SavedAt=nil`、`Changed=false`；
- **返回**：`HistoryAppended`、`SavedAt`、`UpdatedAt`、`AddedMentionUserIDs` 与内部
  `HistoryID`/`Changed`（不进入 proto 响应）；`restoreFromHistoryId` 仅为基线入参兼容透传，
  不在服务端反查历史；恢复由调用方携带 `content`/`editorData` 且以 `save_source=restore` 记录，
  仍受 `writeSource=user` 的写额度约束。

**仍保留的缺口（不声称等价）：**

1. 不实现 live collab room 投影/条件写/重试；`origin="room-projection"` 仅跳过 edit lock，仍直写行；
2. 不实现 `acquire/get/releaseDocumentLock` RPC 与 `lock.changed` 事件；
3. `dropPageRooms`、knowledge 回收站 TrashService purge RPC 与真实 WebSocket/Redis Streams
   resource-event 传输不在本层（`ResourceEventPublisher` 默认 no-op，可注入真实实现）；
4. `MentionNotifier` 默认 nil（基线 OSS business slot 亦为 no-op），需由调用方注入。

### 4.1 `NewDocumentWriteContext` 生产装配

`NewDocumentWriteContext(db, actor, opts...)` 为单次已认证请求构造一份不可变的
`app.DocumentWriteContext`（不跨请求复用）：

- `Actor`：`actor`（`WorkspaceID == ""` 为 personal）；
- `Documents`：`NewDocumentLookup(db, actor, visibility)`；
- `DocumentWriter`：`NewDocumentWriter(db, actor, visibility)`；
- `RoomWriter`：`NewRoomWriterWithOptions(db, actor, ...)`，装配 caller visibility、写额度
  checker 与 edit lock checker（默认 env Redis fail-open，见 §4.2）；
- `DocumentDeleter`：`NewDocumentDeleter(db, actor, visibility)` / `NewDocumentDeleterWithObjectDeleter(db, actor, visibility, deleter)`；
- `KnowledgeBaseAccess`：`NewKnowledgeBaseAccess(db)`；
- `ResourceMeta`：`NewResourceMetaReader(db, actor, visibility)`；
- `ResourcePermissions`：`NewResourcePermissionWriter(db, actor)`；
- `ResourcePermissionRemove`：`NewResourcePermissionRemover(db, actor)`；
- `WorkspacePermissions` / `DocumentContentAccess`：对应真实适配器；
- `AfterResponse`：默认 `ImmediateAfterResponse{}`（同步执行 work，对应无 `after()` host 的
  基线回退），可 `WithAfterResponse` 注入；
- `SnapshotBuilder`：默认 `NewMarkdownSnapshotBuilder()`（见 §4.3），可
  `WithSnapshotBuilder` 注入；
- `CharLimitChecker`：默认 `core.UnlimitedDocumentCharLimitChecker{}`（基线 OSS 不限额），
  可 `WithCharLimitChecker` 注入 plan 限额；
- `EditLockChecker`：默认 `RedisDocumentEditLock`（`platform/redis` AgentRuntime 客户端；
  Redis 未配置或出错 fail-open），可 `WithEditLockChecker` 注入 fake/自定义实现；
- `MentionNotifier`：默认 nil（可选缺口），可 `WithMentionNotifier` 注入；
- `WorkRegistrar`：默认 `NewDocumentWorkRegistrar(db)`（真实 PG `works`/`work_versions`），
  可 `WithDocumentWorkRegistrar` 替换；只在 `operation_id` 非空且 owned/running 时生效，
  错误 best-effort 吞掉，不影响文档写结果；
- `ResourceEvents`：默认 `NoopResourceEventPublisher{}`，可 `WithResourceEventPublisher` 注入；
  workspace 且 `Changed=true` 的更新会发布 `doc.updated`（同样 best-effort）；
- `WithCallerAgentVisibility` 透传 public-agent 收紧规则。

### 4.2 `RoomWriter` 事务内检查（替代旧 `charLimitRoomWriter`）

旧包装层 `charLimitRoomWriter` 的写前检查已并入 `RoomWriter` 的 `UpdateDocumentAtomic`
`prepare` 回调，在 `SELECT ... FOR UPDATE` 后、任何写入前按基线顺序执行：

1. **存在性**：锁定行不存在/不可见返回 `app.NewNotFoundError("Document not found")`；
2. **expectedUpdatedAt**：与锁定行 `updated_at` 毫秒版本比较，早于/晚于均返回
   `app.NewConflictError("Document has been updated by another session")`；不再有写前读 + 写时
   写的 TOCTOU 窗口；
3. **HTML / accepted view / history / mention diff**：见 §4 列表；
4. **edit lock**：见 §4，仅在 body 变化且协作文档时调用 checker；
5. **写额度**：`core.MeasureDocumentCharCount` 测当前与下一状态下 `max(content.length,
   countEditorDataText(editorData))`，调用 `core.AssertDocumentWriteWithinLimit`
   （`PreviousCharCount` 为当前值、`Source` 取 `params.WriteSource`，空值按 user；
   `WorkspaceID` 为空时传 nil）。拒绝返回 `*core.DocumentCharLimitError`，`app` 映射
   `BAD_REQUEST`，此时尚未写库。

`previousCharCount` 包含当前 `editor_data` 文本计数；HTML 文档在 `ResolveDocumentWrite` 阶段已
丢弃 `EditorData`，与基线「HTML 只量 content」一致。

### 4.3 `MarkdownSnapshotBuilder` 默认实现

`MarkdownSnapshotBuilder` 实现 `core.MarkdownSnapshotBuilder`，把 Markdown 转成 Lexical 形状的
JSON（`root{type, format, indent, version, direction, children}`）：空/纯空白 → 空 children；
支持 ATX 标题、段落、围栏代码块（```/~~~，含语言）、引用、有序/无序列表。它**不是**基线
Node headless editor 的完整 CommonMark 实现：不解析行内强调/链接/图片，不生成稳定 Lexical
node id，也不提供往返 Markdown 导出；需要完全等价时用 `WithSnapshotBuilder` 注入。

## 5. `DocumentLookup` / `DocumentDeleter` / `ResourceMetaReader` 细节

- `DocumentLookup` 每次调用基于构造器 `actor` 构造作用域 `store.DocumentStore`：
  personal 强制 `user_id = actor.UserID AND workspace_id IS NULL`，workspace 强制匹配
  `workspace_id` 并应用 visibility/creator private 规则；软删除行永远排除；SQL NULL 关系列
  映射为空串。
- `DocumentLookup.FindByID` 使用 `store.DocumentStore.FindByID`（summary 投影），因此
  `Content` / `EditorData` 为零值；`FindBySlug` 使用完整投影并保留 `content` / `editor_data` /
  `pages`。当前 `app` 写流只从 lookup 读取 id / 父 / 文件 / KB/fileType/title/visibility，不依赖
  `FindByID` 的正文列；更新额度/history/mention/files 所需当前行由
  `Store.UpdateDocumentAtomic` 在事务内 `FindByIDFull ... FOR UPDATE` 读取（§4.2）。
- `DocumentLookup.FindByIDs` 映射 `store.DocumentStore.FindByIDs`（保持去重后的输入顺序；
  缺失/软删/越权/普通 agentShare 行省略），供 `DeleteDocumentsFromInput` 批量预检。
- `DocumentLookup.IsAncestorOf` 与 store / 基线一致，使用**不做作用域过滤**的递归 CTE（深度上限
  512，起点算自身）；安全边界由 `writeFlow` 先做 scoped 父可见性与父存在性检查完成，跨用户 /
  跨 workspace 的父节点在进入 cycle 判断前已拒绝。
- `DocumentDeleter.DeleteDocument` 适配 `store.DocumentStore.DeleteSubtree`（LOBE-799 起传入
  `DocumentDeleteOptions.ObjectDeleter`，通过 `WithDocumentObjectStorage` / `WithDocumentObjectDeleter`
  装配）：以调用者 ownership
  作用域（personal `user_id = actor AND workspace_id IS NULL`；workspace 同 workspace 且
  nullable/public 或本人 private/owner）与 `is_deleted IS NOT TRUE` 递归收集根节点及沿
  `custom/folder` 链可达的后代后一次性硬删除，返回删除行数。根节点不可见/空 id 返回 0；
  非 folder 子节点的后代、他人 private 子节点与软删节点不删，由 FK `ON DELETE SET NULL` 提升
  为根；递归子节点查询不附加 `agentShare` provenance 过滤（对应基线 `buildWorkspaceWhere`
  子节点查询，根节点在 app 层先经 `FindByID` readScope 校验）。
- `ResourceMetaReader` 只支持 `app.ResourceTypeDocument`；其他资源类型返回 `(nil, nil)`。
  与基线不带作用域的 `getResourceMeta` 相比，本适配器复用 scoped `DocumentStore`，因此
  - 跨用户 / 跨 workspace / 他人 private / 软删除 /ordinary `agentShare` 行返回 `(nil, nil)`；
  - `UserID` / `Visibility` / `WorkspaceID` 的 SQL NULL 映射为 `""`；
  - 该差异不会放宽写流：scope 隔离是验收要求，且 `app.AssertCanCreateUnderParent` 对 nil meta
    直接返回 `NOT_FOUND "Parent document not found"`。

## 6. `ResourcePermissionWriter` / `ResourcePermissionRemover` / `WorkspacePermissionsReader` 行为与差异

### 6.1 `ResourcePermissionWriter.SetAccessLevel`

- 按 `app.SetAccessLevelParams` 执行与 `identity/store.Writer.SetGeneralAccess` 等价的参数化 upsert SQL（knowledge 受 depguard 限制不得 import `identity/store`），写入
  `resource_permissions` 中 `workspace_id + resource_type + resource_id` 且 `user_id IS NULL`
  的 workspace 级 general access 行；`ON CONFLICT ... WHERE user_id IS NULL` 更新
  `access_level`、`created_by`、`updated_at = now()`，保留原 `id` / `created_at`，不触碰同一资源
  的成员级 collaborator grants。
- 构造器绑定请求 `actor` scope：`actor.WorkspaceID` 必填且必须与 `params.WorkspaceID` 一致；
  空 workspace、空 resource type、空 resource ID、空 accessLevel 返回
  `ErrInvalidResourcePermissionParams` 包装的可读错误；跨 workspace 调用被拒绝，不影响其它
  workspace 行。
- nil receiver / nil `*sql.DB` 返回 `store.ErrNilDB`；nil context 按后台 context 处理，已取消
  context 在任何 SQL 前返回 `ctx.Err()`。
- **与基线差异 / 边界**：基线 `setAccessLevel` 由 router 先做资源存在性、权限管理与
  `isAccessLevelAllowed` 校验，并在 `agentGroup` 时额外级联虚拟 agent；本适配器只实现模型层单行
  upsert（与 `ResourcePermissionModel.setAccessLevel` 对齐），不做路由层授权/类型矩阵/级联；
  WriteFlow 当前仅用于 `document=edit`。`updated_at` 使用数据库 `now()`，基线使用应用进程
  `new Date()`。

### 6.2 `WorkspacePermissionsReader.GetWorkspaceUsersPermissions`

- 空 `UserIDs` 返回空 map（不报错）；重复 user id 去重并保持请求顺序，显式空串 user id 在
  `RequireMembership=false` 时保留为无权限键（与基线 Map 行为一致）。
- 每个用户通过等价于 `GetWorkspaceMembership` 的参数化 SQL 读取成员状态（
  `workspace_members.deleted_at IS NULL` 且 `workspaces` 连接成功才算 active；`deleted_at`
  非空即 removed），active 成员用 `rawRole` + `primary_owner_id == userID` 归一化（非 primary 的
  `owner` 标签降为 admin）；非成员/removed 无内置角色矩阵权限。
- 全局 DB 授权通过等价于 `ListEffectivePermissionCodes` 的参数化 SQL（workspace 作用域
  `rbac_user_roles.workspace_id IS NULL`、`rbac_roles.is_active`、`rbac_permissions.is_active`、
  `expires_at IS NULL OR expires_at > at`）读取；`WithWorkspacePermissionsClock` 可注入用于
  `expires_at` 判定的时钟（默认 `time.Now()`）。
- 内置角色矩阵与 DB 授权通过顶层 `identity.ResolveWorkspacePermissionCodes` 合并并去重；
  `RequireMembership=true` 时丢弃非 active 成员（连同其全局授权）；`RequireMembership=false`
  时非成员仍返回其全局 DB 授权（无权限时返回非 nil 空切片）。
- 构造器作用域校验：`params.WorkspaceID` 与 `actor.WorkspaceID` 必填且一致，跨 workspace 请求
  返回 `ErrInvalidWorkspacePermissionsParams`；成员与权限查询均带精确 workspace 条件/全局授权
  规则，不泄漏其它 workspace 的成员身份或 per-workspace `rbac_user_roles` 行。
- **与基线差异 / 边界**：
  1. 采用按用户查询成员 + 全局授权码（N+1 参数化查询），基线是成员/全局授权两条批量查询；
     没有同一事务快照，极端并发下成员与授权可能来自相邻时刻；
  2. 复用顶层 `identity.ResolveWorkspacePermissionCodes`（内部 `NormalizeWorkspaceRole`），因此除基线 `legacyRoleToWorkspaceRole` 支持的
     `owner/admin/member/viewer` 外也识别 `workspace_*` 角色标签（既有 identity core 约定）；
  3. 全局 DB 授权码由 identity 查询按 `code COLLATE "C"` 排序后并入，基线查询顺序未显式排序；
  4. 与基线静态方法一样不校验调用者是否具备读取该 workspace 的权限（由上层路由/actor 负责），
     也不读取 per-workspace 自定义 RBAC 角色。

### 6.3 `KnowledgeBaseAccess`

- `AssertKnowledgeBaseBrowsable`：personal 作用域（`actor.WorkspaceID` 为空）直接通过；workspace 作用域
  以无调用者作用域的只读查询读取未删除 `knowledge_bases` 元数据（`is_deleted IS NOT TRUE`），缺失或
  `workspace_id` 不匹配返回 `NOT_FOUND "Resource not found"`。随后通过既有
  `WorkspacePermissionsReader` 读取 caller 的 active 成员角色矩阵 + 未过期全局 DB 授权，读取
  workspace-wide (`user_id IS NULL`) general access 行与 caller 的 collaborator grant，再用顶层
  `identity.PermissionEvaluator` 评估 `knowledgeBase` 的 `view`（知识库没有 `view` 级别，required 为
  `edit`）。因此 `use` general access 会挡住普通成员，但 creator、拥有
  `knowledge_base:update:all` 的 workspace owner/admin、或持有 collaborator `edit` grant 的成员可通过；
  拒绝返回 `FORBIDDEN "You do not have permission to view this resource"`。
- `AssertContentsNotInRestrictedKnowledgeBase`：仅 workspace 作用域且 ids 非空时执行。restricted 集合
  按基线规则：`resource_permissions` 中同 workspace、`resource_type='knowledgeBase'`、
  `user_id IS NULL`、`access_level='use'`，且关联 `knowledge_bases.visibility='public'`、排除
  `kb.user_id = caller` 的 KB；若 caller 为 active 成员且权限码含 `knowledge_base:update:all` 则返回空集；
  否则再排除同 workspace 内 caller 的 collaborator `edit` grant。ids 按 `docs_` 前缀分成 documents 与
  files 两组：files 查 `knowledge_base_files(file_id, knowledge_base_id)`，documents 查
  `documents.knowledge_base_id` 或 `documents.file_id → knowledge_base_files`（左连接）；文件检查先于文档
  检查，命中分别返回 `FORBIDDEN "Only knowledge base managers can view this file"` /
  `"Only knowledge base managers can view this document"`。
- **与基线差异 / 缺口**：
  1. **不实现 agent/project mount usable resolver**：基线 `getKnowledgeBaseIdsMountedByBrowsers`
     （`knowledgeBaseAccess/index.ts:171-260`）允许 agent 挂载者对受限 KB 的检索豁免；本端口签名没有
     resolver 选项，因此 `assertContentsNotInRestrictedKnowledgeBase` 始终不应用挂载豁免，受限内容保持阻断。
     基线中的 `UsableKnowledgeBaseResolver` 留待后续 agent 接线层实现。
  2. 端口需要的 `assertKnowledgeBaseBrowsable`、`assertContentsNotInRestrictedKnowledgeBase`
     已实现，LOBE-753 补充导出了 `RestrictedKnowledgeBaseIDs`（与 restricted 集合同一 SQL/权限
     规则）；仍未实现 `getUseLevelKnowledgeBaseIds`、`assertFileNotInRestrictedKnowledgeBase`、
     `filterRestrictedKnowledgeBases`、`assertKnowledgeItemsAccessible` 等基线便捷方法。
  3. 元数据读取遵循基线 `getResourceMeta` 的 `is_deleted IS NOT TRUE`（不额外判断 `deleted_at`）；
     restricted SQL 与基线 Drizzle 查询一致，不附加 `kb.workspace_id` / `kb.is_deleted` 过滤，只按
     `visibility='public'` 与 `kb.user_id <> caller` 约束（额外 `DISTINCT` 去重不影响结果）。
  4. 权限判定复用顶层 `identity.PermissionEvaluator`：`visibility` 为 `private` 或 `owner` 均按
     creator-only 拒绝非创建者，未认证 / removed / 非成员被拒；基线 `canPerformResourceAction` 只显式判断
     `=== 'private'`，owner 语义以 LOBE-616 identity 规则为准。
  5. 每次调用由多个独立只读查询组成（成员 / RBAC、general access、collaborator grant、restricted 集合），
     没有单事务快照；并发改写权限时可能观察到相邻时刻的组合，与基线 Drizzle 多次查询的边界一致。
  6. SQL / driver 错误以操作上下文包装并保留 `%w`，不把 SQL 文本或 DSN / 密钥写入错误消息。

### 6.4 `DocumentContentAccessChecker`

- `CanViewDocumentContent`：按基线 `canViewDocumentContent`：workspace 为空或 `meta.WorkspaceID` 与
  `params.WorkspaceID` 不一致时直接返回 `(false, nil)`；随后以 `grantedPermissions`、`meta`、user、
  workspace 调用 `identity.PermissionEvaluator` 评估 `document` 的 `view`（基线传入
  `effectiveAccessLevel: 'view'`，document required 为 `view`，所以 evaluator 默认 `edit` general access
  即可满足，适配器不查询文档 general access / collaborator 行）。`grantedPermissions` 非 nil（含显式空切片）
  时按调用方已解析的权限码信任并视为 active 成员，匹配基线 `grantedPermissions ?? resolveWorkspaceGrantedPermissions`
  的信任边界；为 nil 时通过 `WorkspacePermissionsReader` 按 active 成员角色矩阵 + 全局 DB 授权解析（受
  `WithDocumentContentAccessClock` 注入时钟影响），非成员被拒。权限判定为 false 返回 `(false, nil)`；
  通过后对 `[]string{params.ResourceID}` 执行同一 restricted KB 检查：`app.IsForbidden` 映射为
  `(false, nil)`，其他错误保持错误返回（包装操作上下文，不泄漏 SQL / 密钥）。
- **与基线差异 / 缺口**：
  1. 不实现文档分享（share token / `document_shares`）规则：端口参数只有 `meta` / granted permissions /
     user / workspace / document id，mention 路径也不携带 share reference；只覆盖 workspace general access 与
     restricted KB 检查。
  2. 复用 6.3 的 restricted KB 集合逻辑，因此同样没有 agent/project mount usable resolver 与文档分享
     豁免；`docs_*` → `knowledge_base_files` 的间接链接同样阻断。
  3. identity evaluator 额外校验 `visibility`（`private` / `owner` 非 creator 拒绝）与未认证状态；
     `GrantedPermissions` 非 nil 时视为 active 以对齐基线对传入权限码的信任，nil 时才会查询 active 成员。
  4. 基线 `effectiveAccessLevel='view'` 使文档 general access 无法降到 view 以下；对合法存储级别与
     evaluator 默认 `edit` 等价，不额外校验历史异常 `access_level` 行。
  5. 受限检查的数据库错误直接传播给调用方（基线 `canViewDocumentContent` 只吞 `TRPCError(FORBIDDEN)`，
     其他错误 rethrow），与基线一致。

### 6.5 `ResourcePermissionRemover.RemoveAllResourcePermissions`

- 对应基线 `ResourcePermissionModel.removeAll(resourceType, resourceId)`：在
  `resource_permissions` 中删除 `workspace_id = targetWorkspace AND resource_type = $2 AND
  resource_id IN (...)` 的全部行（同时覆盖 workspace 级 `user_id IS NULL` general access 与
  成员 collaborator grant）。
- 构造器绑定请求 actor 的 workspace；`workspaceID` 必填且必须与 `actor.WorkspaceID` 一致，
  否则返回 `ErrInvalidResourcePermissionRemoveParams`。`resourceIDs` 为空是 no-op；空串 id
  返回参数错误；重复 id 会去重。nil receiver / nil `*sql.DB` 返回 `store.ErrNilDB`，nil ctx
  按后台 context 处理，已取消 context 在任何 SQL 前返回 `ctx.Err()`。
- SQL 只用参数化 `IN` 占位符（不拼接值）；错误仅包装操作上下文，不写 SQL 文本/绑定值。

## 7. 保持注入的端口与未实现范围

本包**不实现**以下能力，调用方需继续注入（或后续任务实现）：

- `app.DocumentMentionNotifier`（`NewDocumentWriteContext` 默认留 nil；mention diff 已计算并
  经 `added_mention_user_ids` 返回，注入 notifier 后按去重/权限复核/AfterResponse 投递）；
- 真实 WebSocket / Redis Streams resource-event 传输（`ResourceEventPublisher` 默认 no-op，
  可注入真实 publisher）、SLACK 等业务提及通知 slot；
- S3 对象上传、文件上传 / 解析 / RAG、协同 room 投影/条件写/重试、`dropPageRooms`、
  document lock acquire/get/release RPC、API/ConnectRPC 路由与 `cmd/lobe-core` 装配。
- `app.KnowledgeBaseAccess` / `app.DocumentContentAccessChecker` 的 agent/project mount usable resolver
  （`getKnowledgeBaseIdsMountedByBrowsers`）与文档分享 token 规则（`document_shares`）未实现。
- 文档协同 room 清理（LOBE-799 已补齐 `DocumentDeleter` 对关联 `files` 行与 stored object 的事务内级联，
  但仍不 drop page room，也未接 knowledge TrashService 的 purge RPC）；
  `CreateDocumentsFromInput` / `DeleteDocumentsFromInput` 无跨条事务。

其他已知差异 / 边界：

- `strings.TrimSpace` 与 JS `String.prototype.trim()` 在极端 Unicode 空白码点上可能有差异；
- `DocumentWriter` 的 KB / 父只读校验与插入不在同一事务中（mirror file + document 插入同事务）；
  校验失败保证不写，但并发删除父节点 / 知识库后的外键竞争仍可能由数据库报错；
- `DocumentLookup.IsAncestorOf` 的 CTE 与 store 一样不受作用域、visibility 或回收站过滤；
- 本包只映射 `document` 资源；`ResourceMetaReader` 不读取 agent /knowledgeBase/group 的元数据；
- `RoomWriter` 不执行 live room 投影/重试（`origin="room-projection"` 仅跳过 edit lock）；
  `restoreFromHistoryId` 为入参兼容透传，不在服务端反查历史，恢复需调用方提供 body 并以
  `saveSource=restore` 记录；`history` attribution 仅 app 内部调用方可传（API 不暴露）。
- `NewDocumentWriteContext` 默认 `CharLimitChecker` 为 `UnlimitedDocumentCharLimitChecker`
  （基线 OSS 默认）、`AfterResponse` 为同步 `ImmediateAfterResponse`、
  `SnapshotBuilder` 为简化行级 `MarkdownSnapshotBuilder`；生产需要限额/真实 Lexical 时请
  注入对应实现。

## 8. 测试与门禁

真实 PostgreSQL 集成测试使用独立临时数据库前缀 `lobe_native_knowledge_wiring_`：

- `TestMain` 创建临时数据库、执行全部 Goose migration，测试结束只 DROP 自己的临时数据库并检查
  `lobe_native_knowledge_wiring_*` 残留；**不会创建、读取或删除 `lobechat_test_hl`**；
- 覆盖矩阵：
  - `personal_integration_test.go`：personal `app.CreateDocumentFromInput` 真实写入、slug 父解析、
    UTF-16 字符计数、行数、metadata agentShare 剥离、visibility、missing parent 写前拒绝；
  - `workspace_integration_test.go`：workspace 创建（KB 存在性、public/private visibility 继承、
    KB 缺失拒绝、默认权限端口回填、KB mirror file）、`app.UpdateDocumentFromInput` 移动父节点 +
    content/title/metadata 更新、真实 `UpdatedAt`、`expectedUpdatedAt` 冲突无写入（无 history 时
    `SavedAt=nil`）；
  - `rejection_integration_test.go`：跨 workspace、他人 private、跨用户 personal、跨 KB 父、
    非 folder 父、self parent、祖先环均在写前拒绝，跨作用域更新不改行；
  - `adapters_integration_test.go`：真实 PG 上的 `FindByID`/`FindBySlug`/`IsAncestorOf`/
    `GetResourceMeta`、作用域隔离、软删除过滤、NULL→`""` 映射、public-agent 收紧、nil db /nil
    receiver / 空输入 /nil context / 已取消 context、HTML editorData 清理。
  - `permissions_integration_test.go`：真实 PG 上 `SetAccessLevel` 新增/更新（保留 id/created_at、
    刷新 updated_at/created_by）、不触碰 collaborator grant、跨 workspace 隔离、空参数/scope
    不匹配/nil db/nil receiver/取消 context；`GetWorkspaceUsersPermissions` 角色矩阵（owner/admin/
    member/viewer、非 primary owner 降为 admin）、全局 DB 授权（active/future/过期边界/停用角色与
    权限/去重）、per-workspace 授权行忽略、`RequireMembership` true/false、removed/outsider/未知/
    空用户、空 UserIDs、跨 workspace 隔离、clock 注入与错误路径。
  - `access_wiring_integration_test.go`：真实 PG 上 `KnowledgeBaseAccess` workspace 成员 / admin /
    creator / collaborator edit/use 浏览矩阵、personal 直通、跨 workspace / 缺失 / 删除 /
    removed/outsider 的非成员拒绝与 FORBIDDEN/NOT_FOUND 消息；restricted 集合的 workspace-wide `use`
    vs 私有 KB / 他 workspace row / 成员级 grant 过滤、`docs_*` 与 file id 分类、直接 KB 与 file 间接链接、
    多 KB 共享文件 over-hiding、混合 ids 顺序、creator/admin/collaborator edit 豁免、全局 RBAC
    grant 注入时钟过期边界、个人作用域 / 空 ids / nil context / nil db / nil receiver / 取消 context，
    以及 `app.CreateDocumentFromInput` 真实适配器拒绝受限 KB 且不落库；`DocumentContentAccessChecker`
    allowed/denied/private/cross-workspace、restricted KB 直接与 file 链接返回 false、creator /
    collaborator / admin 豁免、nil `GrantedPermissions` 解析 active 成员权限码、non-member 拒绝、
    nil context、取消 context、closed DB 错误传播且不泄漏 SQL / DSN / 密码。
  - `write_context_integration_test.go`：`MarkdownSnapshotBuilder` 的标题/段落/代码/引用/列表块
    结构；`NewDocumentWriteContext` 默认装配（builder / immediate AfterResponse / unlimited
    CharLimitChecker / MentionNotifier nil）；personal 与 workspace 下经生产上下文完成
    `CreateDocumentFromInput` / `UpdateDocumentFromInput` / `DeleteDocumentFromInput`；
    注入限额时更新在写前被拒（`*core.DocumentCharLimitError`、行不变）；缺失文档更新返回
    `app.ErrorKindNotFound`；workspace 删除清理 general access 与 collaborator 权限行。
  - `room_writer_history_mentions_integration_test.go`：真实 PG 上 history 追加/手动 attribution、
    autosave 10 分钟窗口合并/`breakAutosaveWindow`/新桶、restore saveSource、无变化不写、
    history 插入失败整笔回滚与 accepted-view mention diff（去重/pending add 忽略）；
  - `room_writer_guards_files_integration_test.go`：workspace edit lock（body 变更拒绝/元数据放行/
    private 跳过/`lockOwnerId` 透传）、`expectedUpdatedAt` 事务内校验、双 goroutine 并发仅一胜、
    files name/parentId 同步与 file outbox、KB mirror file 创建/folder 不建文件/`knowledge_base_files`
    link；
  - `document_work_integration_test.go`：真实 PG `works`/`work_versions` 登记（running/owned 操作、
    root operation 解析、visitor topic 排除、跨 workspace/非 running/未知操作 no-op、description
    截断、重复更新复用 Work 并递增版本）、`NewDocumentWriteContext` 默认 Work/resource-event hook；
  - `api/document_write_side_pg_test.go`：API 级 history/autosave/break/restore、mention 通知/
    权限复核/AfterResponse、KB mirror file 与更新同步、`operation_id` Work 登记、expectedUpdatedAt
    并发冲突与 edit lock `CodeAborted`。
  - `document_delete_test.go`（store 包）：`DeleteSubtree` personal/workspace 文件夹子树级联、
    非 folder 子节点后代 detach、他人 private 与软删隔离、跨用户/跨 workspace 零删除、环终止、
    nil db / 空 id / 取消 context。
门禁命令：

```bash
go test -timeout 300s -count=1 ./internal/domain/knowledge/...
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

若并行测试触发 PostgreSQL `SQLSTATE 53200`（共享内存 / 锁预算），按任务要求串行复跑：

```bash
go test -p 1 -timeout 300s -count=1 ./internal/domain/knowledge/...
```


## 9. L3-21 knowledge Chunk 真实接线（适配器与工厂）

本任务在主线 `27e83f5bff34c8f41b79d30c7b88a5a327d4523a` 上，把 `app.ChunkService` /
`ContentChunk` 的端口接到现有真实基础设施：`store.FileStore`（含 L3-18 `UpdateTaskIDs` /
`ChunkTaskID` / `EmbeddingTaskID` 投影）、`store.AsyncTaskStore` 与
`platform/workerclient.Client.ChunkDocument`。不修改 `app/chunk_*.go`、`store/**`、`api/**`、
`proto/**` 或生成物。

### 9.1 导出 API（新增文件）

```go
// chunk_file_store.go
func NewChunkFileStore(db *sql.DB, actor app.Actor) *ChunkFileStore
func (s *ChunkFileStore) FindByID(ctx context.Context, fileID string) (*app.ChunkFileRecord, error)
func (s *ChunkFileStore) Update(ctx context.Context, fileID string, update app.ChunkFileUpdate) error

// chunk_async_task_store.go
func NewAsyncTaskStore(db *sql.DB, actor app.Actor) *AsyncTaskStore
func (s *AsyncTaskStore) Create(ctx context.Context, params app.AsyncTaskCreateParams) (string, error)
func (s *AsyncTaskStore) FindByID(ctx context.Context, taskID string) (*app.AsyncTaskRecord, error)
func (s *AsyncTaskStore) Update(ctx context.Context, taskID string, params app.AsyncTaskUpdateParams) error

// chunk_content_worker.go
func NewContentChunkWorker(client *workerclient.Client) *ContentChunkWorker
func (w *ContentChunkWorker) ChunkContentInWorker(
    ctx context.Context, filename string, content []byte,
) ([]core.DocumentChunk, error)

// chunk_service.go
func NewChunkService(
    db *sql.DB,
    actor app.Actor,
    rules string,
    workerClient *workerclient.Client,
    trigger app.AsyncTaskTrigger,
) *app.ChunkService
```

所有适配器按请求构造、构造后不可变；`actor.UserID` / `actor.WorkspaceID` 决定 store scope
（`WorkspaceID` 为空或纯空白为 personal，非空 trim 后为 workspace）。`NewChunkService` 用
`actor.UserID` / `actor.WorkspaceID` 填充 `app.ChunkServiceConfig`，并装配
`NewContentChunkWorker(workerClient)` → `app.NewContentChunk(rules, worker)` 与真实
`ChunkFileStore` / `AsyncTaskStore`；`trigger` 仍由调用方注入。

### 9.2 基线 file:line 映射

| 本包实现 | 基线位置（`5270b46b30a`） | 语义 |
| --- | --- | --- |
| `ChunkFileStore.FindByID` | `packages/database/src/models/file.ts:556-570` `findById` | 复用 `store.FileStore.FindByID` 的 personal/workspace scope、`visibility`、`is_deleted IS NOT TRUE` 与 ordinary `agentShare` 过滤；映射 `ChunkTaskID` / `EmbeddingTaskID`（SQL NULL → `""`）；不存在/不可见返回 `(nil, nil)` |
| `ChunkFileStore.Update` | `packages/database/src/models/file.ts:718-722` `update` | 仅将非 nil 的 `ChunkTaskID` / `EmbeddingTaskID` 映射为 `store.FileTaskUpdate` 的 `SetOptional`，调用 `UpdateTaskIDs`；刷新 `updated_at`；不可见/软删/`agentShare` 返回 `store.ErrFileNotFound`，FK/UUID 错误保留 `*store.WriteError` |
| `AsyncTaskStore.Create` | `packages/database/src/models/asyncTask.ts:34-51` `create` | 映射 `Type/Status/Metadata/ParentID` 到 `store.AsyncTaskCreate`，user/workspace 取自 actor；返回 DB 生成 UUID |
| `AsyncTaskStore.FindByID` | `packages/database/src/models/asyncTask.ts:54-59` `findById` | 映射 `ID/Status/Type/Error`；`Error` jsonb 对象解码为 `app.AsyncTaskError`（支持 `{body:{detail}}` 与基线 `IAsyncTaskError` 允许的 legacy string body），SQL NULL / JSON null / 非对象值按 nil；越权/缺失 `(nil, nil)` |
| `AsyncTaskStore.Update` | `packages/database/src/models/asyncTask.ts:117-121` `update` | 非 nil `Status` 写 `status`；非 nil `Error` 序列化为基线 `{name, body:{detail}}` jsonb；nil 字段不写；越权/缺失返回 `store.ErrAsyncTaskNotFound` |
| `ContentChunkWorker.ChunkContentInWorker` | `apps/server/src/services/fileParse/index.ts:139-149` `chunkContentInWorker`；`proto/lobehub/internal/v1/worker.proto:33,253-286` `ChunkDocument` | 调 `workerclient.Client.ChunkDocument`，只发送 `Filename` 与 `Content`（format/parse/chunk/request options 保持未设置）；`DocumentChunk` → `core.DocumentChunk`：`PageContent=text`、`ID=""`（proto 无 chunk id），`Metadata` 保留 `index/charCount/byteCount` 及可选 `headingPath/location/lineStart/lineEnd` |
| `NewChunkService` | `apps/server/src/services/chunk/index.ts:16-31` 构造器；`:33-35` `chunkContent`；`:37-83` `asyncEmbeddingFileChunks`；`:88-144` `asyncParseFileToChunks`；`apps/server/src/modules/ContentChunk/index.ts:21-81` | 真实 File/AsyncTask 端口的调用顺序与错误语义由既有 `app.ChunkService` / `ContentChunk` 保持不变；工厂只负责装配真实依赖与 scope |

### 9.3 `ContentChunkWorker` 映射与错误语义

- 请求：`ChunkDocumentRequest{Content: content, Filename: filename}`；不传 `Format` /
  `ParseOptions` / `ChunkOptions` / `RequestOptions`，由 worker 根据文件名解析格式并沿用
  `workerclient.Config` 超时/context deadline。
- 响应：跳过 nil 元素，空列表返回非 nil 空切片；`Metadata` 始终含 `index`（uint32）、
  `charCount` / `byteCount`（uint64）；非空 `headingPath` 复制为 `[]string`；`location` oneof
  映射为 `{"type":"pdfPage","page":...}` / `{"type":"xlsxSheet","name":...,"row":...}` /
  `{"type":"pptxSlide","slide":...}` / `{"type":"epubChapter","index":...,"title":...}`
  （可选 `row` / `title` 仅在 proto 指针非 nil 时写入）；`lineStart` / `lineEnd` 仅在 proto
  指针非 nil 时写入。
- 错误：
  - 已取消/已超时的入参 context 在发起 RPC 前直接返回 `ctx.Err()`（无 RPC）；
  - RPC 返回错误且调用方 `ctx.Err() != nil` 时返回 `ctx.Err()`，保留
    `errors.Is(err, context.Canceled/DeadlineExceeded)`；
  - 其余 gRPC 错误原样返回 `*workerclient.Error`（保留 `Op` / `Code` / `Message` / cause 与
    `errors.Is(err, workerclient.ErrUnavailable/ErrInvalidArgument/...)` 语义），不吞成通用错误；
  - nil client 仍走 `workerclient` 的 closed 语义（`*workerclient.Error` + `ErrClosed`）；nil
    receiver 返回 `workerclient.ErrClosed`；nil context 按 `context.Background()`。
- **差异**：proto `DocumentChunk` 没有 id / 任意 metadata；`core.DocumentChunk.ID` 保持空串，
  `Metadata` 为适配器合成的结构化字段（非基线 loader 原始 metadata map）。Rust worker 的
  `index` / `char_count` 等字段因此不再丢失，但 key 名为 Go 适配器约定（见上）。

### 9.4 真实 PG 集成测试与门禁

`chunk_adapters_integration_test.go` 与 `chunk_service_integration_test.go` 复用既有临时库
harness（`TestMain` 创建 `lobe_native_knowledge_wiring_*` 临时库并跑完整 Goose 迁移，结束
`DROP DATABASE`；不创建/删除 `lobechat_test_hl`）；`fixtures_test.go` 的 `resetDatabase`
补充 truncate `async_tasks`。覆盖：

- `TestChunkFileStoreAdapterWithRealPG`：真实 PG 映射（含 task id）、partial update、personal/
  workspace/private/agentShare/软删/跨用户/跨 workspace 隔离、缺失/不可见 `ErrFileNotFound`、
  FK/UUID typed `WriteError`、nil store/db 与取消 context；
- `TestChunkAsyncTaskStoreAdapterWithRealPG`：Create→Find→Update、父子/元数据/jsonb error 往返、
  legacy string body、NULL/JSON null/非对象 error→nil、默认 `{}` metadata、workspace 成员共享与
  personal/跨 workspace 隔离、`ErrAsyncTaskNotFound`、nil store/db 与取消 context；
- `chunk_content_worker_test.go`：仅监听 `127.0.0.1:0` 的 fake gRPC WorkerService server（不访问
  外部网络），覆盖请求字段、响应映射（含四种 location）、空响应、typed gRPC error、context
  预取消/在途取消/deadline、nil context/client/receiver，以及 `NewChunkService` 经 fake worker
  执行 `ChunkContent`；
- `TestChunkServiceAsyncParseFileToChunksWithRealPG`：经真实适配器执行 `AsyncParseFileToChunks`
  覆盖 skipExist 命中/未命中与强制重建、无 loader（dwg）不建任务、缺失文件、超大文件
  Error task + `FileTooLargeToParse` + 不触发、边界 size 仍 Processing、正常 Processing +
  chunkTaskId + trigger 参数、trigger 失败 `TaskTriggerError`、跨用户/跨 workspace 隔离与
  workspace 参数透传；
- `TestChunkServiceAsyncEmbeddingFileChunksWithRealPG`：经真实适配器执行
  `AsyncEmbeddingFileChunks` 覆盖 Pending/embeddingTaskId/trigger 参数、缺失文件返回 nil、
  trigger 失败 `TaskTriggerError`、触发前业务 procedure 已标 Error 时保留业务 Error（如
  `EmbeddingError`）不被覆盖、跨用户/跨 workspace 隔离；
- `TestChunkServiceFactoryNilDBReturnsStoreError`：nil db 工厂仍返回非 nil 服务，真实端口调用
  返回 `store.ErrNilDB`。

门禁命令（真实 PG 测试统一由主负责人 `-p 1` 串行运行；若出现 `SQLSTATE 53200` 按同命令复跑）：

```bash
go test -p 1 -timeout 300s -count=1 ./internal/domain/knowledge/... ./internal/platform/workerclient/...
go vet ./internal/domain/knowledge/... ./internal/platform/workerclient/...
golangci-lint run ./internal/domain/knowledge/... ./internal/platform/workerclient/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

### 9.5 明确缺口 / 未实现项

1. **真实 async trigger / 后台执行**：`NewChunkService` 只接收调用方注入的 `app.AsyncTaskTrigger`；
   没有 `createAsyncCaller` / 真实 async router 实现、River workflow、后台 task worker 执行、
   APP_URL/WAF 代理处理。trigger 失败时 `TaskTriggerError` / 保留业务 Error 的语义只通过测试
   fake trigger 与真实 `AsyncTaskStore` 验证。
2. **解析结果落库 / embedding**：L3-21 本身不实现 `chunk` / `document_chunks` 表写入；
   LOBE-777 已在 §16 通过 `KnowledgeIngestService` 与 `ChunkStore.ReplaceByDocumentID`
   补齐上传 Complete → Document → 解析分块 → chunks/document_chunks 落库。embedding
   向量化、检索与 RAG 仍不在本层；`ChunkDocumentResponse.metadata` 汇总字段仍未消费。
3. **worker 路由范围**：`ContentChunk` 的 `doc2x` 占位、`unstructured` 与 `doc2x,default` 等规则
   保持 app 层既有行为；适配器只实现 `default` 路径的 `ChunkDocument` RPC，未新增 unstructured /
   doc2x 后端，未修改 proto/gen。
4. **未接通 API / 装配入口**：不新增 ConnectRPC/tRPC/HTTP 路由或 `cmd/lobe-core` 装配；不实现
   真实 S3/文件上传、权限/访问控制复核、mention/通知或 Work 登记。
5. **真实 worker 运行**：测试使用本地 loopback fake gRPC server 验证 RPC 契约与错误映射，不启动
   Rust lobe-worker 进程，不访问真实外部网络；`workerclient.New` 未暴露 bufconn dialer，因此用
   loopback TCP fake server 而非 bufconn。
6. **proto chunk 信息损失**：proto `DocumentChunk` 无 `id` / 原始 `metadata` 字段，适配器将
   `index/charCount/byteCount/headingPath/location/lineStart/lineEnd` 折叠到
   `core.DocumentChunk.Metadata`，`ID` 为空；基线 loader 产生的 `metadata`（如 xlsx `row` /
   `sheetName`、`source`）不来自 proto 原样字段，仅 location 映射到结构化 key。
7. **错误类型范围**：只保留 `workerclient` 的 typed/sentinel/context 语义；未将 worker gRPC
   错误转换为 `core.FileParseError` / `FileParseBudgetError`（共享限制短路逻辑不受影响，因为
   当前真实 RPC 错误不携带这些 core 类型）。

## 10. L3-34 knowledge wiring E：KnowledgeBaseSearchService 真实存储适配器

本任务不改 `app/search_*.go`、`proto/`、`api/` 或既有适配器行为，把 L3-28 预留的
`app.KnowledgeBaseSearchService` 端口接到真实 PostgreSQL store：在 `knowledge/store` 补
4 个只读查询方法，在 `knowledge/wiring` 新增 `search_adapters.go` /
`search_factory.go`，并用真实 PG + fake embedding provider 验证端到端流程。

### 10.1 新增 store 查询方法与 PG 测试

| store 方法 | 基线位置 | 语义 |
| --- | --- | --- |
| `ChunkStore.SemanticSearchForChat(ctx, embedding, fileIDs, topK)` | `packages/database/src/models/chunk.ts:207-253` `ChunkModel.semanticSearchForChat` | `chunks LEFT JOIN embeddings LEFT JOIN file_chunks LEFT JOIN files`，`1 - (embeddings <=> $query::vector)` 作 similarity，`ORDER BY similarity DESC, chunks.id ASC`，`LIMIT topK`；`chunks` 与 `file_chunks` 应用 personal/workspace scope（与 `buildWorkspaceWhere` 一致），`files` 仅取名与 id 不做 scope 过滤（与基线左连接一致）；`Table` chunk 按 `ChunkModel.mapChunkText` 拼接 `text_as_html`；空 fileIDs / `topK <= 0` 返回空切片且不查询；nil embedding / 非 1024 维 / NaN / Inf 返回 `*store.WriteError` invalid input |
| `KnowledgeBaseStore.FindFileIDsByKnowledgeBaseIDs(ctx, kbIDs)` | `packages/database/src/server/services/knowledgeBase/index.ts:169-179` `knowledgeBaseFiles.findMany` + `buildWorkspaceWhere({userId, workspaceId}, knowledgeBaseFiles)` | personal：`user_id = userId AND workspace_id IS NULL`；workspace：`workspace_id = ws`；无 visibility / soft-delete 列；保留重复 file id，稳定按 `knowledge_base_id, file_id` 排序；空输入不查询 |
| `DocumentStore.SearchKnowledgeBaseDocuments(ctx, query, kbIDs, limit)` | `packages/database/src/repositories/ftsSearch/postgres/documents.ts:238-352` `searchKnowledgeBaseDocuments` + `pgLike/dialect.ts` | 仅实现 `pg_like`（无扩展 `ILIKE`）方言：`title` 权重 4、`slug` 3、`content` 1；字段命中 exact/prefix/contains/all-terms 分别计 `weight*4/3/2/1`；inline 文档按 `documents.knowledge_base_id`，file-backed 文档按 `documents.file_id → knowledge_base_files.file_id` 两条查询各自 `LIMIT limit` 后按 document id 去重取最高分、`score DESC` 稳定排序并 `LIMIT limit`；排除 `file_type = 'custom/folder'`、软删、跨 scope、`documents.metadata` 与引用 `files.metadata` 的 `agentShare`；空白 query / 空 kbIDs 返回空切片；`limit <= 0` 返回 invalid input |
| `DocumentStore.SearchKnowledgeBaseDocumentsPgSearch(ctx, query, kbIDs, limit)` | `packages/database/src/repositories/ftsSearch/postgres/documents.ts:238-352` + `pgSearch/dialect.ts` + `utils/bm25.ts` | ParadeDB `pg_search` 方言：`title/slug/content @@@ $q`（`sanitizeBm25Query` 去 boolean/hyphen→空格/48 词上限/Tantivy 转义）、`paradedb.score(documents.id)`、inline + file-backed 两条单表 BM25 扫描；personal 候选池 `max(limit*5,500)`、workspace 用 `limit`；合并同 document id 取最高分、`score DESC` 稳定排序与 `limit`；过滤条件与 pg_like 一致；空白 query/空 kbIDs 返回空，`limit <= 0`/纯 boolean query 为 invalid input |
| `DocumentStore.ListRevokedFromAllAgents(ctx, documentIDs)` | `packages/database/src/models/agentDocuments/agentDocument/queries.ts:419-445` `listRevokedFromAllAgents` + `:379-403` `listKnowledgeBaseMemberIds` | 过滤空串 / 合法 UUID（与 `isUuid` 一致）并去重；按 `agent_documents` 的 personal/workspace scope 且 backing document 非 `agentShare` 读取 bindings；`deleted_at IS NULL` 且 `access_self & 2 == 2` 视为 live；候选再减去仍是 KB 成员（inline user KB：`knowledge_bases.type` 为 NULL 或不在 `agent/project`；或经 `knowledge_base_files` 关联）的文档 |

对应 store 层真实 PG 测试在 `store/search_extensions_test.go`：
`TestChunkStoreSemanticSearchForChatWithRealPG`（排序、limit、Table 文本、scope 隔离、空输入/
维度校验/取消）、`TestKnowledgeBaseStoreFindFileIDsByKnowledgeBaseIDsWithRealPG`（personal/
workspace/他人隔离、顺序与重复保留）、`TestDocumentStoreSearchKnowledgeBaseDocumentsWithRealPG`
（inline/file-backed 合并、权重排序、limit、多词 AND、workspace 可见性、agentShare/软删/folder 过滤、
`%`/`_` 通配转义）、`TestDocumentStoreListRevokedFromAllAgentsWithRealPG`（live/disabled/deleted/
KB 成员豁免、UUID 过滤、scope 隔离）。

LOBE-740 补充（`store/document_search_pg_search_test.go` / `..._internal_test.go`）：
`TestDocumentStoreSearchKnowledgeBaseDocumentsPgSearchWithRealPG` 先检查
`pg_extension` 是否安装 `pg_search`：未安装时明确 `t.Skip` 并依赖 `TestSanitizeBm25Query` +
`TestBuildPgSearchQueries`（SQL 片段/占位符/参数/scope 单元测试）；安装时执行真实 ParadeDB
BM25 查询（inline + file-backed 合并、评分排序、limit、多词 AND、workspace 可见性、
agentShare/软删/folder 过滤、纯 boolean/limit 校验）。当前 ParadeDB PostgreSQL 17 环境已安装
`pg_search`，真实查询已执行通过。

### 10.2 新增 wiring 导出 API

```go
// 可注入的 embedding 端口（结构等价于 app.SearchEmbeddingGenerator，另提供函数适配器）
type EmbeddingProvider interface {
    Embed(ctx context.Context, params app.EmbeddingParams) (app.EmbeddingResponse, error)
}
type EmbeddingProviderFunc func(context.Context, app.EmbeddingParams) (app.EmbeddingResponse, error)

// LOBE-740 真实 OpenAI-compatible Embedding 适配器（可注入 HTTP client/配置/KeyVaults）
type EmbeddingProviderConfig struct {
    BaseURL string
    Endpoint string
    APIKey string
    HTTPClient *http.Client
    Getenv func(string) string
    ProviderConfigs EmbeddingProviderConfigReader
    KeyVaultsDecryptor EmbeddingKeyVaultsDecryptor
    OnRequest EmbeddingObserver
}
func NewOpenAICompatibleEmbeddingProvider(db *sql.DB, config EmbeddingProviderConfig) *OpenAICompatibleEmbeddingProvider
func NewSQLEmbeddingProviderConfigReader(db *sql.DB) *SQLEmbeddingProviderConfigReader
// EmbeddingProviderConfigReader / SQL reader 读取 ai_providers（personal/workspace scope），
// KeyVaultsGateKeeper 解密 key_vaults；错误类型 ErrEmbeddingProviderUnsupported /
// ErrEmbeddingProviderConfigRequired / EmbeddingProviderError。

// LOBE-740 FTS provider 选择与 pg_search 适配器
type FtsSearchProvider string // pg_like / pg_search / elasticsearch
type FtsSearchConfig struct { Provider FtsSearchProvider; Elasticsearch *ElasticsearchFtsSearchConfig }
func LoadFtsSearchConfig(getenv ...Getenv) (FtsSearchConfig, error) // 基线默认 pg_search
func LoadFtsSearchConfigWithOptions(options FtsSearchConfigOptions, getenv ...Getenv) (FtsSearchConfig, error)
func ResolveFtsSearchProvider(defaultProvider FtsSearchProvider, getenv ...Getenv) (FtsSearchProvider, error)
func NewFtsDocumentSearcher(db *sql.DB, provider FtsSearchProvider) (app.KnowledgeBaseDocumentSearcher, error)
func NewPgSearchDocumentSearcher(db *sql.DB) *PgSearchDocumentSearcher
// FtsSearchBackendUnavailableError；ElasticsearchFtsSearchClient 为未实现的接口槽位

// 真实 PG/环境适配器（单请求构造、并发安全）
func NewKnowledgeBaseFileSearchStore(db *sql.DB) *KnowledgeBaseFileSearchStore
func (s *KnowledgeBaseFileSearchStore) FindFileIDsByKnowledgeBaseIDs(ctx, actor, knowledgeBaseIDs) ([]string, error)

func NewChunkSemanticSearcher(db *sql.DB) *ChunkSemanticSearcher
func (s *ChunkSemanticSearcher) SemanticSearchForChat(ctx, scope, params) ([]app.ChatSemanticSearchChunk, error)

func NewDocumentSearcher(db *sql.DB) *DocumentSearcher
func (s *DocumentSearcher) SearchKnowledgeBaseDocuments(ctx, scope, params) ([]app.FtsSearchKnowledgeBaseDocumentHit, error)

func NewDocumentSearchStore(db *sql.DB) *DocumentSearchStore
func (s *DocumentSearchStore) FindByID/FindByFileID/ListRevokedFromAllAgents(ctx, scope, ...) (...)

func NewFileSearchStore(db *sql.DB) *FileSearchStore
func (s *FileSearchStore) FindByID(ctx, scope, fileID) (*app.SearchFileRecord, error)

func NewFileSearchParser(db *sql.DB, opts ...FileSearchParserOption) *FileSearchParser
func WithFileSearchParserFunc(fn SearchFileParserFunc) FileSearchParserOption
var ErrSearchFileParserUnavailable = errors.New(...)

func NewSearchAccessChecker(db *sql.DB, opts ...SearchAccessOption) *SearchAccessChecker
func WithSearchAccessClock(now func() time.Time) SearchAccessOption

func NewEnterpriseContentScopes() *EnterpriseContentScopes // OSS 恒空
func NewUserSettingsStore(db *sql.DB) *UserSettingsStore
func NewEnvDeploymentFilesConfigReader(getenv ...func(string) string) *EnvDeploymentFilesConfigReader

// 装配工厂：nil 端口自动选择上面的真实适配器
type KnowledgeSearchConfig struct {
    UserID, WorkspaceID, CallerAgentVisibility, AskerID string
    Embedding EmbeddingProvider
    EmbeddingConfig *EmbeddingProviderConfig // 与 Embedding 皆 nil 时保持旧 vector 未配置语义
    KnowledgeBaseFiles    app.SearchKnowledgeBaseFileStore
    Chunks                app.SemanticChunkSearcher
    FTSDocuments          app.KnowledgeBaseDocumentSearcher
    FTSProvider           FtsSearchProvider // 空值解析 FTS_SEARCH_PROVIDER；未设置保留 pg_like 默认
    Documents             app.SearchDocumentStore
    Files                 app.SearchFileStore
    FileParser            app.SearchFileParser
    SearchAccess          app.SearchAccessChecker
    EnterpriseScopes      app.EnterpriseContentScopeResolver
    UserSettings          app.UserSettingsReader
    DeploymentFilesConfig app.DeploymentFilesConfigReader
    Now                   func() time.Time
}
func NewKnowledgeBaseSearchService(db *sql.DB, config KnowledgeSearchConfig) *app.KnowledgeBaseSearchService
```

### 10.3 基线 file:line 映射

| 本包实现 | 基线位置 | 语义 |
| --- | --- | --- |
| `KnowledgeBaseFileSearchStore.FindFileIDsByKnowledgeBaseIDs` | `apps/server/src/services/knowledgeBase/index.ts:167-179` | actor.UserID/WorkspaceID 决定 scope，不含 callerAgentVisibility；返回顺序 fileIds（保留重复） |
| `ChunkSemanticSearcher.SemanticSearchForChat` | `packages/database/src/models/chunk.ts:207-253` | 委托 `ChunkStore.SemanticSearchForChat`；scope 取 `SearchScope.UserID/WorkspaceID`，忽略 `CallerAgentVisibility`（ChunkModel 基线无该参数）；`Query` 不参与 SQL；空 fileIds 直接返回空 |
| `DocumentSearcher.SearchKnowledgeBaseDocuments` | `apps/server/src/repositories/ftsSearch/index.ts:273-289` + `postgres/documents.ts:238-352` | 委托 `DocumentStore.SearchKnowledgeBaseDocuments`；scope 消费 `CallerAgentVisibility`；空白 query/空 kbIDs 返回空；`relevance = 1 + 2*(1 - score/maxScore)`（maxScore 为 0 时 3）；`snippet` 截断至 300 UTF-16 码元并补 `...`；`title = title || filename || "Untitled"`；`Usage` 忽略 |
| `PgSearchDocumentSearcher.SearchKnowledgeBaseDocuments` | `apps/server/src/repositories/ftsSearch/index.ts:273-289` + `pgSearch/dialect.ts` + `postgres/documents.ts:238-352` | 委托 `DocumentStore.SearchKnowledgeBaseDocumentsPgSearch`；scope 消费 `CallerAgentVisibility`；空白 query/空 kbIDs 返回空；与 pg_like 共用 `mapDocumentSearchHits`（relevance/title/snippet/UpdatedAt/FileID/KBID 映射）；`Usage` 忽略 |
| `OpenAICompatibleEmbeddingProvider.Embed` | `apps/server/src/services/knowledgeBase/index.ts:147-185` + `apps/server/src/modules/ModelRuntime/index.ts:585-710` + `packages/model-runtime/src/core/openaiCompatible/index.ts:529-557` | `POST {baseURL}/embeddings`，body `{model,input,dimensions,encoding_format:"float",user}`；`ai_providers.settings.sdkType` 解析 custom openai；KeyVaults/env 凭据与 baseURL 顺序对齐 `getParamsFromPayload`（含 canUseServerProviderConfig 限制）；`trigger` 通过 `OnRequest` 观测；错误脱敏 |
| `SQLEmbeddingProviderConfigReader.GetEmbeddingProvider` | `packages/database/src/models/aiProvider.ts` `getAiProviderById` + `packages/database/src/utils/workspace.ts` `buildWorkspaceWhere` | personal：`id=$1 AND user_id=$2 AND workspace_id IS NULL`；workspace：`id=$1 AND workspace_id=$2`（ai_providers 无 visibility）；读取 `key_vaults`/`settings`，无行 `(nil,nil)` |
| `LoadFtsSearchConfig` / `ResolveFtsSearchProvider` / `NewFtsDocumentSearcher` | `apps/server/src/services/ftsSearch/index.ts:31-175` + `packages/env/src/ftsSearch.ts` | 解析 `FTS_SEARCH_PROVIDER`(default pg_search)/`ES_URL`/`ES_API_KEY`/`ES_INDEX_NAMESPACE`(NODE_ENV=development 时 lobehub-dev)/`ES_ALLOW_INSECURE_HTTP`；非法值报错；elasticsearch 配置条件与基线一致；工厂 pg_like/pg_search 返回对应适配器，elasticsearch 显式 `FtsSearchBackendUnavailableError` 不 fallback |
| `DocumentSearchStore.FindByID` | `packages/database/src/models/document.ts:373-380` + `readScope` | 使用 `DocumentStore.FindByIDFull`，带 callerAgentVisibility、visibility、软删、普通 provenance 与 file reference provenance 过滤；映射 id/title/filename/content/metadata/sourceType/fileId/fileType；缺失 `(nil,nil)` |
| `DocumentSearchStore.FindByFileID` | `packages/database/src/models/document.ts:494-516` | 使用 `DocumentStore.FindByFileID`（非 placeholder、按 `created_at, id` 取最老、普通 file 引用 provenance、callerAgentVisibility） |
| `DocumentSearchStore.ListRevokedFromAllAgents` | `packages/database/src/models/agentDocuments/agentDocument/queries.ts:419-445` | 按基线构造标准（不带 callerAgentVisibility）scope 调用 `DocumentStore.ListRevokedFromAllAgents` |
| `FileSearchStore.FindByID` | `packages/database/src/models/file.ts:556-569` | 使用 `store.FileStore.FindByID`：scope、软删、普通 `agentShare` provenance 过滤 |
| `FileSearchParser.ParseFile` | `apps/server/src/services/document/index.ts:976-1057` | 幂等重查 `FindByFileID` 命中直接返回 `{content, metadata}`；未命中调用可选注入 hook，否则返回 `ErrSearchFileParserUnavailable` |
| `SearchAccessChecker.AssertContentsNotInRestrictedKnowledgeBase` | `apps/server/src/services/knowledgeBaseAccess/index.ts:298-374` | 复用既有 `restrictedKnowledgeBaseIDs` 规则；restricted 非空且提供 resolver 时先调用 `resolveUsable(ctx, copy(restricted))` 扣除 usable 集合；再按 `docs_`/file 分类分别报 `Only knowledge base managers can view this document/file`；resolver 与 DB 错误原样传播；既有 3 参数 `KnowledgeBaseAccess` 行为不变 |
| `EnterpriseContentScopes.ResolveEnterpriseContentScopes` | `apps/server/src/services/enterpriseKnowledge/contentAccess.ts:154-159` | OSS `isEnterpriseKnowledgeEnabled() === false`，恒返回空 map |
| `UserSettingsStore.GetUserSettings` | `packages/database/src/models/user.ts:263-265` + `fileEmbeddingModel.ts:18-27` | 读取 `user_settings.system_agent` jsonb 的 `fileEmbedding.{model,provider}`；无行 `(nil,nil)`；部分 pick 保留空字符串由 app 回退；只消费该字段 |
| `EnvDeploymentFilesConfigReader.GetServerDefaultFilesConfig` | `apps/server/src/server/globalConfig/index.ts:262-264` + `parseFilesConfig.ts:11-64` | 解析 `DEFAULT_FILES_CONFIG`：空 env 返回 `DefaultFileEmbeddingModelItem`；支持全角逗号；`embedding_model=provider/model` 取首个 `/` 前为 provider、其余为 model；缺失 `=`/空 key/value 抛 `Invalid environment variable format.`；`embedding_model`/`reranker_model` 格式不完整抛 `Invalid environment variable format.  expected of the form embedding_model=provider/model`；未知 key 忽略；`query_mode`/`reranker_model` 解析但不消费；仅 `embedding_model` 写入 `EmbeddingModel`，其余保持 nil 由 app 回退代码默认 |
| `NewKnowledgeBaseSearchService` | `apps/server/src/services/knowledgeBase/index.ts:102-135` 构造器 | 组装 `app.KnowledgeBaseSearchServiceConfig`，默认全部接真实 PG/环境适配器；`EmbeddingConfig` 可装配真实 OpenAI-compatible adapter（`Embedding` 注入优先，两者 nil 时 vector 路径按 app 配置错误捕获）；`FTSDocuments` 注入优先，否则 `FTSProvider` / `FTS_SEARCH_PROVIDER` 选择，未配置保留 pg_like 默认；ES 显式不可用 |

### 10.4 真实 PG 测试与覆盖矩阵

`search_integration_test.go` 复用既有临时库 harness（`lobe_native_knowledge_wiring_*`，结束只
DROP 自己的临时库，不创建/读取/删除 `lobechat_test_hl`），fake embedding provider 不联网：

- `TestKnowledgeBaseSearchServicePersonalAndWorkspaceWithRealPG`：
  - personal `SemanticSearchForChat`：fake embedding 参数（provider/model/input/1024/semantic_search）、
    KB→file 展开、pgvector 相似度排序、limit、chunks/fileResults 聚合排序、BM25 文档命中与
    relevance/snippet/title、TotalResults；多 KB（kb_a + kb_b）过滤、空 KB 空结果（非 nil 空切片）、
    输入 FileIDs 过滤、topK=1 截断；
  - personal `GetFileContents`：直接文档内容/metadata/originalCharCount/UTF-16 计数/预览/行数；
    file-backed placeholder 改读 backing file 的解析缓存并保留 `docs_*` 结果 id 与 title 覆盖；file
    直接读取解析缓存；缺失文档/文件错误条目；agent revoked 文档返回 `Document not found`；无解析缓存
    且无外部解析器返回 `Failed to parse file: ... file parsing is not wired ...`；空 ids 非 nil 空切片；
  - workspace `SemanticSearchForChat`：workspace chunk/文档 scope、callerAgentVisibility 透传、
    private 文档仅创建者可见、`kb_ws` 受限 KB 仍按基线排序检索；
  - workspace `GetFileContents`：restricted KB 对普通成员返回 FORBIDDEN 文件/文档文案；可选
    `ResolveUsableKnowledgeBaseIDs` 收到 restricted 列表并豁免后成功读取；resolver 错误传播；
    KB creator 豁免；private 文档仅本人可读、他人返回 `Document not found`。
- `TestKnowledgeBaseSearchServiceEmbeddingResolutionAndCancellationWithRealPG`：
  personal `user_settings.system_agent.fileEmbedding` 完整 pick 覆盖部署默认且不调用部署读取；
  workspace 忽略个人 pick 统一用 `DEFAULT_FILES_CONFIG`；pre-cancel 不调用 provider / 端口；
  embedding 期间取消返回 `context.Canceled`；nil provider 与空 embedding 响应作为 vector 路径错误
  写入 `Errors` 而不使方法失败；BM25 `topK=0` 的 invalid input 作为 BM25 路径错误隔离且不丢其他路径。
- `TestEnvDeploymentFilesConfigReader`：空 env 默认、`embedding_model`、仅 `query_mode`、全角逗号、
  格式错误与缺失值错误消息。
- LOBE-740 新增：`embedding_provider_test.go`（httptest 成功/错误脱敏/取消/空响应/非法 JSON/协议不支持/env 与 custom KeyVaults）、`fts_provider_test.go`（配置解析、provider 选择、ES 显式 unavailable、服务不 fallback）、`search_providers_internal_test.go`（统一 relevance/title/snippet 映射）、`search_providers_integration_test.go`（真实 PG `ai_providers` 加密 KeyVaults + httptest embedding server + 真实 pgvector + env `FTS_SEARCH_PROVIDER` 的 pg_like / 条件 pg_search 服务路径、embedding HTTP 失败隔离为 `Errors.Vector`、空 embedding 映射 app `ErrEmptyEmbeddingResponse`）。

门禁命令（真实 PG 测试统一串行 `-p 1`；若遇 `SQLSTATE 53200` 按同命令重跑）：

```bash
go test -p 1 -timeout 300s -count=1 ./internal/domain/knowledge/...
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

### 10.5 与基线的差异 / 已知缺口

1. **Embedding provider**：LOBE-740 已实现 OpenAI-compatible HTTP 适配器（`ai_providers`
   KeyVaults 解密 + 部署 env `{PROVIDER}_API_KEY`/`{PROVIDER}_PROXY_URL` + manifest 默认
   baseURL + 可注入 `HTTPClient`/配置），支持 `DEFAULT_FILES_CONFIG` 选出的 openai/custom
   `sdkType=openai` 与 azure OpenAI-compatible；非 OpenAI 协议（Anthropic/Gemini/Bedrock/
   Vertex/Ollama 等）显式返回 `ErrEmbeddingProviderUnsupported`；未接入 tracing/billing/
   usage hooks（`trigger` 仅 `OnRequest` 可观测）。未提供 `Embedding`/`EmbeddingConfig` 时
   vector 路径仍按 app 配置错误写入 `Errors/Rejections`，不影响 BM25 路径。
2. **FTS/BM25 provider**：LOBE-740 已实现基线 `pg_like` 与 ParadeDB `pg_search` 适配器、
   `LoadFtsSearchConfig` / `ResolveFtsSearchProvider` 选择与显式失败语义；Elasticsearch
   LOBE-757 已补齐 HTTP 客户端（`ElasticsearchFtsSearchHTTPClient`，见 §14）；未显式配置时
   工厂仍返回 `FtsSearchBackendUnavailableError` 且不 fallback（无集群运维/重建 CLI）。
   `NewKnowledgeBaseSearchService` 未配置 env/config 时保留 L3-34 `pg_like` 默认（默认行为
   不倒退），`FTS_SEARCH_PROVIDER=pg_search` 切换 ParadeDB BM25；`Usage` 仍只透传端口参数；
   `pg_like` UTF-16 截断与词项切分使用 Go `strings.Fields` 近似 JS `split(/\s+/)`，极端
   Unicode 空白边界可能有差异。
3. **文件解析 / S3**：不下载 S3 对象、不调用 Rust parser worker、不落解析文档；默认
   `FileSearchParser` 只做幂等解析缓存读取，缓存 miss 返回 `ErrSearchFileParserUnavailable`，由 app
   转为 `Failed to parse file: <message>` 结果条目。需要真实解析时通过
   `WithFileSearchParserFunc` / `KnowledgeSearchConfig.FileParser` 注入。
4. **企业知识库 content scopes**：OSS `isEnterpriseKnowledgeEnabled()` 恒为 false；未实现
   `enterprise_knowledge` 表/节点策略/用户树与业务包查询，`EnterpriseContentScopes` 恒返回空 map；
   需要企业能力时通过 `KnowledgeSearchConfig.EnterpriseScopes` 注入。
5. **向量检索形态**：使用精确 pgvector cosine 距离 `1 - (embeddings <=> $1::vector)` 与
   `ORDER BY similarity DESC`，与基线 SQL 一致；未新增/使用 ANN 索引参数，不做 ANN 索引重建、
   后台搜索任务、相似度阈值或跨 chunk 去重；无 embedding 的 chunk 在 PostgreSQL `DESC` 默认
   `NULLS FIRST` 下可能排前，Go `ChunkSemanticSearchRecord.Similarity` 为 `float64` 将 SQL NULL
   相似度映射为 `0`（基线 JS 为 `null`）。
6. **排序 tie-break**：向量查询追加 `chunks.id ASC`；KB 文件展开按 `knowledge_base_id, file_id`
   排序；文档 search 两路追加 `documents.id`/`hits.id ASC`；基线未显式排序（依赖数据库计划）。
   相似度/分数主排序、去重和 limit 语义相同。
7. **文档搜索执行形态**：inline 与 file-backed 两条 SQL 串行执行（基线 `Promise.all`）；结果合并、
   最高分保留、`relevance` 映射与 300 码元 snippet 截断一致；`limit <= 0` 返回 store invalid input
   错误（基线 backend 抛 `requires a positive limit`），由 app 路径捕获进 `Errors.BM25`。
8. **`GetFileContents` 读取**：沿用既有 app 层逐项串行读取（基线 `pMap` concurrency 3）；文档内容
   只来自 `documents.content` / 解析缓存行，`FileSearchRecord` 只映射 `ID/Name`（与 app 端口一致），
   不返回 S3 URL、不签名、不做文件字段扩展；错误条目文案与顺序保持 app 类型约定。
9. **Access resolver**：`SearchAccessChecker` 支持把 `UsableKnowledgeBaseResolver` 透传到 restricted
   集合扣除；本包不实现 agent/project 挂载查询 `getKnowledgeBaseIdsMountedByBrowsers`，调用方需注入
   resolver（与 `KnowledgeBaseAccess` 既有缺口一致）；既有 3 参数 `KnowledgeBaseAccess` 方法保留
   不变以兼容写流。
10. **配置读取**：`DEFAULT_FILES_CONFIG` 每次调用从 env 读取（基线模块加载时读取）；解析规则与
    错误消息对齐 `parseFilesConfig`，只消费 `embedding_model`；用户设置按请求查询 `user_settings`
    无缓存；未实现多租户/运行时动态配置热更新。
11. **未改 API/生成物**：不新增 ConnectRPC/tRPC/HTTP 路由、proto、`cmd/lobe-core` 装配或后台搜索
    任务；不修改既有 `app/search_*.go`、`api/**`、`store` 既有方法行为（仅新增方法/测试）。

## 11. LOBE-740：搜索生产 provider（真实 Embedding 适配器 + FTS provider 选择 / pg_search）

本节记录在 L3-34/LOBE-729 基础上收口的生产 provider，详细交付报告另见
`internal/domain/knowledge/SEARCH_PROVIDERS_DELIVERY.md`。

### 11.1 新增文件与映射

| 文件 | 基线位置 | 语义 |
| --- | --- | --- |
| `wiring/embedding_provider.go` | `services/knowledgeBase/index.ts:147-185`、`modules/ModelRuntime/index.ts:585-710`、`core/openaiCompatible/index.ts:529-557`、`envs/llm.ts`、`modules/ModelRuntime/apiKeyManager.ts`、`models/aiProvider.ts` | `OpenAICompatibleEmbeddingProvider`（`app.SearchEmbeddingGenerator`）：POST `{baseURL}/embeddings`，body `model/input/dimensions/encoding_format=float/user`；provider/model/dimensions/trigger 来自 `EmbeddingParams`，trigger 经 `OnRequest` 观测；凭据顺序显式 `APIKey` → `ai_providers.key_vaults`（KeyVaultsGateKeeper AES-GCM，兼容 fallback secret）→ `{PROVIDER}_API_KEY`（仅 builtin 且无用户 baseURL）；baseURL 顺序 `Endpoint` → `BaseURL` → key_vaults.baseURL/`endpoint`(azure) → `{PROVIDER}_PROXY_URL`/`AZURE_ENDPOINT` → manifest `default_base_url`；azure baseURL 归一化 `/openai/v1`；HTTP 错误脱敏（redact key/截断 message），空 data 返回空响应由 app 转 `ErrEmptyEmbeddingResponse`；非 OpenAI-compatible manifest 协议显式 `ErrEmbeddingProviderUnsupported` |
| `wiring/fts_provider.go` | `services/ftsSearch/index.ts:31-175`、`envs/ftsSearch.ts:24-69`、`repositories/ftsSearch/pgSearch/dialect.ts` | `FtsSearchProvider`、`LoadFtsSearchConfig` / `LoadFtsSearchConfigWithOptions`、`ResolveFtsSearchProvider`、`NewFtsDocumentSearcher`、`PgSearchDocumentSearcher`、`unavailableDocumentSearcher`、`ElasticsearchFtsSearchConfig`/`ElasticsearchFtsSearchClient` 接口槽位；基线默认配置 pg_search、ES 条件解析、显式 `FtsSearchBackendUnavailableError` 不 fallback |
| `store/document_search_pg_search.go` | `repositories/ftsSearch/postgres/documents.ts:238-352`、`pgSearch/dialect.ts`、`utils/bm25.ts` | `DocumentStore.SearchKnowledgeBaseDocumentsPgSearch`：sanitizeBm25Query、`@@@` 三字段 match、`paradedb.score(documents.id)`、inline/file-backed 两条单表扫描与合并、scope/visibility/软删/folder/agentShare 过滤、personal 候选池 `max(limit*5,500)`、`score DESC` + id tie-break、limit |
| `wiring/search_adapters.go` | `postgres/documents.ts:238-352` + `postgres/results.ts` | 抽取共享 `mapDocumentSearchHits`（pg_like 与 pg_search 共用 relevance/title/snippet/UpdatedAt 映射，行为不变） |
| `wiring/search_factory.go` | `services/knowledgeBase/index.ts:102-135`、`services/ftsSearch/index.ts:145-175` | `KnowledgeSearchConfig` 新增 `EmbeddingConfig *EmbeddingProviderConfig` 与 `FTSProvider FtsSearchProvider`；注入端口优先；`FTS_SEARCH_PROVIDER` 空时保留 pg_like 默认；ES/非法 provider 以 `unavailableDocumentSearcher` 在 BM25 路径报错 |

### 11.2 配置方式

| 目标 | 配置 |
| --- | --- |
| Embedding provider/model | `DEFAULT_FILES_CONFIG=embedding_model=<provider>/<model>` 或 `user_settings.system_agent.fileEmbedding`（app `ResolveFileEmbeddingModel`） |
| Embedding endpoint | `EmbeddingProviderConfig.Endpoint` / `BaseURL`；或 `ai_providers.key_vaults.baseURL`（azure 兼容 `endpoint` 并归一化 `/openai/v1`）；或 `{PROVIDER}_PROXY_URL` / `AZURE_ENDPOINT`；或 manifest `default_base_url` |
| Embedding 凭据 | `EmbeddingProviderConfig.APIKey`；或 `ai_providers.key_vaults`（`KEY_VAULTS_SECRET`/`KEY_VAULTS_FALLBACK_SECRET`）；或 env `{PROVIDER}_API_KEY`（仅 `canUseServerProviderConfig` 成立：builtin、无用户 baseURL、runtimeProvider 一致） |
| Embedding HTTP 注入 | `EmbeddingProviderConfig.HTTPClient` / `Getenv` / `ProviderConfigs` / `KeyVaultsDecryptor` / `OnRequest` |
| FTS provider | `FTS_SEARCH_PROVIDER=pg_like|pg_search|elasticsearch` 或 `KnowledgeSearchConfig.FTSProvider`（显式 config 优先） |
| Elasticsearch 配置（后端未实现） | `ES_URL`、`ES_API_KEY`、`ES_INDEX_NAMESPACE`（`NODE_ENV=development` 默认 `lobehub-dev`）、`ES_ALLOW_INSECURE_HTTP=true`（允许省略 key） |

### 11.3 真实测试与门禁

- `store/document_search_pg_search_internal_test.go`：sanitizer 与 SQL builder（SQL 片段、占位符、参数、scope）单元测试，始终运行。
- `store/document_search_pg_search_test.go`：`TestDocumentStoreSearchKnowledgeBaseDocumentsPgSearchWithRealPG` 先探测 `pg_extension`；无扩展明确 skip 原因，有扩展执行真实 ParadeDB BM25 查询（合并/排序/limit/多词 AND/scope/可见性/agentShare/软删/folder/invalid input/nil store）。
- `wiring/embedding_provider_test.go`：`httptest` 成功（路径/headers/body/维度/user/trigger）、env 与 custom provider KeyVaults、HTTP 401 脱敏、空响应、非法 JSON、协议不支持不联网、缺凭据、pre-cancel 与 in-flight cancel。
- `wiring/fts_provider_test.go`：配置解析（默认 pg_search、pg_like、ES 条件/开发 namespace/非法值）、provider 解析、工厂选择（elasticsearch 显式 unavailable 不 fallback）、服务在 ES 不可用时 BM25 路径报错且不切换。
- `wiring/search_providers_internal_test.go`：`mapDocumentSearchHits` relevance/title/snippet 映射单元。
- `wiring/search_providers_integration_test.go`：真实 PG `ai_providers` 行 + `KeyVaultsGateKeeper` 加密/解密 + `httptest` embedding 服务 + pgvector + env `FTS_SEARCH_PROVIDER` 的 pg_like / 条件 pg_search 服务端到端；embedding HTTP 失败隔离为 `Errors.Vector`（脱敏且 BM25 仍返回）、空 embedding 映射 app `ErrEmptyEmbeddingResponse`。

### 11.4 明确缺口

1. LOBE-740 时 Elasticsearch 仅有配置解析与接口槽位；LOBE-757 已实现 HTTP 客户端与显式配置工厂（§14），仍无真实集群/索引迁移同步/重建 CLI/后台扫描 worker。
2. Embedding 仅实现 OpenAI-compatible 协议（含 custom `sdkType=openai`、azure v1 路径）；Anthropic/Gemini/Bedrock/Vertex/Ollama 等返回显式 unsupported。
3. Embedding 未接入 tracing/billing/usage 落库；trigger 仅 `OnRequest` 观测。
4. `ai_providers` 与 keyvaults 每次请求按需读取（无缓存）；未接多租户/热更新配置。
5. `LoadFtsSearchConfig` 独立默认按基线为 `pg_search`；`NewKnowledgeBaseSearchService` 未收到任何 provider 配置/env 时保留旧 `pg_like` 默认以避免默认行为倒退/无扩展部署报错；设置 `FTS_SEARCH_PROVIDER=pg_search` 即基线默认。
6. `pg_search` SQL 在基线 shape 基础上追加 id tie-break 以稳定测试排序；未接 OTel/metrics 观测 hook；`Usage` 仍仅作为端口参数。
7. 未改动 729 的 `app`/`api` 语义与既有 `pg_like` 方法行为；不接真实外部 embedding/FTS 网络服务，不实现后台搜索任务或 ANN。
## 12. FTS 同步 Outbox 接线与 River Drain Worker（LOBE-741）
### 12.1 Document outbox 生产接线

`DocumentWriter` / `RoomWriter` / `DocumentDeleter` 复用 `store.DocumentStore` 的
创建/更新/删除方法，store 已在业务事务内原子写入
`fts_search_sync_outbox`（详见 `internal/domain/knowledge/store/README.md` §11）。
wiring 侧无需重复入队；`RoomWriter` 的空 patch（`hasPatch=false`）不调用存储更新，
因此也不会产生 outbox 行；更新发生写库时同事务写 `documents` outbox，同步 backing file
时同事务写 `files` outbox（priority 10），任一写入或 history 失败回滚全部 outbox。真实 PG 集成测试
`document_fts_outbox_integration_test.go` 覆盖：

- `DocumentWriter.CreateDocument` → 优先级 10；`RoomWriter.UpdateDocumentThroughRoom`
  更新 → 同 row 合并、revision 递增；空 patch → 无变更、无新 revision；缺失 KB /
  `expectedUpdatedAt` 冲突 → 不入队；`DocumentDeleter.DeleteDocument` → 优先级 0
  且重复删除不入队。
- outbox 故障触发器下，三个适配器分别回滚 create/update/delete，文档与 outbox
  均无残留。

### 12.2 Worker 客户端与 River 任务
- `internal/platform/workerclient` 新增 `Client.FtsSyncDrain` 与
  `Client.FtsSyncStatus`（请求/响应别名补充在 `gen/go/lobehub/internalv1/alias.go`），
  沿用现有超时、metadata/trace 传播、`*Error` 状态码映射与 `Retryable()` 语义；
  `sanitizeMessage` 额外剥离 URL userinfo、裸 `user:pass@host`、Authorization 头与
  `pwd/secret/token/api_key=...` 等敏感片段，连接错误不泄露凭据。
- `fts_sync_worker.go` 提供：
  - `FtsSyncDrainArgs`（`ClaimLimit` 1..100、`RequestTimeoutMS` > 0，均可选）；
    `Kind() = "knowledge_fts_sync_drain"`，`Validate()` / `Request()` 在 RPC 前校验。
  - `FtsSyncDrainWorker`（`Timeout()` 默认 2 分钟、`NextRetry()` 指数退避
    15s~15m 可配置）：`Unavailable` / `DeadlineExceeded` / `ResourceExhausted` /
    `Aborted` 返回错误交由 River 重试；`InvalidArgument` / `FailedPrecondition` /
    `Unimplemented` / `Canceled` / `Internal` / `Unknown` 与无效参数用
    `queue.JobCancel` 立即取消，不消耗重试预算。
  - `FtsSyncDrainError` 只暴露 code、retryable 与脱敏后的 message；日志同样只写
    脱敏文本与计数器，不记录请求 payload / 地址 / 凭据。
  - `RegisterFtsSyncDrainWorker`、`EnqueueFtsSyncDrain`、`FtsSyncDrainInsertOpts`
    （默认 `MaxAttempts=8`）供后续 `cmd/lobe-core` 装配调用；`HasMore` 记录在完成
    日志中，下一次 drain 的调度由调用方负责。
- 测试：
  - `workerclient/fts_sync_test.go` 用 h2c + `connect.NewUnaryHandler` 搭本地 fake
    Connect 服务，覆盖请求 round-trip、`FtsSyncStatus` 嵌套统计、nil 请求、默认/
    单次超时、状态码映射、`WithTimeout` 与连接错误凭据脱敏。
  - `wiring/fts_sync_worker_test.go` 覆盖参数校验、timeout/backoff、错误映射表、
    上下文超时/取消、nil drainer 与错误/日志脱敏。
  - `wiring/fts_sync_worker_river_integration_test.go` 用真实临时 PG + River +
    本地 fake Connect：成功请求透传（claim_limit/timeout_ms）、`Unavailable`
    重试后成功、80ms 尝试超时后重试成功、`FailedPrecondition` 首次即 cancelled
    且 secret 在 `river_job.errors`/日志中脱敏、非法参数零 RPC cancelled、重试
    预算耗尽后 `discarded`。

### 12.3 范围外与缺口

- 不实现 Rust `lobe-fts-sync` drain/Elasticsearch 索引与 `FtsReindexStatus` 客户端
  包装，不接真实 Rust worker/ES；`FtsSyncStatus` 仅提供客户端调用。
- 不新增后台周期任务/自动 reschedule（`HasMore` 由调用方驱动后续入队），不接
  `cmd/lobe-core` 生命周期；不在本层实现全量重索引、dead-letter 运维 CLI。
- LOBE-741 仅 `documents` 实体接入 outbox；LOBE-757 已补齐 `files` /
  `knowledgeBases` 与 KB/文件关联写入（见 §14）；LOBE-819 补齐 `messages` /
  `topics` / `userMemories`（含 memory fanout 与 5 个 memory child 表）在
  conversation / knowledge / agent / workspace store 事务内入队（见
  `internal/domain/knowledge/store/README.md` §11.5 与各域 store README）。仍缺
  `agents` / `chatGroups` 等其它实体触发器和 identity 域 session/user 删除级联；
  Rust `lobe-fts-sync` drain、Elasticsearch 索引投影与 reindex CLI 仍不在本层。

## 13. FileURLAccessor 与 S3 预签名（LOBE-754）

新增 `file_url_accessor.go` 与 `file_url_accessor_test.go`，把对象存储访问接到
`core.FileURLAccessor`：

```go
type ObjectStorageCredentialsResolver interface {
    ResolveCredentials(ctx context.Context) (storage.Credentials, error)
}
type ObjectStoragePresigner interface {
    PresignGet(ctx context.Context, key string, opts storage.PresignGetOptions,
        credentials storage.Credentials) (string, error)
}
type FileStorageKeyResolver interface {
    ResolveStorageKey(ctx context.Context, fileID string) (string, error)
}

type S3FileURLAccessorOptions struct {
    Storage     storage.Config
    ProxyBaseURL string
    Dev          bool
    Disabled     bool
    Presigner    ObjectStoragePresigner
    Credentials  ObjectStorageCredentialsResolver
    KeyResolver  FileStorageKeyResolver
    Clock        func() time.Time
    HTTPClient   *http.Client
}
func NewS3FileURLAccessor(opts S3FileURLAccessorOptions) (*S3FileURLAccessor, error)
func NewS3FileURLAccessorFromEnv(db *sql.DB, options ...S3FileURLAccessorOption) (*S3FileURLAccessor, error)
```

- `GetFileAccessURL` 对齐基线 `FileService.getFileAccessUrl`：非 development 且 file id
  存在时返回 `${LOBEHUB_URL || APP_URL}/f/{id}` 代理 URL（不依赖 S3 凭据）；development
  或直接 `GetFullFileURL` 时走存储 key 解析与签名。
- `GetFullFileURL` 对齐 `S3StaticFileImpl.getFullFileUrl`：`internal://` / 空 URL → `""`；
  公共域名 + `S3_SET_ACL` 生成稳定 CDN URL；否则调用注入 presigner 返回 SigV4 GET URL；
  `/f/{id}` 经 `SQLFileStorageKeyResolver`（基线 `FileModel.getFileById` 无作用域查询）
  反查 `files.url`；支持 path-style bucket 前缀与 virtual-host path。
- 凭据解析：`EnvObjectStorageCredentials` 读取 `S3_ACCESS_KEY_ID` /
  `S3_SECRET_ACCESS_KEY`；`KeyVaultsObjectStorageCredentials` 用
  `platform/crypto.KeyVaultsGateKeeper` 解密 `user_settings.key_vaults` 形状的 AES-GCM
  JSON（读取同名 key 与可选 `S3_SESSION_TOKEN`）。解析错误统一收敛为
  `ErrObjectStorageCredentialsMissing`，不包含密文 / 明文 / secret；`ErrObjectStorageDisabled`
  与 `ErrObjectStorageCredentialsMissing` 由 API 映射为 `FailedPrecondition`。
- `internal/platform/storage` 新增 `Presigner`（固定 `Clock` 的 S3 SigV4 Query
  签名，GET/PUT 无网络 I/O）、`Config.Clock` / `Config.HTTPClient` 注入，以及
  固定测试向量（`X-Amz-Signature =
  354a0a678c04e4b969cbbed05dbd6562b789379c3d9324d988d6afcdd7da470c`）和注入 HTTP
  客户端测试。测试不访问外部网络。
- 测试：`wiring/file_url_accessor_test.go` 覆盖代理 / 公共域名 / 签名 / `/f/{id}`
  SQL key 解析（真实 PG 在 API PG 测试）/ env 与 KeyVaults 凭据 / 缺少凭据 / 禁用 /
  注入 presigner 与 clock / secret 脱敏；`storage/presign_clock_test.go` 覆盖固定向量、
  clock 确定性、PUT ACL、缺凭据不泄露和注入 HTTP client。
- 本层不实现真实 S3 上传/下载、multipart、病毒扫描、对象删除或 edge/router 装配。

## 14. LOBE-757：KB/文件关联 outbox 覆盖 + Elasticsearch FTS 客户端

### 14.1 KB / 文件关联 outbox

`internal/domain/knowledge/store/fts_outbox.go` 新增通用事务内入队 helper
（`enqueueFtsOutboxItemsTx` / `enqueueFtsOutboxIDsTx` /
`enqueueKnowledgeBaseFilesFanoutTx`），并在 `KnowledgeBaseStore`（Create / Update /
Delete / DeleteAll / AddFilesToKnowledgeBase / RemoveFilesFromKnowledgeBase）与
`FileWriteStore`（CreateFile / UpdateFile）中把业务写与 outbox 入队放进同一
`BeginTx` 事务。实体、优先级与回滚测试见
`internal/domain/knowledge/store/README.md` §11.4 与
`store/knowledge_base_fts_outbox_test.go`；真实 PG 故障触发器验证 Add/Remove 及
KB 生命周期失败时业务行、关联行与 outbox 全部回滚。`pg_like` / `pg_search`
既有行为未改动。

### 14.2 Elasticsearch FTS HTTP 客户端

| 本包实现 | 基线位置 | 语义 |
| --- | --- | --- |
| `wiring/elasticsearch_client.go` `ParseElasticsearchURL` / `ResolveElasticsearchTransport` | `packages/database/src/repositories/ftsSearch/elasticsearch/url.ts` | 绝对 URL、禁止 URL 内嵌凭据、HTTPS 除非 loopback 或 `ES_ALLOW_INSECURE_HTTP=true`、无 key 必须显式 insecure、API key 不得经非 loopback 明文 HTTP 发送；认证头 `ApiKey <key>` |
| `ElasticsearchFtsSearchHTTPClient.Search` / `SearchKnowledgeBaseDocuments` | `apps/server/src/services/ftsSearch/elasticsearch.ts`、`repositories/ftsSearch/elasticsearch/candidates.ts`、`hydration.ts` | `POST /<namespace>-documents/_search`；query 归一化（trim、`-`→空格、空白折叠）与 768/字段数预算截断；`multi_match` `title^4,slug^3,content` `operator=and` `type=best_fields`；scope/visibility 过滤（personal user_id + workspace_id 缺失；workspace public 仅 visibility null/public，普通 workspace 追加 own user_id）；`knowledge_base_ids` terms、排除 `custom/folder` 与 `fts_search_sync_deleted`；`size = TopK*4`、`sort _score desc,id asc`、highlight title/slug/content；响应解析 `_id`/`_score`/`highlight`/`_source`/`total`/`took`，错误响应只提取 `"type"` 标识并映射 authentication/authorization/index_not_found/request_too_large/rate_limited/server_error/invalid_query/too_many_clauses/unknown_http_error |
| `ElasticsearchFtsSearchHTTPClient` PG hydration | `repositories/ftsSearch/elasticsearch/hydration.ts` `hydrateKnowledgeBaseDocuments` | 有 `db` 时按 scope + visibility + 软删 + folder + agentShare（documents 与 files 引用）过滤命中，再按 `documents.knowledge_base_id` 或 `knowledge_base_files`（scope）匹配请求 KB；relevance `1 + 2*(1 - score/maxScore)`（maxScore 0 → 3），snippet 优先 highlight content 否则 PG content 截断 300 UTF-16 码元；`db == nil` 时从 highlight/_source 映射 |
| `NewFtsDocumentSearcherWithOptions` / `KnowledgeSearchConfig.FTSConfig` | `apps/server/src/services/ftsSearch/index.ts` 工厂 | `elasticsearch` 显式配置启用（`FTSConfig.Elasticsearch` 或 `ES_URL`/`ES_API_KEY`/`ES_INDEX_NAMESPACE`/`ES_ALLOW_INSECURE_HTTP`），缺失配置返回显式 unavailable 错误，不回落 pg_like/pg_search；`FTSHTTPClient` / `FTSRequestTimeout` 可注入 |
| `LoadElasticsearchFtsSearchConfig` | `envs/ftsSearch.ts` | 独立解析 ES 配置，保留 `NODE_ENV=development` → `lobehub-dev` 与非法值拒绝语义 |

超时/取消/错误映射与脱敏：请求级 `context.WithTimeout`（默认 10s，可配置）；
超时返回 `ElasticsearchFtsSearchError{Code: timeout}` 且 `errors.Is(err,
context.DeadlineExceeded)`，取消返回 `canceled` 且 `errors.Is(err,
context.Canceled)`；非 200 响应体最多读取 16KB 只用于提取 `"type"`，`Error()` 不包含
URL、API key、请求体或响应 reason。

### 14.3 测试与缺口

- `wiring/elasticsearch_client_test.go`（httptest fake server，不接真实 ES）覆盖：
  配置/transport 安全校验与 env 解析；请求路径/认证头/body 映射（个人/workspace
  public 过滤、KB terms、folder/deleted 排除、fields/operator/type/size/sort/
  highlight）；成功响应去重/limit/relevance/highlight/title/fileId/kbId/updatedAt；
  空 query / 空 KB 不联网与空响应；401/403/404/413/429/5xx/400/too_many_clauses/
  未知状态与非法 JSON/缺 `_id` 的错误码和脱敏；请求超时、预取消与在途取消；
  provider 工厂与 service 端到端（env 与显式 FTSConfig）；真实 PG hydration
  （scope/可见性/KB link/agentShare 过滤、高亮 snippet）。
- 缺口：不部署/连接真实 Elasticsearch 集群，不实现索引迁移/重建回填 CLI、后台
  扫描 worker、Rust worker 改动、S3/对象存储或 edge/cmd 装配；响应 `_source` 仅在
  无 PG hydration（`db == nil`）时作为字段回退，有 PG 时以 PG 数据为准；不接入
  基线 OTel 指标/tracing 观测 hook；未覆盖全量 ES 文档实体（仅 knowledge base
  documents）。

## 15. LOBE-762：可注入对象存储客户端与 multipart

新增 `object_storage.go` / `object_storage_memory.go` / `object_storage_test.go`，实现
`UploadService` 所需的对象存储控制面端口：

```go
type ObjectStorage interface {
    PutObject(ctx, key, body, storage.PutOptions) error
    DeleteObject(ctx, key) error
    HeadObject(ctx, key) (storage.ObjectInfo, error)
    CreateMultipartUpload(ctx, key, storage.CreateMultipartOptions) (string, error)
    UploadPart(ctx, key, uploadID, partNumber, body, storage.UploadPartOptions) (storage.MultipartPart, error)
    ListMultipartParts(ctx, key, uploadID) ([]storage.MultipartPart, error)
    CompleteMultipartUpload(ctx, key, uploadID, parts) error
    AbortMultipartUpload(ctx, key, uploadID) error
    PresignPutObject(ctx, key, storage.PresignPutOptions) (*storage.PresignedRequest, error)
    PresignUploadPart(ctx, key, uploadID, partNumber, storage.PresignUploadPartOptions) (*storage.PresignedRequest, error)
}
```

- `S3ObjectStorage` 复用 `internal/platform/storage` 的 S3 HTTP 客户端与 SigV4 presigner；
  每次操作按 `ObjectStorageCredentialsResolver` 解析凭据（env 的 `S3_ACCESS_KEY_ID` /
  `S3_SECRET_ACCESS_KEY` / `S3_SESSION_TOKEN`，或 `KeyVaultsObjectStorageCredentials`），
  支持 `Clock` / `HTTPClient` 注入，不接真实网络测试外部服务；
- `internal/platform/storage` 新增 `CreateMultipartUpload` / `UploadPart` /
  `ListMultipartParts`（R2 安全分页终止）/ `CompleteMultipartUpload` / `AbortMultipartUpload` /
  `PresignUploadPart`，并新增 `ErrObjectNotFound` / `ErrMultipartUploadNotFound` /
  `ErrOperationFailed` 与不回显 provider 细节的 `OperationError`；`Client` 现在把
  `SessionToken` 传入静态凭据 provider；
- `InMemoryObjectStorage` 为并发安全 fake（对象、multipart、分片校验、确定性 presign URL），
  供 API/服务测试使用；
- 测试：`object_storage_test.go` 使用 httptest fake S3 验证 Put/Head/Delete、multipart 全生命周期
  与分页 ListParts、预签名无网络且使用注入 clock、404 分类、500 脱敏、缺凭据/禁用错误、取消/超时、
  env 与 KeyVaults 凭据（含 session token），以及 fake 内存实现；
- 缺口：不部署真实 S3 集群、不做 edge HTTP multipart 流式路由、病毒扫描或对象生命周期后台任务。
  LOBE-791 已补充一次性清理函数 `SweepExpiredUploads`（见 §18）；LOBE-799 进一步提供可调用
  worker/tick `UploadCleanupRunner`（见 §19），周期调度仍留给装配层。

## 16. LOBE-777 knowledge 入库管线 C：上传 Complete → Document → chunks

新增 `knowledge_ingest.go` 与 `document_parse_worker.go`，在既有 L3-21 Chunk 适配器
（`ChunkFileStore` / `AsyncTaskStore` / `ContentChunkWorker` / `NewChunkService`）之上
把上传落地文件接到 file-backed Document 与 parse-to-chunks 执行，并复用真实
`ChunkStore` 持久化 `chunks` 与 `document_chunks`。

### 16.1 导出 API

```go
type FileContentReader interface {
    ReadFileContent(ctx context.Context, file *store.FileRecord) ([]byte, error)
}
type FileContentReaderFunc func(context.Context, *store.FileRecord) ([]byte, error)

type DocumentContentParser interface {
    ParseFileContent(ctx context.Context, filename string, content []byte) (core.ParsedFileDocument, error)
}
type DocumentContentParserFunc func(context.Context, string, []byte) (core.ParsedFileDocument, error)

// workerclient.ParseDocument -> DocumentContentParser
func NewDocumentParseWorker(client *workerclient.Client) *DocumentParseWorker
func (w *DocumentParseWorker) ParseFileContent(ctx context.Context, filename string, content []byte) (core.ParsedFileDocument, error)

type KnowledgeIngestOption func(*knowledgeIngestConfig)
func WithIngestChunkWorker(app.ContentChunkWorker) KnowledgeIngestOption
func WithIngestWorkerClient(*workerclient.Client) KnowledgeIngestOption
func WithIngestDocumentParser(DocumentContentParser) KnowledgeIngestOption
func WithIngestFileContentReader(FileContentReader) KnowledgeIngestOption
func WithIngestChunkingRules(string) KnowledgeIngestOption
func WithIngestClock(func() time.Time) KnowledgeIngestOption

func NewKnowledgeIngestService(db *sql.DB, opts ...KnowledgeIngestOption) *KnowledgeIngestService
func (s *KnowledgeIngestService) IngestUploadedFile(
    ctx context.Context, actor app.Actor, fileID string, opts IngestFileOptions,
) (*IngestResult, error)
func (s *KnowledgeIngestService) RetryParseFileToChunks(
    ctx context.Context, actor app.Actor, fileID string,
) (*IngestResult, error)
```

`IngestResult` 含 `Document *store.DocumentRecord`、`TaskID *string`、`TaskStatus
app.AsyncTaskStatus` 与 `Skipped bool`。所有 store 均按每次调用的 `actor` 构造，服务本身
不可变、可并发使用；`WithIngestChunkWorker` / `WithIngestWorkerClient` 均未配置时只创建
file-backed Document，不建任务（真实 worker 装配属于后续 cmd/edge 范围）。

### 16.2 基线映射与执行顺序

| 本包实现 | 基线位置 | 语义 |
| --- | --- | --- |
| `KnowledgeIngestService.ensureDocument` → `DocumentStore.FindOrCreateByFileID` | `apps/server/src/services/document/index.ts:976-1057` `parseFile` | 先按 `file_id` 查已解析文档；未命中时在同一事务内 `pg_advisory_xact_lock(hashtext('parseFile:' \|\| fileId)::bigint)` 后复查并插入；`file_type='custom/document'`、`source=file.url`、`source_type='file'`、`title/filename` 取 metadata title 或去扩展名文件名（fallback `Untitled`）、`parent_id=file.parentId`、metadata 剥离 `agentShare`；返回 `(document, created, err)` 并同事务写 FTS outbox |
| `IngestUploadedFile` | `apps/server/src/services/chunk/index.ts:88-144` `asyncParseFileToChunks`；`apps/server/src/routers/async/file.ts:274-540` `parseFileToChunks` | 仅对 `core.ChunkingLoaderType(file.Name) != ""` 的格式建 Document/任务；通过 `app.ChunkService.AsyncParseFileToChunks(ctx, fileID, !Retry)` 建 `chunk` 任务（初始 `processing`，超大 `FileTooLargeToParse` / `error`）、写 `files.chunk_task_id`、触发解析 |
| `ingestParseTrigger.TriggerParseFileToChunks` | 同上 `file.ts:274-540` | 再置 task `processing` → 读文件字节 → 可选 `ParseDocument` 更新 Document 内容/pages/metadata/字符统计 → `ContentChunk.ChunkContent`（经 `ContentChunkWorker`/`ChunkDocument`）→ 空 chunks 记 `NoChunkError` → `ChunkStore.ReplaceByDocumentID` 原子替换 `chunks` + `document_chunks` → task `success` |
| `DocumentParseWorker.ParseFileContent` | `apps/server/src/services/document/index.ts:976-1057` + `fileParse` worker | 调 `workerclient.Client.ParseDocument`（只发 filename/content），非空 block 以空行拼接、`core.CapParsedFileDocument` 截断，metadata 写 `format/blockCount/charCount/byteCount`，统计 `total_char_count/total_line_count` |
| `ChunkContent` 结果转换（`buildDocumentChunkInputs`） | `apps/server/src/routers/async/file.ts:430-487` + `ChunkModel.bulkCreate` | `NewChunkItem{ID, Index, Type:'DocumentChunk', Text, Metadata}` → `store.DocumentChunkInput`：`chunks.id`（空 ID 由 store 生成 UUID）、`text`（UTF-8 清洗）、`metadata`、`index`、`type`；`page_index` 按 `metadata.location.page/slide/index` 映射（可空）；`ChunkStore.ReplaceByDocumentID` 同事务写 `chunks` 与 `document_chunks` |

状态语义沿用基线字段：`documents` 表没有 parse 状态列；解析状态由
`files.chunk_task_id` → `async_tasks.status`（初始 `processing`，成功 `success`，失败
`error`）+ `async_tasks.error`（`{name, body:{detail}}`）表达。`CompleteUpload` 执行期间
任务保持 `processing`，失败态在 `async_tasks.error` 可见（`ServerError` / `FileTooLargeToParse`
/ `NoChunkError` / `TaskTriggerError` 等）。

### 16.3 失败、重试、取消与幂等

- **幂等 Document**：`DocumentStore.FindOrCreateByFileID` 使用 advisory 事务锁 + 事务内
  复查；重复 Complete/重试返回同一 Document，不会插入第二条。
- **幂等 chunks / 重跑**：`ChunkStore.ReplaceByDocumentID` 在单事务内删除该文档旧 chunks
  并插入新 chunks + `document_chunks` 链接；`RetryParseFileToChunks` 新建 task 并替换，
  不产生重复 chunks。
- **重复 Complete**：默认 `Retry=false` 触发 `skipExist=true`，已有 `files.chunk_task_id`
  时跳过新任务；文档查找返回既有行。`FileUploadStore.Complete` 重放对 settle 后由 ingest
  写入的 `chunk_task_id`/`embedding_task_id` 在请求未显式提供时不视为冲突。
- **worker / parser 失败**：worker 错误映射为 `AsyncTaskError`（`ServerError` /
  `FileTooLargeToParse` / `Timeout` / `TaskCancelled`）写入 task 并返回 `nil`（保留异步
  procedure 已接受的语义，不静默吞错）；不写 chunks。非共享限制的 `ParseDocument` 失败按
  基线继续 chunking，同时把错误写入 `async_tasks.metadata.documentParseError`。
- **取消/超时**：预取消 context 在写库前返回原始 `ctx.Err()`；执行中取消不会写入 chunks
  （已开始的替换事务回滚），用 detached 超时上下文把 task 记为 `TaskCancelled` /
  `Timeout`，并向调用方传播原始 context error。
- **失败回滚**：chunk 落库失败时 `ReplaceByDocumentID` 回滚；task 记 `ServerError`。

### 16.4 真实 PG + fake worker 测试与范围外

`api/upload_ingest_pg_test.go`（`lobe_native_knowledge_api_*` 临时库，Goose 全量迁移，
结束 DROP 并校验无残留）使用 loopback fake `WorkerService` gRPC server + 真实
`workerclient.Client` / `ContentChunkWorker` / `DocumentParseWorker` 走完整 HTTP
`CompleteUpload`：

- 成功：Complete → Document 创建/内容更新 → worker 返回 chunks → `chunks` +
  `document_chunks` 落库、task `success`、`files.chunk_task_id` 指向任务；worker 执行中
  观测到 task `processing` 与 Document 已创建；重复 Complete 不新增 document/chunks/task；
  `RetryParseFileToChunks` 替换 chunks 不重复。
- 失败：worker gRPC 错误落 task `error` + `ServerError`，`chunks`/`document_chunks` 为 0；
  空 chunks 落 `NoChunkError`；不可解析扩展名（`.bin`）不建 Document/task。
- 取消：worker 阻塞时取消 Complete，返回 `Canceled`，task 落 `TaskCancelled`，无 chunks；
  预取消直接 ingest 返回 `context.Canceled` 且不新增任务。

范围外（不作为缺口）：真实 Rust worker 进程/外网、真正 S3 字节读取（`FileContentReader`
端口留待装配注入）、embedding 生成与自动 embedding 触发（已由 §17 LOBE-784 补齐自动
embedding；真实外部 provider 仍为范围外）、检索/向量索引、后台 River 调度与重试队列、
文档评论/分享已由 LOBE-769 交付；knowledge 域服务已由 `internal/edge/assembly/runtime.go` 挂载。

## 17. LOBE-784 knowledge 向量入库 D：chunks 自动 embedding 与 embedding 落库

在 §16 的 parse-to-chunks 成功后补齐向量写入：注入可替换的
`app.SearchEmbeddingGenerator` 时，自动创建 `embedding` async task、解析模型/provider、
按基线批量生成 embeddings，并把通过维度校验的向量经既有 `store.EmbeddingStore`（新增
`BulkUpsert`）写入 `embeddings`。未注入 generator 或显式关闭时保持 §16 行为。

### 17.1 导出 API 与配置

```go
func WithIngestEmbeddingGenerator(app.SearchEmbeddingGenerator) KnowledgeIngestOption
func WithIngestAutoEmbedding(enabled bool) KnowledgeIngestOption
func WithIngestEmbeddingWriter(app.ChunkEmbeddingWriter) KnowledgeIngestOption
func WithIngestEmbeddingBatchSize(size int) KnowledgeIngestOption
func WithIngestEmbeddingConcurrency(concurrency int) KnowledgeIngestOption
func WithIngestUserSettingsReader(app.UserSettingsReader) KnowledgeIngestOption
func WithIngestDeploymentFilesConfigReader(app.DeploymentFilesConfigReader) KnowledgeIngestOption

func (s *KnowledgeIngestService) EmbedFileChunks(
    ctx context.Context, actor app.Actor, fileID string,
) (*string, error)
```

`IngestResult` 新增 `EmbeddingTaskID *string` 与 `EmbeddingTaskStatus app.AsyncTaskStatus`。
`app.SearchEmbeddingGenerator` 的 `EmbeddingParams` 新增 `Inputs []string`（批量输入；非空时
优先于单文本 `Input`），`OpenAICompatibleEmbeddingProvider` 在 `Inputs` 非空时发送 JSON 数组
`input`，搜索路径的 `Input` 语义不变。`app.AsyncTaskUpdateParams` 新增 `Duration *int`，
`wiring.AsyncTaskStore.Update` 写入 `async_tasks.duration`。

配置语义：

- `WithIngestEmbeddingGenerator(gen)` 注入 generator；未显式设置开关时等同于开启自动
  embedding。
- `WithIngestAutoEmbedding(false)` 显式关闭；关闭时 ingest 不创建 embedding task / 不调用
  generator，`EmbedFileChunks` 与直接 trigger 返回 `ErrIngestEmbeddingTriggerUnavailable`，
  保持 §16 现状。
- 未注入 generator 且未显式开启时同样保持现状（关闭）。
- `WithIngestAutoEmbedding(true)` 但未注入 generator 时，embedding task 落
  `TaskTriggerError`（`ingest embedding generator is required`），不静默成功。
- 默认 batch size 50、concurrency 10、dimensions 1024、trigger `file_embedding`（对应基线
  `EMBEDDING_BATCH_SIZE` / `EMBEDDING_CONCURRENCY` 默认与 `RequestTrigger.FileEmbedding`）。

### 17.2 基线映射

| 本包实现 | 基线位置 | 语义 / 差异 |
| --- | --- | --- |
| `ingestParseTrigger.TriggerParseFileToChunks` 成功分支 | `apps/server/src/routers/async/file.ts:473-489` `parseFileToChunks` | chunks + `document_chunks` 落库、chunk task 置 `success` 后，若 `CHUNKS_AUTO_EMBEDDING` 开启则经 `ChunkService.AsyncEmbeddingFileChunks` 创建 `embedding` task、写 `files.embedding_task_id` 并执行；本实现以 `WithIngestAutoEmbedding` 配置替代 env 开关 |
| `app.ChunkEmbeddingService.EmbedChunks` | `apps/server/src/routers/async/file.ts:160-245` `embeddingChunks` | 按 batch size 分批、concurrency 有界并发；每批把 chunk 文本数组交给 generator；任一 batch 失败即停止后续/取消 in-flight 并让 task 失败；`stopped` 语义以 derived context + 首错记录实现 |
| `wiring/knowledge_ingest_embedding.go` 向量校验 | 基线依赖 provider/model 返回与 `vector(1024)` 落库 | 写库前显式校验：返回向量数 == 批大小、每维 1024、全有限；违规返回 typed error（`EmbeddingCountMismatchError` / `EmbeddingDimensionMismatchError` / `EmbeddingInvalidValueError`），该批不写 |
| `embeddingStoreWriter` → `EmbeddingStore.BulkUpsert` | `packages/database/src/models/embedding.ts:31-44` `bulkCreate`（`ON CONFLICT (chunk_id) DO NOTHING`） | 基线重复运行不重复插入但不更新既有行；本实现新增 `BulkUpsert`（`DO UPDATE SET embeddings, model`，带 scope 条件），满足「重复运行不重复插入、内容/模型变更时更新」，`BulkCreate` 原语义不变 |
| `ingestParseTrigger.embeddingChunkTexts` → `ChunkStore.GetChunksTextByDocumentID`（回退 `GetChunksTextByFileID`） | `packages/database/src/models/chunk.ts:127-138` `getChunksTextByFileId` | ingest 写 `document_chunks` 而非 `file_chunks`，故新增文档版文本读取（排序、空文本过滤、Table `text_as_html` 拼接一致），文档无 chunks 时回退文件关联 |
| `app.ResolveFileEmbeddingModel` + `UserSettingsStore` / `EnvDeploymentFilesConfigReader` | `apps/server/src/services/knowledgeBase/fileEmbeddingModel.ts`、`DEFAULT_FILES_CONFIG`、`user_settings.system_agent.fileEmbedding` | personal 完整 pick 优先；workspace/缺 pick 走部署 `embedding_model`；缺失回退 `text-embedding-3-small/openai`；与 LOBE-740 共用同一解析逻辑 |
| `TriggerEmbeddingChunks` 状态机 | `file.ts:160-270` + `AsyncTaskModel` | `pending → processing → success/error`；成功写 `duration` 与任务 metadata（model/provider/dimensions/chunkCount/batchCount/batchSize/concurrency/trigger）；失败写 `{name,body:{detail}}`（provider/校验/DB 为 `EmbeddingError`/`ServerError`，取消/超时为 `TaskCancelled`/`Timeout`） |
| `KnowledgeIngestService.EmbedFileChunks` | `ChunkService.asyncEmbeddingFileChunks` + `file.embeddingChunks` 手动重试 | 不重新分块即可重跑/重试 embedding；重复运行 upsert 不重复插入；结果返回 embedding task id，失败态在 task 上可见 |

### 17.3 幂等、失败、回滚与取消

- **幂等**：同一 chunk 重复 embedding 走 `BulkUpsert`，行数不变、保留原 `embeddings.id` 与
  `client_id`，只更新 `embeddings`/`model`；重跑生成新的 embedding async task，不重复插入。
- **内容变更**：同 chunk id 的文本/模型变化经 upsert 原地更新；真实 re-chunk 经
  `ChunkStore.ReplaceByDocumentID` 删除旧 chunks，FK `ON DELETE CASCADE` 清理旧 embeddings，
  再为新 chunks 写入新向量，不遗留陈旧行。
- **维度/批失败**：每批先完成全部向量校验，任一向量的数量/维度/有限值不符则该批不写；
  `BulkUpsert` 单事务写一批，后续语句失败会回滚本批。批失败后 task 置
  `EmbeddingError`（读输入 DB 失败为 `ServerError`），不写失败批的数据，已成功的有效批次
  保留；`EmbedFileChunks` 重试可补齐缺失批且不产生重复。
- **取消/超时**：batch 失败或调用方取消通过 derived context 取消 in-flight provider；
  调用方 `ctx` 取消/超时用 detached 超时上下文把 task 记为 `TaskCancelled`/`Timeout` 并
  传播原始 `ctx.Err()`；取消后不再写 embedding。chunk task 保持 `success`（分块已完成），
  与基线「chunk 成功、embedding 失败」的状态分离一致。
- **配置关闭**：`WithIngestAutoEmbedding(false)` 或未注入 generator 时不建 embedding
  task、不写 `embeddings`、不调用 provider；显式 `EmbedFileChunks`/trigger 返回
  `ErrIngestEmbeddingTriggerUnavailable`。

### 17.4 测试与范围外

真实 PG + fake embedding（无外网）测试位于
`wiring/knowledge_ingest_embedding_integration_test.go`（`lobe_native_knowledge_wiring_*`
临时库，测试结束 DROP 并校验前缀无残留，不触碰 `lobechat_test_hl`，`-p 1`）：

- `TestKnowledgeIngestAutoEmbeddingPersistsAndIsIdempotentWithRealPG`：ingest 后 chunks +
  embeddings 落库（向量/模型/1024 维/user/workspace）、batch 内容与参数、chunk/embedding
  task 状态与 `files.embedding_task_id`、成功 duration/metadata；重跑 `EmbedFileChunks`
  行 id 不变无重复；同 chunk 文本变更原地更新；re-chunk 替换旧 chunk/embeddings 且新向量
  对应新内容。
- `TestKnowledgeIngestEmbeddingModelResolutionWithRealPG`：personal
  `user_settings.system_agent.fileEmbedding` 覆盖部署默认；workspace 忽略个人设置使用部署
  `embedding_model`；缺配置回退 `text-embedding-3-small/openai`；workspace embedding 隔离。
- `TestKnowledgeIngestAutoEmbeddingDisabledPreservesBehavior`：`WithIngestAutoEmbedding(false)`
  不建 embedding task/不写库/不调用 generator，`EmbedFileChunks` 返回 unavailable；未注入
  generator 保持旧行为；显式开启但缺 generator 落明确 task error。
- `TestKnowledgeIngestEmbeddingDimensionMismatchAndRetryWithRealPG`：返回 1023 维向量时
  task 落 `EmbeddingError`（`dimension 1023, want 1024`），零 embedding 写入，chunks 保留；
  修正后重试补齐。
- `TestKnowledgeIngestEmbeddingBatchFailureAndRetryWithRealPG`：3 chunks / batch 2，第二批
  provider 失败时只保留第一批有效向量、失败批零写入、task 落 `EmbeddingError`；重试后 3 行
  无重复。
- `TestKnowledgeIngestEmbeddingCancellationPropagatesWithRealPG` /
  `TestKnowledgeIngestEmbeddingTimeoutPropagatesWithRealPG`：provider 阻塞时取消/超时返回
  原始 `context.Canceled`/`DeadlineExceeded`，chunk task `success`、embedding task
  `TaskCancelled`/`TaskTimeout`，零 embedding 写入。
- 其他：`app/chunk_embedding_test.go`（分批/参数/校验/并发上界/失败停止/取消/缺端口）；
  `store/embedding_store_test.go`（`BulkUpsert` 幂等/更新/scope/回滚）；
  `store/chunk_store_test.go`（`GetChunksTextByDocumentID`）；`wiring/embedding_provider_test.go`
  （批量 `input` 数组）。

范围外 / 缺口（不作为本任务缺口）：真实外部 embedding provider 与凭据/网络调用（测试使用
fake generator；OpenAI-compatible adapter 仅补充批量协议支持）、向量 ANN 索引重建/混合检索
调优、后台 River embedding 调度与重试队列（当前在 ingest 内同步执行）、embedding quota
中间件（`checkEmbeddingUsage`）、用户记忆/Expertise 自动抽取、edge/cmd 装配；`file_chunks`
仍不由 ingest 写入（embedding 源为 `document_chunks`，缺失时回退 `file_chunks`）；取消的
in-flight DB 写入依赖 PostgreSQL 事务回滚，未额外实现 30s in-flight grace 等待。

## 18. LOBE-791：对象写入/删除闭环与过期上传清理

新增 `upload_object_store.go` / `upload_object_store_test.go`，把对象存储端口接到
`CompleteUpload`、`FileService` 硬删与过期上传清理：

```go
func StoredObjectKey(storedURL string) (string, bool)
func (s *S3ObjectStorage) ResolveObjectKey(storedURL string) (string, bool)

type FileObjectDeleter struct{ ... }
func NewFileObjectDeleter(objectStorage ObjectStorage) *FileObjectDeleter
func (d *FileObjectDeleter) DeleteFileObject(ctx context.Context, storedURL string) error

func WriteUploadObject(ctx, objectStorage, pathname, content []byte, contentType string) error
func DeleteUploadObject(ctx, objectStorage, pathname, multipartUploadID string) error

type UploadSweepOptions struct {
    BatchSize         int
    Clock             func() time.Time
    SessionTTL        time.Duration
    CleanupLease      time.Duration
    TerminalRetention time.Duration
}
func WithUploadSweepClock(clock func() time.Time) UploadSweepOption
type UploadSweepResult struct { Claimed, Expired, Failed int; Deleted int64 }
func SweepExpiredUploads(ctx, db, actor app.Actor, objectStorage ObjectStorage, opts ...UploadSweepOption) (UploadSweepResult, error)
```

- `StoredObjectKey` / `S3ObjectStorage.ResolveObjectKey`：把 `files.url` 归一为对象 key；跳过
  空值、`internal://`、`/f/{id}` 代理 URL 与不属于当前 bucket/endpoint 的外部 URL，避免硬删
  误删外部站点路径。
- `FileObjectDeleter` 实现 `store.FileObjectDeleter`，供 `FileWriteStore.HardDeleteFile(s)` 在
  事务提交前调用；`ErrObjectStorageDisabled` 与已缺失对象按幂等 no-op 处理（无托管对象存储时
  退化为 DB-only 删除），凭据缺失/网络失败原样返回由 API 映射为明确错误。
- `WriteUploadObject` 通过 `ObjectStorage.PutObject` 写入 `CompleteUploadRequest.content`，
  `DeleteUploadObject` 复用 `AbortUpload` / `SweepExpiredUploads` 的 multipart abort + object
  delete 逻辑（缺失 multipart/object 幂等忽略）。
- `SweepExpiredUploads` 镜像基线 `sweepFileUploads`：按 actor scope `ClaimExpired` → 删除
  multipart/object → `MarkExpired` → `DeleteTerminal`；单个清理失败保留 `cleaning` 并计入
  `Failed`，lease 过期后下次 sweep 重试；无对象存储时 fail closed（`ErrObjectStorageDisabled`）。
- 测试：`upload_object_store_test.go` 覆盖 URL→key 解析（path-style / virtual-host / 外部 URL /
  proxy / internal）、`FileObjectDeleter`（跳过/幂等/失败/禁用）、真实 PG + in-memory 的
  `SweepExpiredUploads`（过期单对象/multipart、非过期保留、stale cleaning、terminal 清理、失败
  cleaning 重试、取消/无存储），以及真实 PG + httptest fake S3 的 DELETE 请求验证。


## 19. LOBE-799：删除级联对象清理与过期上传 cleanup runner

```go
func NewDocumentDeleterWithObjectDeleter(db *sql.DB, actor app.Actor, callerAgentVisibility store.CallerAgentVisibility, objectDeleter store.FileObjectDeleter) *DocumentDeleter
func WithDocumentObjectStorage(objectStorage ObjectStorage) DocumentWriteContextOption
func WithDocumentObjectDeleter(deleter store.FileObjectDeleter) DocumentWriteContextOption

type UploadCleanupRunnerOption func(*UploadCleanupRunner)
func WithUploadCleanupClock(clock func() time.Time) UploadCleanupRunnerOption
func WithUploadCleanupBatchSize(batchSize int) UploadCleanupRunnerOption
func WithUploadCleanupSessionTTL(ttl time.Duration) UploadCleanupRunnerOption
func WithUploadCleanupLease(lease time.Duration) UploadCleanupRunnerOption
func WithUploadCleanupTerminalRetention(retention time.Duration) UploadCleanupRunnerOption
func WithUploadCleanupMaxScopes(maxScopes int) UploadCleanupRunnerOption
func WithUploadCleanupLogger(logger *slog.Logger) UploadCleanupRunnerOption
func WithUploadCleanupFailureHandler(handler func(upload *store.FileUploadRecord, err error)) UploadCleanupRunnerOption
func NewUploadCleanupRunner(db *sql.DB, objectStorage ObjectStorage, options ...UploadCleanupRunnerOption) *UploadCleanupRunner
func (r *UploadCleanupRunner) Tick(ctx context.Context) (UploadCleanupTickResult, error)
func (r *UploadCleanupRunner) RunOnce(ctx context.Context) (UploadCleanupTickResult, error)

type UploadCleanupTickResult struct { Scopes int; UploadSweepResult }
func WithUploadSweepBatchSize(batchSize int) UploadSweepOption
func WithUploadSweepSessionTTL(ttl time.Duration) UploadSweepOption
func WithUploadSweepCleanupLease(lease time.Duration) UploadSweepOption
func WithUploadSweepTerminalRetention(retention time.Duration) UploadSweepOption
func WithUploadSweepFailureHandler(handler func(upload *store.FileUploadRecord, err error)) UploadSweepOption
```

- `DocumentDeleter` 现在复用 `store.DocumentStore.DeleteSubtree` 的 files/object 级联；`KnowledgeBaseHandler`
  通过 `WithKnowledgeBaseObjectStorage` 把同一 `wiring.ObjectStorage` 注入 `DocumentDeleter`
  （`WithDocumentObjectStorage`）与 `KnowledgeBaseStoreOptions.DeleteOptions.ObjectDeleter`。
  `FileObjectDeleter` 保持 LOBE-791 的 URL→key/跳过/缺失幂等语义；store 在事务提交前调用，失败回滚并返回
  `*store.ObjectCleanupError`。
- `UploadCleanupRunner` 镜像基线全局 `sweepFileUploads` 的跨用户视角，但保留本仓库每 actor scope 的
  store 隔离：`store.ListFileUploadCleanupScopes` 发现存在 `active expired` / `cleaning stale` /
  `terminal past retention` 的 distinct `(user_id, workspace_id)`，同一 tick 共享一次注入时钟调用
  `SweepExpiredUploads`；`Failed` 行保留 `cleaning` 并在 `CleanupLease` 后由下次 tick 重试，failure
  handler/logger 可见失败，绝不静默丢对象；无对象存储 fail closed（`ErrObjectStorageDisabled`），nil DB
  `ErrNilDB`，取消传播 `context.Canceled`。
- 仍不做：真实外部 S3、周期调度守护进程/River 注册、病毒扫描、对象存储 GC；不新增 proto/RPC。
- 测试：`upload_cleanup_runner_test.go`（真实 PG 临时库 `lobe_native_knowledge_wiring_*` + in-memory
  object storage）：多 scope（alice personal/ws_1、bob personal）过期 single/multipart/stale cleaning/
  terminal retention 清理、非过期保留、重复 tick 幂等；对象删除失败保留 cleaning、failure handler 捕获、
  lease 前不重领、lease 后恢复清理；nil storage/nil DB/canceled context。Document/KB 删除级联对象测试见
  `../store/README.md` §17 与 `../api/README.md` §19。

## 20. LOBE-816：Document 解析 / 编辑锁 / 资源动作判定适配

### 20.1 新增文件与端口

| 文件 | 基线位置 | 职责 |
| --- | --- | --- |
| `document_parse_service.go` | `apps/server/src/services/document/index.ts` `parseDocument` / `parseFile` | `DocumentParseService`：`ParseDocument`（每次新建 custom/document，strip `<page>` + cap，metadata/title/counts，写 FTS outbox）与 `ParseFileContent`（`FindByFileID` 缓存命中直接返回，否则读字节/解析/`FindOrCreateByFileID` advisory-lock 幂等）；`FileContentReader` / `DocumentContentParser` 端口；默认 `NewDefaultDocumentParseService(db)` 组装 S3_* 读取器与 `DocumentParseWorker`（LOBE_WORKER_*）；`NewS3FileContentReaderFromEnv` 解析 `files.url` 为对象 key 并限流 64MiB |
| `edit_lock_store.go` + `internal/platform/redis/editlock/store.go` | `apps/server/src/services/editLock/index.ts` | `app.DocumentEditLockStore` 端口与 Redis adapter：key `editlock:<type>:<id>` 走 AgentRuntime Redis 客户端；30s TTL；SET NX 抢占、同 userId takeover/heartbeat、异用户返回 lockedByOther；release Lua compare-and-delete（绑定 userId+ownerId，兼容 legacy 裸 userId）；disabled/错误由 handler fail-open |
| `document_resource_access.go` | `services/resourcePermission/index.ts` `getResourceMeta` + `canPerformResourceAction` | `DocumentResourceAccess.CheckDocumentAction`：加载 document meta（live，无 scope）、active membership/RBAC codes、general access、collaborator grant，调用 identity.PermissionEvaluator（含 primary owner transfer 语义）；返回 Exists/Allowed |
| `resource_permission_writer_read.go` | `ResourcePermissionModel.getAccessLevel` | `ResourcePermissionWriter.GetAccessLevel(ctx, workspaceID, resourceType, resourceID)` 读取 workspace-wide (`user_id IS NULL`) general access 行，缺失返回 `(nil, nil)` |

### 20.2 语义与错误

- Parse 错误在 API 层统一映射：缺失 file/对象 → `InvalidArgument "File not found"`；空字节 →
  `InvalidArgument "File content is empty"`；超过 64MiB/INPUT_TOO_LARGE/budget → `ResourceExhausted`；
  worker `Unavailable`/closed → `Unavailable "file parse service unavailable"`；InvalidArgument →
  `"invalid file parse input"`；Unimplemented/Canceled/Deadline 保留；未知内部错误固定 `Internal`。
- 锁 handler 仅对 workspace + 非 private 文档取 lease；personal/private/缺失文档报告 unlocked。
  `GetDocumentLock` 的 `lockedByOther` 与基线一致（有 ownerId 比 ownerId，legacy 比 userId）。
  Redis 错误不阻断编辑（fail-open），release 始终 no-op 失败。
- `DocumentResourceAccess` 在 workspace 下用 `workspaces.primary_owner_id` 填充
  `Membership.IsPrimaryOwner`，使 `ActionTransfer` 的 creator / primary owner 规则与基线一致；
  `ActionChangeVisibility` 保持 creator-only。
- 默认 handler 注入 `NewDefaultDocumentParseService` 与 `NewEditLockStoreFromEnv`（未配置
  `REDIS_URL`/`LOBE_WORKER_ADDR` 时分别 fail-open 解锁 / 解析返回 `FailedPrecondition` 或
  `Unavailable`，不阻塞其他能力）；测试可通过 `WithKnowledgeBaseDocumentParseService`、
  `WithKnowledgeBaseEditLockStore`、`WithKnowledgeBaseDocumentResourceAccess` 注入 fake/服务。

### 20.3 测试与缺口

- 真实 PG + API：`api/document_parse_lock_pg_test.go`（fake gRPC ParseDocument worker + 内存锁 store）、
  `api/document_visibility_pg_test.go`、`api/document_transfer_pg_test.go`；
  真实 Redis adapter：`platform/redis/editlock/store_test.go`（redistest 隔离前缀）。
- 缺口：真实外部解析/对象存储集群不接入（默认 adapter 从 env 构造）；不实现 `copyDocumentToWorkspace`、
  file publish/setFileVisibility、存储配额、资源事件、协同 room/WebSocket、`lock.changed` 广播；
  默认 handler 的 Redis Manager 未接 edge/cmd 生命周期统一关闭（进程退出释放）。

