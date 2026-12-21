# knowledge/store — Document / KnowledgeBase / File / DocumentHistory / AsyncTask / Chunk / Embedding 存储模型（L3-8 / L3-10 / L3-12 / L3-13 /store E / L3-15 / L3-18 /store H / L3-24 / L3-30）

本目录是 `knowledge` 限界上下文的存储层，包含十部分：

- **L3-8（store A）**：从真实 PostgreSQL `public.documents` / `public.files` 读取调用者作用域内的
  文档，并实现基线 `DocumentModel.isAncestorOf` / `isFileOnParentChain` 的递归 CTE。
- **L3-10（store B）**：从 `public.knowledge_bases` / `public.knowledge_base_files` / `public.files` /
  `public.documents` 读取 KnowledgeBase 读模型，对齐基线 `KnowledgeBaseModel` 的 `findById` / `query` /
  `countFileUsage` / `hasForeignLinkedRows` / `findExclusiveFileIds`。
- **L3-12（store C）**：在 `DocumentStore` 上补充 Document 写入（`findOrCreateFolder` / `create` /
  `update` / `syncFromFile` / `delete` / `deleteAll`）与补充查找（`findBySlug` / `findBySource` /
  `findByFileId`），对齐基线 `DocumentModel` 的 ordinary 访问作用域语义。
- **L3-13（store D）**：在 `KnowledgeBaseStore` 上补充 KnowledgeBase 写入与文件关联
  （`create` / `update` / `delete` / `deleteAll` / `addFilesToKnowledgeBase` /
  `removeFilesFromKnowledgeBase`），对齐基线 `KnowledgeBaseModel` 的 ownership/readScope、
  字段剥离、硬删除与 link 合并语义。
- **store E**：`FileStore` 只读模型（`FindByID` / `FindByIDs`）与 `FileStoreAttachmentLookup`
  （实现 `core.AttachmentFileLookup` 的 ordinary 作用域适配器），对齐基线 `FileModel.findById` /
  `findByIds`。
- **L3-15（store F）**：`DocumentHistoryStore` 读写 `public.document_histories`，覆盖基线
  `DocumentHistoryService` 的创建 / 合并（llm\_call 与 autosave 窗口）/ 列表分页 / 读取 / 比较读取 /
  裁剪，以及与 `DocumentHistoryModel.findLatestByDocumentId` 对应的 latest 读取。
- **L3-18（store G）**：`AsyncTaskStore` 读写 `public.async_tasks`（create /findById/update 的真实
  持久化原语），并在现有 `FileStore` 上补充 `UpdateTaskIDs` 以写入 `files.chunk_task_id` /
  `embedding_task_id`，对齐基线 `AsyncTaskModel` 与 `FileModel.update` 的 scope / 字段语义。
- **L3-22（store H）**：在 `DocumentStore` 上补充 `QueryDocuments`（对齐基线 `DocumentModel.query` /
  `documentService.queryDocuments` 的过滤 / 排序 / 分页 /total）与 `FolderBreadcrumb`（对齐基线
  `documentRouter.getFolderBreadcrumb` 的 slug→id 解析与 root→current 面包屑链，递归 CTE 加 depth 512
  与环保护），只读、不改现有读取 / 写入 / `IsAncestorOf` 语义。
- **L3-24（store I）**：`ChunkStore` 与 `EmbeddingStore` 读写真实 PostgreSQL `public.chunks` /
  `public.file_chunks` / `public.document_chunks` / `public.unstructured_chunks` / `public.embeddings`，
  覆盖基线 `ChunkModel` 与 `EmbeddingModel` 的主要持久化能力（批量写、文件 / 文档 / 知识库关联查询、硬删与
  替换、孤儿清理、embedding vector 往返、scope 隔离与约束错误映射），并补齐真实 schema 中的
  `document_chunks` 关联。向量 ANN / 语义检索排序、embedding provider/model runtime 与后台任务触发不在
  本层。
- **L3-30（store J）**：`FileWriteStore` 写侧存储，覆盖基线 `FileModel` 的文件元数据
  `create` / `update` / `delete` / `deleteMany` / `query` 核心语义（scope / visibility / 软删除 /
  ordinary `agentShare` provenance / 约束错误映射 / 列表分页）；`DeleteFile` / `DeleteFiles` 提供
  `is_deleted=true` + `deleted_at` 软删，LOBE-754 补充 `HardDeleteFile` / `HardDeleteFiles` 对齐基线
  `FileModel.delete` / `deleteMany` 的物理删除、chunk / 镜像文档 / async task / `global_files` 级联与
  `knowledge_base_files` FK 级联。S3 字节流 / 上传解析 / 实际对象删除 / `fileShare` 不在本层。
- **LOBE-753 agentShare 访问作用域**：`DocumentStoreOptions.DocumentAccessScope` 支持 ordinary /
  agentShare（`shareId + topicId + visitorUserId`）文档 provenance，`FileStore.FindByID/FindByIDs/
  FindByFileID/FileStoreAttachmentLookup` 支持 `core.FileAccessScope` 的 agentShare 变体，
  `FileWriteStoreOptions.AccessScope` / `FileDeleteOptions.AccessScope` 支持写入 provenance 注入与
  作用域删除；`QueryFiles` 保持基线 ordinary 列表谓词。

全部基线事实来自只读基线 `/home/hardy/Workspace/LobeHub/lobehub`（`next`，LOBE-608 冻结
`5270b46b30a`），行号即该 commit。本层仍不做 move / 回收站恢复 / 转移 / 复制、
`setVisibility` / `publishToWorkspace` / `transferTo` / `copyToWorkspace`、成员权限、
文件上传 / 解析 / S3 签名 / `fileShare`、文档解析器、RAG 语义检索 / 向量 ANN、embedding provider、
API/ConnectRPC，也不在 store 里实现 app 层权限 / 父节点校验；L3-24 只交付 chunk/embedding 的真实持久化原语，
L3-30 + LOBE-754 交付 File 元数据的写入 / 软删 / 硬删 / 列表原语。LOBE-799 已补齐
`DeleteSubtree` 的 Document→files→对象级联、`Delete` / `DeleteAll` / `Purge` 的
`deleteWithFiles` 语义与过期上传 cleanup scope 发现（详见 §17），实际 S3 客户端与周期调度仍在 wiring/装配层。
核心规则仍在 `internal/domain/knowledge/core`；
`store` 仅在 `FileStoreAttachmentLookup` 适配 `core.AttachmentFileLookup` 与
`DocumentHistoryStore` 复用 `core.IsValidEditorData` 时 import core（比较 diff 复用
`core.CreateJSONPatch` / `core.ApplyJSONPatch`，不在 store 重写）。

## 1. 导出 API

```go
const MaxParentWalkDepth = 512 // 基线 MAX_DOCUMENT_PARENT_WALK_DEPTH

type CallerAgentVisibility string
const (
    CallerAgentVisibilityPrivate CallerAgentVisibility = "private"
    CallerAgentVisibilityPublic  CallerAgentVisibility = "public"
)

type DocumentStoreOptions struct {
    UserID                string
    WorkspaceID           *string // nil 或空白 = personal；非空按基线 trim
    CallerAgentVisibility CallerAgentVisibility
    IncludeTrashed        bool // 默认 false，仅回收站/内部测试
    DocumentAccessScope   core.DocumentAccessScope // 零值 = ordinary；agentShare 支持 provenance
}

type DocumentRecord struct {
    ID, KnowledgeBaseID, ParentID, FileID, FileType, UserID string
    WorkspaceID, Visibility, Title, Description, Filename   string
    Source, SourceType, ClientID, Slug, CreatedByAgentID    string
    Content                                                 *string // SQL NULL → nil；空串 → &""
    TotalCharCount, TotalLineCount                          int
    Metadata                                                map[string]any
    EditorData, Pages                                       any
    SoftDeleted                                             bool
    DeletedAt                                               *time.Time
    AccessedAt, CreatedAt, UpdatedAt                        time.Time
}

const (
    DocumentFolderFileType = "custom/folder"  // 基线 DOCUMENT_FOLDER_TYPE
    CustomDocumentFileType = "custom/document" // 基线 CUSTOM_DOCUMENT_FILE_TYPE
)

// 可选字段：区分“未提供”与“显式写值 / NULL”
type Optional[T any] struct { Set bool; Value T }
func SetOptional[T any](value T) Optional[T]
func ClearOptional[T any]() Optional[T]
func SetOptionalAny(value any) Optional[any]
func ClearOptionalAny() Optional[any]

type CreateDocumentRecord struct {
    ID               string          // 空 → docs_<16>（基线 idGenerator('documents', 16)）
    Slug             Optional[*string] // 未提供 → 生成；Set+nil → SQL NULL
    KnowledgeBaseID, ParentID, FileID, Visibility, Title, Description, Content, Filename *string
    FileType, Source, SourceType string
    ClientID, CreatedByAgentID   *string
    Metadata                     map[string]any
    EditorData, Pages            any
    TotalCharCount, TotalLineCount int
    AccessedAt, CreatedAt, UpdatedAt *time.Time
    IsDeleted *bool
    DeletedAt *time.Time
}

type DocumentUpdate struct {
    // 可更新列均为 Optional；显式 NULL 用 ClearOptional。
    KnowledgeBaseID, ParentID, FileID, Title, Description, Content, Filename,
    ClientID, Slug, CreatedByAgentID                Optional[*string]
    FileType, Source, SourceType                   Optional[string]
    TotalCharCount, TotalLineCount                 Optional[int]
    Metadata                                       Optional[map[string]any]
    EditorData, Pages                              Optional[any]
    IsDeleted                                      Optional[*bool]
    DeletedAt                                      Optional[*time.Time]
    Visibility                                     Optional[string]   // 接受但始终忽略
    UpdatedAt                                      Optional[time.Time] // 接受但始终忽略
}

type SyncFromFilePatch struct {
    Name     Optional[string]
    ParentID Optional[*string]
}

type DocumentSourceRecord struct { ID string; Content *string }

func NewDocumentStore(db *sql.DB, opts DocumentStoreOptions) *DocumentStore

// L3-8 读模型 / CTE
func (s *DocumentStore) FindByID(ctx context.Context, id string) (*DocumentRecord, error)
func (s *DocumentStore) FindByIDFull(ctx context.Context, id string) (*DocumentRecord, error)
func (s *DocumentStore) FindByIDWithTrashed(ctx context.Context, id string) (*DocumentRecord, error)
func (s *DocumentStore) FindByIDs(ctx context.Context, ids []string) ([]*DocumentRecord, error)
func (s *DocumentStore) IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error)
func (s *DocumentStore) IsFileOnParentChain(ctx context.Context, fileID, nodeID string) (bool, error)

// L3-12 写入 / 补充查找
func (s *DocumentStore) FindOrCreateFolder(ctx context.Context, name string, parentID *string) (*DocumentRecord, error)
func (s *DocumentStore) Create(ctx context.Context, input CreateDocumentRecord) (*DocumentRecord, error)
func (s *DocumentStore) Update(ctx context.Context, id string, patch DocumentUpdate) (*time.Time, error)
func (s *DocumentStore) SyncFromFile(ctx context.Context, fileID string, patch SyncFromFilePatch) ([]string, error)
func (s *DocumentStore) Delete(ctx context.Context, id string) (int64, error)
func (s *DocumentStore) DeleteAll(ctx context.Context) (int64, error)
func (s *DocumentStore) DeleteSubtree(ctx context.Context, id string, options ...DocumentDeleteOptions) (int64, error)
func (s *DocumentStore) PurgeSubtree(ctx context.Context, id string, options ...DocumentDeleteOptions) (int64, error)
func (s *DocumentStore) FindBySlug(ctx context.Context, slug string) (*DocumentRecord, error)
func (s *DocumentStore) FindBySource(ctx context.Context, source, sourceType string) (*DocumentSourceRecord, error)
func (s *DocumentStore) FindByFileID(ctx context.Context, fileID string, fileScopes ...core.FileAccessScope) (*DocumentRecord, error)

func NewDocumentParentLookup(store *DocumentStore) *DocumentParentLookup

type DocumentParentLookup struct{} // 实现 core.DocumentLookup
var _ core.DocumentLookup   = (*DocumentParentLookup)(nil)
var _ core.FileParentLookup = (*DocumentStore)(nil)
```

约定：

- `DocumentStore` 构造后不可变，可并发使用；调用方按请求构造实例（`UserID` / `WorkspaceID` /
  `CallerAgentVisibility` / `DocumentAccessScope` 不跨请求共享）。`DocumentAccessScope` 零值等价
  ordinary；agentShare 作用域按 `metadata->'agentShare'` 的 `shareId`/`topicId`/`visitorUserId`
  精确匹配，`readScope` 仍保留 `notAgentShareFileReference`（文件带 agentShare 时文档不可见，
  与基线一致），`Create` / `Update` 的 `scopeMetadata` 会剥离调用方 provenance 并注入本 store 的
  provenance。非法 scope 返回 `core.ErrInvalidDocumentAccessScope`。
- SQL NULL 的 `KnowledgeBaseID` / `ParentID` / `FileID` / `WorkspaceID` / `Title` / `Filename`
  映射为空字符串；`SoftDeleted` 仅在 `is_deleted IS TRUE` 时为 true；`Metadata` 仅在 jsonb 为
  对象时解码为 map（SQL NULL、JSON `null` 与非对象 JSON 得到 nil map；作用域判断仍在 SQL 内完成）。
- `Content` 区分 SQL NULL（nil）与空串（`&""`）；`EditorData` / `Pages` 为 nil 表示 SQL NULL。
  `FindByID` / `FindByIDs` 保留 L3-8 的 summary 投影（不读取 `content` / `editor_data` / `pages`
  及写入侧列，仍为零值）；`FindByIDFull`（L3-17 API 读取需要）与 `Create` /
  `FindOrCreateFolder` / `FindBySlug` / `FindByFileID` 返回完整行。`FindByIDFull` 复用与 `FindByID`
  相同的作用域 / 软删 /agentShare provenance 谓词（并尊重 `IncludeTrashed`），不改变 `FindByID` 契约。
- `FindByID` / `FindByIDFull` 不存在、不可见、已删除返回 `(*DocumentRecord)(nil), nil`；数据库 /
  上下文错误用 `%w` 原样包装，绝不转成 not-found。`FindByFileID` 默认使用 ordinary 文件作用域，
  传 `core.AgentShareFileAccessScope(shareId, visitorUserId)` 时按文件 provenance 匹配；非法文件
  scope 返回 `core.ErrInvalidFileAccessScope`。
- `FindByIDWithTrashed` 仅跳过 `is_deleted IS NOT TRUE`，作用域 / 可见性 /agent-share provenance
  仍生效；`IncludeTrashed: true` 让普通 `FindByID` 采用同样语义。
- nil `*sql.DB` 返回 `ErrNilDB`；nil `*DocumentParentLookup` 或其 store 返回
  `ErrNilDocumentStore`。
- 写方法（`Create` / `Update` / `SyncFromFile` / `Delete` / `DeleteAll` / `DeleteSubtree` 及
  `FindOrCreateFolder`）的数据库错误映射为 `*WriteError`（`Kind`：invalid input / conflict /
  missing reference / database failure，`SQLState` / `Constraint` 为结构化字段），`Error()` 不含
  SQL 文本、绑定值或驱动原文；`errors.Is` 可匹配 `ErrInvalidInput` / `ErrConflict` /
  `ErrReferenceViolation` / `ErrDatabase`。`context.Canceled` / `context.DeadlineExceeded` 用 `%w`
  传播，`errors.Is` 可直接判断。
- `Update` 返回提交后的 `updated_at`；作用域内无匹配行返回 `(nil, nil)`。`Delete` / `DeleteAll` /
  `DeleteSubtree` 返回实际删除行数；`FindBySlug` / `FindBySource` / `FindByFileID` 无匹配返回
  `(nil, nil)`。
- `DeleteSubtree` 用递归 CTE 删除可见根节点及其可见 `custom/folder` 子树，并（LOBE-799）在同一事务内
  按基线 `DocumentService.deleteDocument` 级联删除文档 `file_id` 与文件夹下 `files.parent_id` 的 live
  ordinary 文件行：chunks/embeddings/document\_chunks/file\_chunks、镜像 `source_type='file'` 文档、
  `async_tasks`、`files`、未再引用的 `global_files`。传入 `DocumentDeleteOptions.ObjectDeleter` 时，
  released 行的对象在事务提交前删除；对象删除失败返回 `*ObjectCleanupError` 并回滚整笔事务（可重试）。
  根节点要求 ordinary readScope；后代沿 `parent_id` 且只有 `custom/folder` 节点继续递归，过滤
  `ownership` 作用域 + `is_deleted IS NOT TRUE`，与基线 `deleteDocument` 一致；非 folder 子节点只删除
  自身，其子节点与他人 private / 软删节点由 `parent_id` 外键 `ON DELETE SET NULL` 提升为根；空 id
  不查库返回 0，`UNION` 去重可终止环。他人/跨 workspace/软删文件与外部 URL 不会被删除或释放；
  `PurgeSubtree` 是软删/回收站 purge 钩子，使用 `IncludeTrashed` 同样清理软删文档与文件。
- `SyncFromFile` 空 patch 不查库直接返回空切片；返回的 id 排序后输出（基线 `returning` 顺序未规定）。
- `FindByIDs` 空输入**不查库**直接返回空切片；非空输入保持输入顺序、同一 id 重复出现只返回一行；
  不存在或不可见的 id 被省略。基线 `findByIds` 未规定顺序（由 PostgreSQL 决定），本实现按任务允许
  选择输入顺序，属于可观察差异（见 §7）。
- `DocumentParentLookup` 的 `FindByID` 总是排除已删除行（与基线写路径默认 `DocumentModel` 一致），
  即使底层 `DocumentStore` 设置了 `IncludeTrashed`。返回 `core.DocumentParentRecord{ID, FileType,
KnowledgeBaseID}`。`DocumentStore` 的 `FindByID` 签名返回完整读模型，Go 无法同时以同一方法名实现
  `core.DocumentLookup`，因此用该适配器，编译期断言其实现 `core.DocumentLookup`，同时断言
  `*DocumentStore` 实现 `core.FileParentLookup`。

### KnowledgeBaseStore（L3-10）导出 API

```go
type KnowledgeBaseStoreOptions struct {
    UserID                string
    WorkspaceID           *string // nil 或空白 = personal；非空按基线 trim
    CallerAgentVisibility CallerAgentVisibility // store 默认；FindByID/Query 可逐次覆盖
    DeleteOptions         KnowledgeBaseDeleteOptions // LOBE-799: ObjectDeleter / RemoveGlobalFile / RestrictToCreator / IncludeTrashed
}

type KnowledgeBaseQueryOptions struct {
    CallerAgentVisibility CallerAgentVisibility // 非空时覆盖 store 默认
    Visibility            string                // 非空时等价基线 options.visibility
}

type KnowledgeBaseRecord struct {
    ID, Name, Description, Avatar, Type, UserID, ClientID string
    IsPublic                                            *bool // is_public；NULL -> nil
    Settings                                            map[string]any
    WorkspaceID, Visibility                             string
    SoftDeleted                                         bool
    DeletedAt                                           *time.Time
    AccessedAt, CreatedAt, UpdatedAt                    time.Time
}

func NewKnowledgeBaseStore(db *sql.DB, opts KnowledgeBaseStoreOptions) *KnowledgeBaseStore

func (s *KnowledgeBaseStore) FindByID(ctx context.Context, id string, callerAgentVisibility ...CallerAgentVisibility) (*KnowledgeBaseRecord, error)
func (s *KnowledgeBaseStore) Query(ctx context.Context, options KnowledgeBaseQueryOptions) ([]KnowledgeBaseRecord, error)
func (s *KnowledgeBaseStore) CountFileUsage(ctx context.Context, id string) (int64, error)
func (s *KnowledgeBaseStore) HasForeignLinkedRows(ctx context.Context, id string) (bool, error)
func (s *KnowledgeBaseStore) FindExclusiveFileIDs(ctx context.Context, knowledgeBaseID string) ([]string, error)
```

约定：

- `KnowledgeBaseRecord` 列映射：`id→ID`、`name→Name`、`description→Description`、`avatar→Avatar`、
  `type→Type`、`user_id→UserID`、`client_id→ClientID`、`is_public→IsPublic`、`settings→Settings`、
  `workspace_id→WorkspaceID`、`visibility→Visibility`、`is_deleted→SoftDeleted`、
  `deleted_at→DeletedAt`、`accessed_at→AccessedAt`、`created_at→CreatedAt`、`updated_at→UpdatedAt`。
  基线 schema 的 `knowledge_bases` 没有 `slug` 列（`db/schema.sql:3106-3123`），因此记录不含该字段。
- SQL NULL 的 `Description` / `Avatar` / `Type` / `ClientID` / `WorkspaceID` / `Visibility` 映射为
  空字符串；`is_public IS NULL` 映射为 `IsPublic == nil`；`Settings` 仅在 jsonb 为对象时解码为
  `map[string]any`（SQL NULL、JSON `null`、非对象 JSON 得到 nil map）。`FindByID` / `Query` 始终过滤
  `is_deleted IS TRUE`，因此返回记录通常为 `SoftDeleted == false`、`DeletedAt == nil`，字段仍保留以完整覆盖
  表结构。
- `FindByID` 不存在、不可见、已删除返回 `(nil, nil)`；数据库 / 上下文错误用 `%w` 包装，绝不转成 not-found。
  与基线 `findById` 一致，**不**套 `isUserKnowledgeBase()`：`type='agent'` / `type='project'` 的专用库仍可
  按 id 读到。可变参数 `callerAgentVisibility` 非空时覆盖 store 默认（`CallerAgentVisibilityPublic`
  收紧，`CallerAgentVisibilityPrivate` 强制标准过滤）。
- `Query` 与基线 `query` 一致：应用 ownership、`isUserKnowledgeBase()` 与可选 `Visibility` 过滤，按
  `updated_at DESC` 排序。基线没有分页 /limit/ 关键词 /parentId 参数，本实现也不新增（返回全部匹配行）。
  `options.CallerAgentVisibility` 非空时覆盖 store 默认；`Visibility` 为空字符串时不过滤。
- `CountFileUsage`、`HasForeignLinkedRows`、`FindExclusiveFileIDs` 对 nil store /nil db 返回
  `ErrNilDB`；`CountFileUsage` 返回 `int64`，空集合 / 不存在返回 0。
- `KnowledgeBaseStore` 构造后不可变并可并发使用；调用方按请求构造实例，避免 scope 跨请求泄漏。

### KnowledgeBaseStore 写入与文件关联（L3-13）导出 API

```go
type CreateKnowledgeBaseInput struct {
    ID          string // 空 → kb_<12>（idGenerator('knowledgeBases')）
    Name        string
    Description *string
    Avatar      *string
    Type        *string
    ClientID    *string
    IsPublic    *bool // nil → schema 默认 false
    Settings    map[string]any
    Visibility  *string // nil → schema 默认 'public'
    AccessedAt  *time.Time // nil → now()
    CreatedAt   *time.Time // nil → now()
    UpdatedAt   *time.Time // nil → now()
    IsDeleted   *bool
    DeletedAt   *time.Time
}

type KnowledgeBaseUpdate struct {
    Name        Optional[string]
    Description Optional[*string]
    Avatar      Optional[*string]
    ClientID    Optional[*string]
    IsPublic    Optional[*bool]
    Settings    Optional[map[string]any]
    IsDeleted   Optional[*bool]
    DeletedAt   Optional[*time.Time]
    AccessedAt  Optional[*time.Time]
    CreatedAt   Optional[*time.Time]
    // 为对齐 Partial<KnowledgeBaseItem> 接受但始终剥离：
    ID          Optional[string]
    Type        Optional[*string]
    UserID      Optional[string]
    Visibility  Optional[string]
    WorkspaceID Optional[*string]
    UpdatedAt   Optional[time.Time]
}

type KnowledgeBaseFileRecord struct {
    KnowledgeBaseID string
    FileID          string
    UserID          string
    WorkspaceID     string // SQL NULL → ""
    CreatedAt       time.Time
}

func (s *KnowledgeBaseStore) Create(ctx context.Context, input CreateKnowledgeBaseInput) (*KnowledgeBaseRecord, error)
func (s *KnowledgeBaseStore) Update(ctx context.Context, id string, patch KnowledgeBaseUpdate) (int64, error)
func (s *KnowledgeBaseStore) Delete(ctx context.Context, id string) (int64, error)
func (s *KnowledgeBaseStore) DeleteAll(ctx context.Context) (int64, error)
func (s *KnowledgeBaseStore) Purge(ctx context.Context, id string) (int64, error)
func (s *KnowledgeBaseStore) AddFilesToKnowledgeBase(ctx context.Context, knowledgeBaseID string, fileIDs []string) ([]KnowledgeBaseFileRecord, error)
func (s *KnowledgeBaseStore) RemoveFilesFromKnowledgeBase(ctx context.Context, knowledgeBaseID string, ids []string) (int64, error)
```

约定：

- `Create` 复用 store scope：`user_id` 恒取 `UserID`，personal 模式写 `workspace_id = NULL`，workspace
  模式写 trim 后的 `WorkspaceID`；`visibility` 未提供时写 `'public'`（显式 `'private'` 原样写入）；
  `is_public` 未提供时写 `false`；`id` 为空生成 `kb_<12>`；时间戳空值用 `now()`；`settings` 编码为
  jsonb（nil → SQL NULL）；`RETURNING` 返回完整 `KnowledgeBaseRecord`。
- `Update` 仅在标准 ownership scope 内生效：personal 为 `user_id = caller AND workspace_id IS NULL`；
  workspace 为标准可见性（`public`/NULL + 自己的 `private`/`owner`）；并附带
  `is_deleted IS NOT TRUE`。`ID` / `Type` / `UserID` / `Visibility` / `WorkspaceID` / `UpdatedAt`
  始终剥离；`updated_at` 每次写为当前时间（空 patch 也刷新，命中返回 1）。未命中（不存在、跨 user、
  跨 workspace、他人 private、已软删）返回 `0, nil`。
- `Delete` / `DeleteAll` 是基线 `.delete()` 的**硬删除**，使用同一标准 ownership scope 与
  `is_deleted IS NOT TRUE`；外键 `knowledge_base_files` 级联删除、`documents.knowledge_base_id`
  置 NULL 由 PostgreSQL 执行。返回实际删除行数。
- `AddFilesToKnowledgeBase` 先在 ownership scope 内查 KB 的 `visibility`；不存在 / 不可见 / 已软删
  返回 `([], nil)`。以 `docs_` 前缀区分文档与直接文件 id：文档经 scope + `is_deleted IS NOT TRUE`
  解析 `file_id` 并把可见文档的 `knowledge_base_id` 置为目标 KB（即使没有解析出任何文件也先更新）；
  直接文件 id 不做 scope 校验。`resolvedFileIds` 为空返回 `([], nil)`。workspace 模式同步
  `user_id = caller` 的 files（`updated_at now()` + `visibility = kb.visibility`）与匹配文档
  （`id IN documentIds OR file_id IN resolvedFileIds`）的 `visibility`，不修改其他成员行。最后批量
  `INSERT ... RETURNING` 全部 links（`user_id = caller`、`workspace_id` 取自 scope）；**不去重、不跳过
  已存在 link**，重复 / 已链接由主键返回 `WriteErrorConflict`（23505），不存在文件返回
  `WriteErrorReference`（23503）。
- `RemoveFilesFromKnowledgeBase` 与基线一样**不先校验 KB ownership / 存在**：文档在同一标准 scope 内
  解析 `file_id` 并清除匹配目标 KB 的 `knowledge_base_id`；随后在 `knowledge_base_files` scope 内删除
  匹配 KB 与 resolved file id 的 links（personal：`user_id = caller AND workspace_id IS NULL`；
  workspace：仅 `workspace_id = scope`，任意成员可移除该 workspace 内 link）。ids 为空或解析后为空
  返回 `0, nil`；重复 id 由 SQL `IN` 自然去重；返回删除的 link 行数。
- 所有写方法对 nil store /nil `*sql.DB` 返回 `ErrNilDB`；数据库错误经 `mapWriteError` 转为
  `*WriteError`（`Kind` + `SQLState` + `Constraint`，`Error()` 不含 SQL 文本、绑定值或驱动原文，
  `Cause()` 供诊断）；`context.Canceled` / `context.DeadlineExceeded` 以 `%w` 传播；SQL 全部参数化，
  未新增 sqlc 生成物。
- 写方法使用标准 ownership（`writeScope`），**不套用** store 的 `CallerAgentVisibility` 读默认，
  与基线写路径调用 `this.ownership()` / `buildWorkspaceWhere({ userId, workspaceId }, ...)`
  不传 `callerAgentVisibility` 一致。

### FileStore（store E）导出 API

```go
type FileStoreOptions struct {
    UserID         string
    WorkspaceID    *string // nil 或空白 = personal；非空按基线 trim
    IncludeTrashed bool    // 默认 false，仅回收站/内部测试
}

type FileRecord struct {
    ID, UserID, FileType, Name, URL, FileHash string
    Size                                      int
    Metadata                                  map[string]any
    ChunkTaskID, EmbeddingTaskID              string
    ClientID, Source, ParentID, WorkspaceID   string
    Visibility                                string
    SoftDeleted                               bool
    DeletedAt                                 *time.Time
    AccessedAt, CreatedAt, UpdatedAt          time.Time
}

func NewFileStore(db *sql.DB, opts FileStoreOptions) *FileStore
func (s *FileStore) FindByID(ctx context.Context, id string, fileScopes ...core.FileAccessScope) (*FileRecord, error)
func (s *FileStore) FindByIDs(ctx context.Context, ids []string, fileScopes ...core.FileAccessScope) ([]*FileRecord, error)

type FileStoreAttachmentLookup struct { /* wraps *FileStore */ }
func NewFileStoreAttachmentLookup(store *FileStore) *FileStoreAttachmentLookup
func (l *FileStoreAttachmentLookup) FindByIDs(
    ctx context.Context, ids []string, scope core.FileAccessScope,
) ([]core.AttachmentFileRecord, error)

var _ core.AttachmentFileLookup = (*FileStoreAttachmentLookup)(nil)
```

约定：

- `FileStore` 构造后不可变，可并发使用；调用方按请求构造实例（`UserID` / `WorkspaceID` /
  `IncludeTrashed` 不跨请求共享）。`FileStoreOptions` 与基线 `DocumentStoreOptions` 对齐，但不暴露
  `CallerAgentVisibility`（`FileModel.ownership()` 调用 `buildWorkspaceWhere` 时未传该参数）。
- `FileRecord` 覆盖 `public.files` 全部列（`db/schema.sql:2699-2720`）。SQL NULL 的 `FileHash` /
  `ChunkTaskID` / `EmbeddingTaskID` / `ClientID` / `Source` / `ParentID` / `WorkspaceID` /
  `Visibility` 映射为空字符串，与 `DocumentRecord` 一致；`Size` / `FileType` / `Name` / `URL` /
  `AccessedAt` / `CreatedAt` / `UpdatedAt` 为 schema NOT NULL 列；`Metadata` 仅在 jsonb 为对象时
  解码为 `map[string]any`（SQL NULL、JSON `null` 与非对象 JSON 得到 nil map）；`SoftDeleted`
  仅在 `is_deleted IS TRUE` 时为 true；`DeletedAt` 为 NULL 时 nil。
- `FindByID` 不存在、不可见、已软删、带 `agentShare` provenance 返回 `(*FileRecord)(nil), nil`；
  数据库 / 上下文错误用 `%w` 原样包装，绝不转成 not-found。nil store /nil `*sql.DB` 返回 `ErrNilDB`。
- `FindByIDs` 空输入**不查库**直接返回非 nil 空切片；非空输入保持输入顺序、同一 id 重复出现只返回
  一行；不存在 / 不可见 / 已软删 /agent-share 的 id 被省略。基线 `findByIds` 未规定顺序（由 PostgreSQL
  决定），本实现按任务允许选择输入顺序，属于可观察差异（见 §7）。
- `FileStore.FindByID` / `FindByIDs` 的可变参数 `fileScopes ...core.FileAccessScope` 省略时使用
  ordinary scope（排除 metadata 含 `agentShare` 键的文件）；传 `core.AgentShareFileAccessScope(shareId,
  visitorUserId)` 时匹配 `metadata->'agentShare'` 的 shareId + visitorUserId（topicId 被接受但不参与
  文件 provenance 谓词）；非法 scope 返回 `core.ErrInvalidFileAccessScope`，不会静默退回 ordinary。
  仍叠加调用者 personal/workspace/visibility scope 与 `is_deleted` 过滤。
- `FileStoreAttachmentLookup.FindByIDs` 先校验 `core.FileAccessScope`：非法 scope 返回
  `core.ErrInvalidFileAccessScope`（`errors.Is` 可匹配）；ordinary 与 agentShare 均委托真实
  `FileStore.FindByIDs(ctx, ids, scope)` 并映射为 `core.AttachmentFileRecord`（`Size` 非 nil，指向
  行内 size），因此 `core.ResolveAttachmentMetadata` / `ResolveAttachmentsByFileIDs` 可直接解析
  agentShare 附件；nil lookup /nil store 返回 `ErrNilDB`。

### AsyncTaskStore 与 FileStore task-id 写入（L3-18）导出 API

```go
type AsyncTaskStatus string
const (
    AsyncTaskStatusError      AsyncTaskStatus = "error"
    AsyncTaskStatusPending    AsyncTaskStatus = "pending"
    AsyncTaskStatusProcessing AsyncTaskStatus = "processing"
    AsyncTaskStatusSuccess    AsyncTaskStatus = "success"
)

type AsyncTaskType string
const (
    AsyncTaskTypeChunking                 AsyncTaskType = "chunk"
    AsyncTaskTypeDataExport               AsyncTaskType = "data_export"
    AsyncTaskTypeEmbedding                AsyncTaskType = "embedding"
    AsyncTaskTypeImageGeneration          AsyncTaskType = "image_generation"
    AsyncTaskTypeLinearIssueSync          AsyncTaskType = "linear_issue_sync"
    AsyncTaskTypeMusicGeneration          AsyncTaskType = "music_generation"
    AsyncTaskTypeUserMemoryExtractionHour AsyncTaskType = "user_memory_extraction:hourly"
    AsyncTaskTypeUserMemoryExtractionChat AsyncTaskType = "user_memory_extraction:chat_topic"
    AsyncTaskTypeVideoGeneration          AsyncTaskType = "video_generation"
)

var (
    ErrAsyncTaskNotFound = fmt.Errorf("%w: async task", ErrNotFound)
    ErrFileNotFound      = fmt.Errorf("%w: file", ErrNotFound)
)

type AsyncTaskStoreOptions struct {
    UserID      string
    WorkspaceID *string // nil 或空白 = personal；非空按基线 trim
    Clock       func() time.Time // nil → time.Now
}

type AsyncTaskRecord struct {
    ID, UserID, WorkspaceID, ParentID, InferenceID string
    Type                                           AsyncTaskType
    Status                                         AsyncTaskStatus
    Error                                          any // jsonb；SQL NULL / JSON null → nil
    Metadata                                       map[string]any
    Duration                                       *int // SQL NULL → nil
    CreatedAt, UpdatedAt, AccessedAt               time.Time
}

type AsyncTaskCreate struct {
    Type     AsyncTaskType
    Status   AsyncTaskStatus
    Metadata map[string]any
    ParentID *string
}

type AsyncTaskUpdate struct {
    Type        Optional[AsyncTaskType]
    Status      Optional[AsyncTaskStatus]
    Error       Optional[any]
    ParentID    Optional[*string]
    Metadata    Optional[map[string]any]
    InferenceID Optional[*string]
    Duration    Optional[*int]
    AccessedAt  Optional[*time.Time]
    CreatedAt   Optional[*time.Time]
}

func NewAsyncTaskStore(db *sql.DB, opts AsyncTaskStoreOptions) *AsyncTaskStore
func (s *AsyncTaskStore) CreateTask(ctx context.Context, input AsyncTaskCreate) (string, error)
func (s *AsyncTaskStore) FindTaskByID(ctx context.Context, taskID string) (*AsyncTaskRecord, error)
func (s *AsyncTaskStore) UpdateTask(ctx context.Context, taskID string, patch AsyncTaskUpdate) error

type FileTaskUpdate struct {
    ChunkTaskID     Optional[*string]
    EmbeddingTaskID Optional[*string]
}
func (s *FileStore) UpdateTaskIDs(ctx context.Context, fileID string, patch FileTaskUpdate) error
```

约定：

- `AsyncTaskStore` 的 `UserID` / `WorkspaceID` 只取自 options：personal 写 / 读
  `user_id = caller AND workspace_id IS NULL`；workspace 只按 `workspace_id` 匹配，与基线
  `buildScopeWhere` 一致（同 workspace 成员共享任务，无 visibility 列）。空 / 纯空白 workspace 归 personal，
  非空 workspace trim。
- `CreateTask` 由 PostgreSQL `gen_random_uuid()` 生成 `id` 并返回；`metadata` 未提供写 `{}`（对齐
  schema 默认）；`type` / `status` 空串写 SQL NULL。`created_at` / `updated_at` / `accessed_at` 使用注入
  `Clock`（默认 `time.Now`）。`FindTaskByID` 不存在 / 越权返回 `(nil, nil)`。
- `UpdateTask` 用 `Optional` 区分未提供与显式清空（`ClearOptionalAny()` 写 `error = NULL`）；
  每次更新都刷新 `updated_at`。缺失、跨用户（personal）或跨 workspace 的任务返回
  `ErrAsyncTaskNotFound`（`errors.Is` 可匹配 `ErrNotFound`），不伪装成功；`id` / `user_id` /
  `workspace_id` / `updated_at` 不可 patch。
- JSON 映射：`error` 保留任意 JSON（对象、字符串、数组、嵌套）并在读取侧解码为 `any`；SQL NULL 与
  JSON `null` 均得到 nil。`metadata` 仅把 JSON 对象解码为 `map[string]any`，SQL NULL / JSON `null` /
  非对象得到 nil map。基线 schema 的 `metadata` 为 `NOT NULL`，因此清除 metadata 会得到
  `WriteErrorInvalidInput`。
- `FileStore.UpdateTaskIDs` 只改 `chunk_task_id` / `embedding_task_id` 与 `updated_at`；支持显式写值
  与 `ClearOptional` 置 NULL。它复用 `FileStore` 的 `UserID` / `WorkspaceID` read scope，并额外套用
  与 `FindByID` 相同的 ordinary `agentShare` provenance 过滤和 `is_deleted IS NOT TRUE`。不存在、不可见、
  已软删或带 `agentShare` 的文件返回 `ErrFileNotFound`（不伪装成功）；FK 不存在任务 ID 返回
  `WriteErrorReference`，非法 UUID 返回 `WriteErrorInvalidInput`。`IncludeTrashed` 仅影响读，不放开写。
- nil store / nil `*sql.DB` 全部返回 `ErrNilDB`；写路径 SQL / 上下文错误由 `mapWriteError` 处理，
  `context.Canceled` / `context.DeadlineExceeded` 可用 `errors.Is` 判断；`FindTaskByID` 读写错误用 `%w`
  传播，绝不转成 not-found。

### FileWriteStore（L3-30）导出 API

```go
type FileWriteStoreOptions struct {
    UserID      string
    WorkspaceID *string            // nil 或空白 = personal；非空按基线 trim
    Clock       func() time.Time   // nil → time.Now
    AccessScope core.FileAccessScope // 零值 = ordinary；agentShare 注入并匹配 provenance
}

type CreateFileInput struct {
    ID              string         // 空 → file_<12>
    FileType        string
    Name            string
    Size            int
    URL             string
    FileHash        *string
    Source          *string
    ParentID        *string
    ClientID        *string
    Metadata        any            // 对象会剥离顶层 agentShare；非对象原样存 jsonb
    ChunkTaskID     *string
    EmbeddingTaskID *string
    Visibility      *string        // nil → schema 默认 'public'
    KnowledgeBaseID *string        // 非空时同一事务写 knowledge_base_files link
    AccessedAt      *time.Time     // nil → Clock
    CreatedAt       *time.Time     // nil → Clock
    UpdatedAt       *time.Time     // nil → Clock
    IsDeleted       *bool
    DeletedAt       *time.Time
}

type FileUpdate struct {
    FileType        Optional[string]
    Name            Optional[string]
    Size            Optional[int]
    URL             Optional[string]
    Metadata        Optional[any]            // ClearOptionalAny() → SQL NULL
    FileHash        Optional[*string]        // ClearOptional → SQL NULL
    Source          Optional[*string]
    ParentID        Optional[*string]
    ClientID        Optional[*string]
    ChunkTaskID     Optional[*string]
    EmbeddingTaskID Optional[*string]
    Visibility      Optional[string]
}

type FileDeleteOptions struct {
    RestrictToCreator bool   // 对齐 deleteMany 的 restrictToCreator
}

type FileObjectDeleter interface {
    DeleteFileObject(ctx context.Context, storedURL string) error
}

type ObjectCleanupError struct { Err error } // Error() 固定文案；Unwrap() 暴露原因

type FileHardDeleteOptions struct {
    RestrictToCreator bool              // workspace 批量硬删仅限本人创建的行
    RemoveGlobalFile  *bool             // nil → true；false 保留 global_files
    ObjectDeleter     FileObjectDeleter // 非 nil 时在事务提交前删除 Released 行对应对象
}

type FileHardDeleteResult struct {
    Deleted            int64
    GlobalFilesDeleted int64
    Released           []*FileRecord // 其 global_files 已无引用的被删文件行
}

type FileQuerySortField string
const (
    FileQuerySortCreatedAt FileQuerySortField = "createdAt"
    FileQuerySortUpdatedAt FileQuerySortField = "updatedAt"
    FileQuerySortName      FileQuerySortField = "name"
    FileQuerySortSize      FileQuerySortField = "size"
)

type QueryFilesParams struct {
    Category   string            // FilesTabs 分类；pages 恒空，其余未知值不约束
    FileType   *string           // 精确匹配；空串不约束
    ParentID   Optional[*string] // 未设置不约束；Set(nil)=root；Set("") 不约束
    Keyword    string            // 基线原始 ILIKE %keyword%（不转义通配符）
    Visibility *string           // 精确匹配；空串不约束
    Sorter     string            // name / size / createdAt / updatedAt；其余回退 createdAt
    SortType   string            // 需与 Sorter 同时提供；仅 "asc"（忽略大小写）升序
    Limit      *int              // nil 不限；负值 ErrInvalidInput
    Offset     *int              // nil = 0；负值 ErrInvalidInput
}

type QueryFilesResult struct {
    Items []*FileRecord
    Total int64
}

func NewFileWriteStore(db *sql.DB, opts FileWriteStoreOptions) *FileWriteStore
func (s *FileWriteStore) CreateFile(ctx context.Context, input CreateFileInput) (*FileRecord, error)
func (s *FileWriteStore) UpdateFile(ctx context.Context, id string, patch FileUpdate) (*FileRecord, error)
func (s *FileWriteStore) DeleteFile(ctx context.Context, id string) (int64, error)
func (s *FileWriteStore) DeleteFiles(ctx context.Context, ids []string, options ...FileDeleteOptions) (int64, error)
func (s *FileWriteStore) HardDeleteFile(ctx context.Context, id string, options ...FileHardDeleteOptions) (FileHardDeleteResult, error)
func (s *FileWriteStore) HardDeleteFiles(ctx context.Context, ids []string, options ...FileHardDeleteOptions) (FileHardDeleteResult, error)
func (s *FileWriteStore) QueryFiles(ctx context.Context, params QueryFilesParams) (QueryFilesResult, error)
```

约定：

- `FileWriteStore` 与 `FileStore` 保持相同 ordinary scope（personal：`user_id = caller AND
  workspace_id IS NULL`；workspace：`workspace_id = ws AND (visibility IS NULL OR visibility =
  'public' OR (visibility IN ('private','owner') AND user_id = caller))`），写路径同样附加
  `is_deleted IS NOT TRUE` 与 `NOT COALESCE(metadata ? 'agentShare', false)`。不修改现有
  `FileStore.FindByID` / `FindByIDs` / `UpdateTaskIDs` 行为。
- `CreateFile` 取 store 的 `user_id` / `workspace_id`（空白 workspace 归一 personal，非空 trim）；
  `visibility` 缺省 `'public'`；`id` 缺省 `file_<12>`（`idGenerator('files')`）；`created_at` /
  `updated_at` / `accessed_at` 缺省 `Clock`；对象 metadata 的顶层 `agentShare` 被剥离（对齐
  `stripAgentShareFileProvenance`），非对象 JSON 原样保存，nil / typed-nil map 写 SQL NULL；
  `KnowledgeBaseID` 非空时在同一事务插入 `knowledge_base_files`（`user_id` / `workspace_id` 同
  store scope），失败整体回滚。返回完整 `FileRecord`（`RETURNING` 全列）。
- `UpdateFile` 只允许上列内容字段；`id` / `user_id` / `workspace_id` / `created_at` / `accessed_at` /
  `is_deleted` / `deleted_at` 不可 patch。每次更新都用 `Clock` 刷新 `updated_at`（空 patch 也推进），
  返回完整更新后记录；缺失 / 不可见 / 已软删 / `agentShare` provenance 返回 `(nil, nil)`。
  LOBE-816 起当 patch 含 `Name` 或 `ParentID` 时，事务内先执行 `syncDocumentsFromFileTx` 同步
  `documents.file_id = id` 的 mirror 行（`title`/`filename`/`parent_id` + 单调 `updated_at`，排除
  同 `created_at` 的 `agent_documents` 副本），随后更新 `files` 并同时写 files/documents FTS outbox；
  任一 SQL 失败整体回滚（含 mirror 更新）。
- `DeleteFile` / `DeleteFiles` 软删：写 `is_deleted = true`、`deleted_at = Clock`，不改 `updated_at`，
  不物理删除、不级联 chunk / 镜像文档 / async task / `global_files` / S3。`DeleteFile` 返回受影响行数
  （0/1）；`DeleteFiles` 空输入不查库直接返回 `0, nil`，重复 id 去重，支持
  `FileDeleteOptions.RestrictToCreator`（workspace 批量删除仅限本人创建的行），返回受影响行数。
  已软删 / 越权 / 缺失 / `agentShare` 行不被触碰；`IncludeTrashed` 可读回软删行以支持后续回收站恢复。
- `HardDeleteFile` / `HardDeleteFiles` 物理删（基线默认语义）：事务内 `FOR UPDATE` 锁定 scope 内 live
  ordinary 行；删 `embeddings` / `document_chunks` / `chunks` / `file_chunks`，删 scope 内
  `source_type='file'` 镜像文档，删关联 `async_tasks`，删除 `files`（FK 级联
  `knowledge_base_files` / `file_shares` / `files_to_sessions` / `messages_files` 等并置空
  `file_uploads.file_id`），最后在 `RemoveGlobalFile` 默认 true 时删除无剩余文件且无
  `custom_emojis` 引用的 `global_files`。结果返回 `Deleted` / `GlobalFilesDeleted` /
  `Released`（其 backing object 已无数据库引用的行）。传入 `ObjectDeleter` 时，store 在事务提交前
  对 `Released` 行的 `files.url` 去重后逐个调用 `DeleteFileObject`（`internal://` / 外部 URL / 空值
  的跳过规则由 adapter 决定）；任一调用失败会回滚整个事务并返回 `*ObjectCleanupError`，使行与对象
  保持可重试。`ObjectDeleter == nil` 时保持旧行为，仅返回 `Released` 供调用方清理。
- `QueryFiles` 对齐 `FileModel.query` 核心列表谓词：scope + `is_deleted IS NOT TRUE` +
  `libraryVisibleFile(source, metadata) OR ownChatAttachment(source, user_id, caller)`（隐藏 source
  仅本人 `chat-attachment` 可见，`agentShare` 恒排除）+ 分类 / 名称 / visibility / 排序；额外提供
  `FileType`、`ParentID`、`Limit` / `Offset` 与 `Total`，并以 `id ASC` 作稳定 tie-breaker。空结果返回
  非 nil 空切片。列表不返回软删行。
- 错误语义：nil store / nil `*sql.DB` → `ErrNilDB`；写 / 查询 SQL 错误经 `mapWriteError` 映射为
  `*WriteError`（`23505`/`23P01` → `WriteErrorConflict`；`23503` → `WriteErrorReference`；
  `23502`/`23514`/`22xxx` → `WriteErrorInvalidInput`；其余 `WriteErrorDatabase`），`Error()` 不含 SQL
  文本或绑定值；`context.Canceled` / `context.DeadlineExceeded` 用 `%w` 传播。负分页参数返回
  `ErrInvalidInput`。

### DocumentHistoryStore（L3-15）导出 API

```go
const (
    DocumentHistoryQueryListLimit     = 50        // DOCUMENT_HISTORY_QUERY_LIST_LIMIT
    DocumentHistoryAutosaveWindowMS   = 600000    // DOCUMENT_HISTORY_AUTOSAVE_WINDOW_MS
    DocumentHistoryAutosaveWindow     = 10 * time.Minute
)

type DocumentHistorySaveSource string
const (
    DocumentHistorySaveSourceAutosave DocumentHistorySaveSource = "autosave"
    DocumentHistorySaveSourceManual   DocumentHistorySaveSource = "manual"
    DocumentHistorySaveSourceRestore  DocumentHistorySaveSource = "restore"
    DocumentHistorySaveSourceSystem   DocumentHistorySaveSource = "system"
    DocumentHistorySaveSourceLLMCall  DocumentHistorySaveSource = "llm_call"
)
func DocumentHistorySourceLimit(source DocumentHistorySaveSource) (int, bool)

var (
    ErrNotFound         = errors.New("knowledge/store: not found")
    ErrDocumentNotFound = fmt.Errorf("%w: document", ErrNotFound)
    ErrHistoryNotFound  = fmt.Errorf("%w: document history", ErrNotFound)
)

type DocumentHistoryStoreOptions struct {
    UserID                string
    WorkspaceID           *string // nil 或空白 = personal；非空按基线 trim
    CallerAgentVisibility CallerAgentVisibility // 可选，只收紧 documents 可见性
    Now                   func() time.Time      // 可选时钟；SavedAt 为零时使用
}

type DocumentHistoryRecord struct {
    ID, DocumentID, UserID string
    WorkspaceID            *string
    EditorData             any
    SaveSource             DocumentHistorySaveSource
    SavedAt                time.Time
    EditorIDs              []string
    OperationID, AgentID   *string
}

type DocumentHistoryItem struct {
    EditorData any
    ID         string
    IsCurrent  bool
    SaveSource DocumentHistorySaveSource
    SavedAt    time.Time
}

type DocumentHistoryListItem struct {
    AgentID    *string
    EditorIDs  []string
    ID         string
    IsCurrent  bool
    SaveSource DocumentHistorySaveSource
    SavedAt    time.Time
    UserID     string
}

type CompareDocumentHistoryItemsResult struct { From, To DocumentHistoryItem }
type DocumentHistoryAttribution struct {
    AgentID     *string
    EditorIDs   []string
    OperationID *string
}
type CreateDocumentHistoryInput struct {
    DocumentHistoryAttribution
    DocumentID          string
    EditorData          any
    SaveSource          DocumentHistorySaveSource
    SavedAt             time.Time
    BreakAutosaveWindow bool
}
type DocumentHistorySaveResult struct { ID string; SavedAt time.Time }
type ListDocumentHistoryInput struct {
    DocumentID     string
    BeforeID       *string
    BeforeSavedAt  *time.Time
    IncludeCurrent *bool
    Limit          *int
}
type ListDocumentHistoryResult struct {
    Items             []DocumentHistoryListItem
    NextBeforeID      *string
    NextBeforeSavedAt *time.Time
}
type DocumentHistoryAccessOptions struct { HistorySince *time.Time }

func NewDocumentHistoryStore(db *sql.DB, opts DocumentHistoryStoreOptions) *DocumentHistoryStore

func (s *DocumentHistoryStore) CreateHistory(
    ctx context.Context, input CreateDocumentHistoryInput,
) (*DocumentHistorySaveResult, error)
func (s *DocumentHistoryStore) GetHistory(
    ctx context.Context, documentID, historyID string,
    options ...DocumentHistoryAccessOptions,
) (*DocumentHistoryItem, error)
func (s *DocumentHistoryStore) GetHistoryItems(
    ctx context.Context, documentID, fromHistoryID, toHistoryID string,
    options ...DocumentHistoryAccessOptions,
) (CompareDocumentHistoryItemsResult, error)
func (s *DocumentHistoryStore) ListHistory(
    ctx context.Context, input ListDocumentHistoryInput,
    options ...DocumentHistoryAccessOptions,
) (ListDocumentHistoryResult, error)
func (s *DocumentHistoryStore) GetLatestHistory(
    ctx context.Context, documentID string,
) (*DocumentHistoryRecord, error)
func (s *DocumentHistoryStore) TrimHistoryBySource(
    ctx context.Context, documentID string, saveSource DocumentHistorySaveSource,
) (int64, error)
```

约定：

- scope 只来自 `DocumentHistoryStoreOptions`，输入结构不接收 `UserID` / `WorkspaceID`。`documents`
  入口统一套 `buildWorkspaceWhere` 语义：personal 为 `user_id = caller AND workspace_id IS NULL`；
  workspace 为 `workspace_id = ws AND (visibility IS NULL OR visibility = 'public' OR (visibility IN
('private','owner') AND user_id = caller))`；documents 属于 `TRASH_AWARE_TABLES`，因此再附加
  `is_deleted IS NOT TRUE`（与基线 `history.ts:49-50` 一致，**不**套 ordinary agentShare provenance）。
  `document_histories` 没有 `visibility` / `is_deleted` 列：personal 读 `user_id = caller AND
workspace_id IS NULL`；workspace 读 `workspace_id = ws`（成员共享，与基线 `history.ts:52-53` 一致）。
- `CallerAgentVisibility == "public"` 只收紧 documents 入口（隐藏 creator-private 文档）；它是 Go 侧
  可选扩展，基线 `DocumentHistoryService` 没有该参数，默认行为与基线一致。空白 `WorkspaceID` 归为
  personal 并在写入时落 `workspace_id = NULL`。
- 错误语义：`ErrNotFound` 为 sentinel，`ErrDocumentNotFound` / `ErrHistoryNotFound` 用 `%w` 包装它，
  `errors.Is` 可同时匹配两者。documents 不存在、不可见或已软删：`CreateHistory` / `GetHistory` /
  `GetHistoryItems` / `TrimHistoryBySource` 返回 `ErrDocumentNotFound`；`GetHistory` 的 history id
  不存在、跨 document、不在 scope 或早于 `historySince` 返回 `ErrHistoryNotFound`；
  `ListHistory` 缺文档返回非 nil 空 `Items` + `nil`（基线 `{ items: [] }`）；
  `GetLatestHistory` 缺文档或无历史返回 `(nil, nil)`（基线 model 返回 `undefined`）。
  数据库 /context 错误一律 `fmt.Errorf("...: %w", err)` 原样包装，绝不转成 not-found；
  nil store /nil `*sql.DB` 返回 `ErrNilDB`；未知 `save_source` 或负 `limit` 返回 `ErrInvalidInput`。
- NULL / 空数组映射：`WorkspaceID` / `OperationID` / `AgentID` 的 SQL NULL → nil 指针，空字符串原样保留；
  `EditorData` 为 jsonb，对象 → `map[string]any`、数组 → `[]any`、JSON `null` / SQL NULL → `nil`；写入
  `nil` 编码成 JSON `null`（NOT NULL jsonb，区别于 SQL NULL）；不可 JSON 序列化的值返回 `ErrInvalidInput`。
  `EditorIDs` 的 SQL NULL → nil slice，空 PostgreSQL 数组 `{}` → 非 nil 空 slice（两者在 autosave 合并时
  分别对应 `[userId]` 回退与 “空集合”）；输入统一去重并保持首见顺序，空输入写 SQL NULL。
- `CreateHistory` 对齐 `history.ts:55-148`：先校验 documents 入口；`llm_call` + 非空 `OperationID` 合并到
  同一 run 的首个版本并合并 `editor_ids`（不更新 snapshot /savedAt）；`autosave` 且
  `BreakAutosaveWindow == false` 时，若最新一行（跨 source）仍是 autosave 且与 `savedAt` 落在同一
  `floor(ms / 600000)` 10 分钟桶，则覆盖该行 `editor_data` / `editor_ids` / `saved_at`；否则插入新行，
  `id` 为 18 位 nanoid，`user_id = editorIDs[0] ?? caller`，`workspace_id` 取 store scope，随后按 source
  裁剪。`SavedAt` 为零值时用 `Now()`。
- `ListHistory` 对齐 `history.ts:211-299`：`includeCurrent` 默认 true，仅 `BeforeSavedAt == nil` 时插入
  `id="head"`（`saveSource="system"`、`savedAt` 取 document.updated\_at）；limit 默认 50、上限 100，
  含 head 时提升到至少 2；按 `(saved_at DESC, id DESC)` 排序，游标为 `(BeforeSavedAt, BeforeID)` 排他
  条件；`historySince` 只过滤历史行，不影响 head；返回项不含 `editor_data`（基线列表不取 body）。
- `GetHistory` 对齐 `history.ts:168-209`：`historyID == "head"` 返回当前文档状态，`EditorData` 仅在
  `core.IsValidEditorData` 通过时非 nil（`history.ts:32-36`）；其余按 id + document\_id + scope +
  `historySince` 查询。`GetHistoryItems` 只做 `compareDocumentHistoryItems` 所需两次读取，不做 diff。
- `TrimHistoryBySource` 对齐 `history.ts:307-341`：按 `(saved_at DESC, id DESC)` 跳过 retention limit
  （autosave/manual=20，restore/system/llm\_call=5），每次最多删一批 100 行，返回实际删除行数。

### Document query 与 FolderBreadcrumb（store H，L3-22）导出 API

```go
type DocumentQuerySortBy string
const (
    DocumentQuerySortByUpdatedAt DocumentQuerySortBy = "updatedAt" // 默认
    DocumentQuerySortByCreatedAt DocumentQuerySortBy = "createdAt"
    DocumentQuerySortByTitle     DocumentQuerySortBy = "title"
)

type DocumentQueryCreator string
const (
    DocumentQueryCreatorSelf   DocumentQueryCreator = "self"
    DocumentQueryCreatorOthers DocumentQueryCreator = "others"
)

const DefaultDocumentQueryPageSize = 9999 // 基线 pageSize 默认值

type QueryDocumentsParams struct {
    Creator                 DocumentQueryCreator // "" 不过滤；self=user_id=caller；others=user_id<>caller
    Current                 *int                 // nil → 0
    PageSize                *int                 // nil → 9999
    Offset                  *int                 // 非 nil 时优先于 Current*PageSize
    ParentID                Optional[*string]    // 未设置=不过滤；Set(nil)=root；Set(non-empty)=直接子节点；Set("")=不过滤
    FileTypes               []string
    Keyword                 string // trim + ILIKE 子串；%、_、\ 按字面量转义
    SortBy                  DocumentQuerySortBy
    SourceTypes             []string // 空 → NOT IN ('agent','agent-signal')
    StandaloneOnly          bool
    ExcludeKnowledgeBaseIDs []string
}

type QueryDocumentsResult struct {
    Items []*DocumentRecord // 基线 summary 投影；无结果时非 nil 空切片
    Total int64             // 过滤后、limit/offset 之前的总数
}

func (s *DocumentStore) QueryDocuments(ctx context.Context, params QueryDocumentsParams) (QueryDocumentsResult, error)

type FolderBreadcrumbItem struct {
    ID   string
    Name string // title || filename || "Untitled"
    Slug string // slug || id
}

func (s *DocumentStore) FolderBreadcrumb(ctx context.Context, slugOrID string) ([]FolderBreadcrumbItem, error)
```

约定：

- `QueryDocuments` 始终套用 store 的 `readScope`（workspace/personal + visibility + `is_deleted IS NOT TRUE`
  - ordinary 文档 / 文件 `agentShare` provenance），**不**受 `DocumentStoreOptions.IncludeTrashed` 影响，
    与基线 `DocumentModel.query` 一致。personal/workspace、跨用户、跨 workspace、他人 private、trashed、
    agentShare provenance 的隔离与 `FindByID` / `FindBySlug` 一致。
- 返回项使用基线 `query` 的精确 SELECT 子集：`id, title, file_type, filename, metadata, source_type,
source, file_id, user_id, client_id, accessed_at, created_at, updated_at, parent_id, slug,
total_char_count, total_line_count, visibility, workspace_id`；`content` / `editor_data` / `pages`
  恒为 nil，基线未 SELECT 的列（`knowledge_base_id`、`description`、`created_by_agent_id`、
  `is_deleted`、`deleted_at`）保持零值。需要完整行时用 `FindByIDFull` / `FindBySlug`。
- 过滤逐项对齐基线：`Keyword` trim 后转义 `\`、`%`、`_` 再做 `title ILIKE '%...%'`；`ParentID`
  未设置 / 空串不过滤、`Set(nil)` → `parent_id IS NULL`、非空 → `parent_id = $n`；`FileTypes` /
  `SourceTypes` 非空走 `IN`，`SourceTypes` 为空走 `NOT IN ('agent','agent-signal')`；
  `StandaloneOnly` 要求 `knowledge_base_id IS NULL` 且 `file_id IS NULL OR file_id NOT IN
(SELECT file_id FROM knowledge_base_files)`；`ExcludeKnowledgeBaseIDs` 同时排除
  `knowledge_base_id IN (...)` 与 `file_id IN (SELECT file_id FROM knowledge_base_files WHERE
knowledge_base_id IN (...))`，在 SQL 内过滤以保证分页与 total 正确；`Creator` 的 `self` / `others`
  比较 `user_id` 与 store 的 `UserID`。
- 排序对齐基线：`updatedAt`（默认）/ `createdAt` 为 `DESC, id ASC`；`title` 为
  `title ASC, updated_at DESC, id ASC`。分页 `LIMIT pageSize OFFSET offset`，`offset` 默认
  `current * pageSize`，显式 `Offset` 优先；`pageSize = 0` 保留 total 但返回空 items；越界 offset
  返回非 nil 空切片。`Total` 使用同一 WHERE 的 `count(id)`。
- `FolderBreadcrumb` 解析顺序为 `findBySlug(slugOrID) ?? findById(slugOrID)`（两者均套 `readScope`），
  返回 **root → ... → current（含当前文档）** 的链，元素为 `{ID, Name, Slug}`，`Name` 回退
  `title → filename → "Untitled"`，`Slug` 回退 `slug → id`。链上每一节点都重新套用 `readScope`：
  起始文档不存在 / 不可见 / 已软删 /agentShare provenance 返回**非 nil 空切片 + nil error**；某个父节点
  不可见 / 已软删 / 跨 workspace / 带 provenance 时链在该父节点前停止（与基线 `findById` 返回
  undefined 后 break 一致）。递归 CTE 使用 `depth < MaxParentWalkDepth`（512，含当前文档共最多 512
  节点）与 `path` 数组环保护；深度截断保留离当前最近的 512 个节点，`IsAncestorOf` 的无作用域 CTE
  语义保持不变。`IncludeTrashed` 同样不影响 `FolderBreadcrumb`（基线 router 使用默认 readScope）。
- nil store / nil `*sql.DB` 返回 `ErrNilDB`；未知 `SortBy` / `Creator` 或负数 `Current` / `PageSize` /
  `Offset` 返回 `ErrInvalidInput`（`errors.Is` 可匹配）；数据库 / 上下文错误用 `%w` 包装，保留
  `context.Canceled` / `context.DeadlineExceeded`，绝不转成 not-found。所有 SQL 参数化，未新增 sqlc 生成物。

### ChunkStore / EmbeddingStore（L3-24）导出 API

```go
const (
    ChunkInsertBatchSize       = 500   // 基线 INSERT_BATCH_SIZE
    ChunkFilePageSize          = 20    // 基线 findByFileId 固定 page size
    EmbeddingVectorDimensions  = 1024  // schema vector(1024)
    EmbeddingInsertBatchSize   = 500
)

type ChunkStoreOptions struct {
    UserID      string
    WorkspaceID *string // nil 或空白 = personal；非空按基线 trim
    Clock       func() time.Time // nil → time.Now
}

type ChunkInput struct {
    ID                    string
    Text, Abstract        *string
    Metadata              map[string]any
    Index                 *int
    Type, ClientID        *string
}

type ChunkRecord struct {
    ID          string
    Text        *string
    Abstract    *string
    Metadata    map[string]any
    Index       *int
    Type        *string
    ClientID    *string
    UserID      *string
    WorkspaceID *string
    AccessedAt, CreatedAt, UpdatedAt time.Time
}

type FileChunkRecord struct {
    ChunkRecord
    PageNumber any // metadata?.pageNumber；缺失 / SQL NULL → nil
}

type ChunkTextRecord struct { ID, Text string }
type FileChunkCount struct { ID string; Count int64 }

type DocumentChunkInput struct {
    Chunk     ChunkInput
    PageIndex *int
}
type DocumentChunkRecord struct {
    ChunkRecord
    DocumentID string
    PageIndex  *int
}

type UnstructuredChunkInput struct {
    ID       string
    Text, Type, ParentID, CompositeID, ClientID, FileID *string
    Metadata map[string]any
    Index    *int
}
type UnstructuredChunkRecord struct {
    ID       string
    Text, Type, ParentID, CompositeID, ClientID, UserID, WorkspaceID, FileID *string
    Metadata map[string]any
    Index    *int
    AccessedAt, CreatedAt, UpdatedAt time.Time
}

func NewChunkStore(db *sql.DB, opts ChunkStoreOptions) *ChunkStore
func (s *ChunkStore) BulkCreate(ctx context.Context, inputs []ChunkInput, fileID string) ([]ChunkRecord, error)
func (s *ChunkStore) BulkCreateUnstructuredChunks(ctx context.Context, inputs []UnstructuredChunkInput) ([]UnstructuredChunkRecord, error)
func (s *ChunkStore) BulkCreateDocumentChunks(ctx context.Context, documentID string, inputs []DocumentChunkInput) ([]ChunkRecord, error)
func (s *ChunkStore) FindByID(ctx context.Context, id string) (*ChunkRecord, error)
func (s *ChunkStore) FindByFileID(ctx context.Context, fileID string, page int) ([]FileChunkRecord, error)
func (s *ChunkStore) GetChunksTextByFileID(ctx context.Context, fileID string) ([]ChunkTextRecord, error)
func (s *ChunkStore) CountByFileIDs(ctx context.Context, fileIDs []string) ([]FileChunkCount, error)
func (s *ChunkStore) CountByFileID(ctx context.Context, fileID string) (int64, error)
func (s *ChunkStore) FindByDocumentID(ctx context.Context, documentID string) ([]DocumentChunkRecord, error)
func (s *ChunkStore) FindByKnowledgeBaseID(ctx context.Context, knowledgeBaseID string) ([]ChunkRecord, error)
func (s *ChunkStore) Delete(ctx context.Context, id string) (int64, error)
func (s *ChunkStore) DeleteByFileID(ctx context.Context, fileID string) (int64, error)
func (s *ChunkStore) DeleteByDocumentID(ctx context.Context, documentID string) (int64, error)
func (s *ChunkStore) ReplaceByFileID(ctx context.Context, fileID string, inputs []ChunkInput) ([]ChunkRecord, error)
func (s *ChunkStore) ReplaceByDocumentID(ctx context.Context, documentID string, inputs []DocumentChunkInput) ([]ChunkRecord, error)
func (s *ChunkStore) DeleteOrphanChunks(ctx context.Context) (int64, error)

type EmbeddingStoreOptions struct {
    UserID      string
    WorkspaceID *string
}
type EmbeddingInput struct {
    ID         string
    ChunkID    *string
    Embeddings []float32 // nil → SQL NULL；非 nil 必须 1024 个有限 float32
    Model      *string
    ClientID   *string
}
type EmbeddingRecord struct {
    ID          string
    ChunkID     *string
    Embeddings  []float32 // SQL NULL → nil
    Model       *string
    UserID      *string
    ClientID    *string
    WorkspaceID *string
}

func NewEmbeddingStore(db *sql.DB, opts EmbeddingStoreOptions) *EmbeddingStore
func (s *EmbeddingStore) Create(ctx context.Context, input EmbeddingInput) (string, error)
func (s *EmbeddingStore) BulkCreate(ctx context.Context, inputs []EmbeddingInput) (int64, error)
func (s *EmbeddingStore) Delete(ctx context.Context, id string) (int64, error)
func (s *EmbeddingStore) Query(ctx context.Context) ([]EmbeddingRecord, error)
func (s *EmbeddingStore) FindByID(ctx context.Context, id string) (*EmbeddingRecord, error)
func (s *EmbeddingStore) CountUsage(ctx context.Context) (int, error)
func (s *EmbeddingStore) FindByChunkID(ctx context.Context, chunkID string) (*EmbeddingRecord, error)
func (s *EmbeddingStore) FindByFileID(ctx context.Context, fileID string) ([]EmbeddingRecord, error)
func (s *EmbeddingStore) DeleteByChunkID(ctx context.Context, chunkID string) (int64, error)
func (s *EmbeddingStore) DeleteByFileID(ctx context.Context, fileID string) (int64, error)
```

约定：

- **scope**：两个 store 与既有 `readScope` 同构，但 `chunks` / `file_chunks` / `document_chunks` /
  `embeddings` 都没有 visibility 列。personal 匹配
  `user_id = caller AND workspace_id IS NULL`；workspace 只匹配 `workspace_id = ws`（同 workspace 成员
  共享）；空白 workspace 归一 personal、非空 trim。`UserID` / `WorkspaceID` **始终**写 store options
  的值，不接受输入覆盖；`BulkCreateUnstructuredChunks` 也移除了基线允许的单行 `workspaceId` 覆盖。
- **chunk 写入**：`BulkCreate` 在一个事务里按 `ChunkInsertBatchSize` 分条 `INSERT`，同时写
  `file_chunks`；输入为空直接返回非 nil 空切片、不查库。ID 为空时在 Go 侧生成 UUID，显式 ID 原样保留
  （非法 UUID 由 PostgreSQL 拒绝并映射为 `WriteErrorInvalidInput`）。返回切片保持输入顺序；任一 batch /
  `file_chunks` 写入失败回滚整个事务。`Clock` 控制 `chunks` 的 `accessed_at` / `created_at` /
  `updated_at` 以及 `file_chunks` / `document_chunks` / `unstructured_chunks` 的 `created_at`。
- **NULL / JSON**：`Text` / `Abstract` / `Type` / `ClientID` / `UserID` / `WorkspaceID` 用 `*string`
  保留 SQL NULL 与空串；`Metadata` 只把 jsonb 对象解码为 `map[string]any`，SQL NULL / JSON null /
  非对象得到 nil map，`nil map` 写 SQL NULL、空 map 写 `{}`。chunk 的 `index` 用 `*int` 区分 NULL 与 0。
- **文件查询**：`FindByFileID(fileID, page)` 对齐基线：`LIMIT 20 OFFSET page*20`、按 `chunks.index ASC`
  排序，并加 `chunks.id` 作为确定性 tie-breaker；负数 page 返回 `WriteErrorInvalidInput`。与基线一样
  只套 `chunks` 与 `file_chunks` scope，**不** join `files`，所以软删文件的既有链接在硬删清理前仍会
  返回（见 §7 缺口与差异）。`GetChunksTextByFileID` 对 `Table` 保留
  `text\n\ncontent in Table html is below:\ntext_as_html\n` 后缀，空文本过滤；`CountByFileID` /
  `CountByFileIDs` 只统计 `file_chunks`，空输入不查库，`CountByFileIDs` 按输入顺序去重并省略缺失 id。
- **document /knowledgeBase 查询（扩展）**：基线 `ChunkModel` 没有这些方法，但真实 schema 有
  `document_chunks` 且 `knowledge_base_files` / `documents.knowledge_base_id` 可关联到 KB。
  `FindByDocumentID` join `documents`，要求文档在 store scope 可见且 `is_deleted IS NOT TRUE`；
  `FindByKnowledgeBaseID` 先校验 KB 在 scope 可见且未软删，再合并
  `knowledge_base_files → file_chunks`（`files` 也套 scope + visibility + 未软删）与
  `documents.knowledge_base_id → document_chunks`（`documents` 套 scope + visibility + 未软删）并按
  chunk id 去重。`BulkCreateDocumentChunks` 与两个 Replace 方法对文档关联同事务写入；
  父文件 / 文档的存在性与 UUID / 长度由 PostgreSQL FK / 类型约束检查（不额外在 store 做父节点权限校验）。
- **删除 / 替换**：`Delete` / `DeleteByFileID` / `DeleteByDocumentID` 都是 scope 内硬删，依赖
  FK `ON DELETE CASCADE` 清理 `file_chunks` / `document_chunks` / `embeddings` / 子
  `unstructured_chunks`；缺失或越权返回 `(0, nil)`，与基线 `delete` 一致。`ReplaceByFileID` /
  `ReplaceByDocumentID` 在单事务中先删旧 chunk 再插入新 chunk + link，任一步失败全部回滚。
  `DeleteOrphanChunks` 只删除 caller scope 内既无 `file_chunks` 也无 `document_chunks` 链接的 chunk
  （基线为全局且只看 `file_chunks`，见差异）。
- **embedding**：`Create` 返回 UUID；`BulkCreate` 对齐基线 `ON CONFLICT (chunk_id) DO NOTHING` 并返回
  实际插入行数（空输入不查库；跨 batch 在一个事务内）；`Delete` / `Query` / `FindByID` / `CountUsage`
  与 `EmbeddingModel` 的导出方法对齐；`FindByChunkID` / `FindByFileID` / `DeleteByChunkID` /
  `DeleteByFileID` 是绑定真实关联表的扩展。`Embeddings` 使用 `float32` 与 pgvector 单精度一致：
  nil 写 SQL NULL；非 nil 必须恰好 1024 个有限值（NaN/Inf 拒绝），PG 列 `vector(1024)` 与 Go 校验双重
  约束；读取时 `embeddings::text` 解析回 1024 个 `float32`，NULL 保持 nil。
- **错误**：nil store / nil `*sql.DB` 全部返回 `ErrNilDB`；读路径的数据库 /context 错误用 `%w` 包装，
  `errors.Is` 可匹配 `context.Canceled` / `context.DeadlineExceeded`，绝不伪装成 not-found；写路径统一
  经 `mapWriteError` 归类为 `*WriteError`（`23505` → Conflict、`23503` → Reference、`23502` / `23514` /
  `22001` / `22P02` 等 → InvalidInput、context 原样传播）。`FindByID` 对缺失 / 越权返回 `(nil, nil)`；
  `Delete` 对缺失 / 越权返回 `(0, nil)`。

## 2. 作用域 / 可见性 / 软删除映射

基线：`DocumentModel.ownership` / `readScope`（`packages/database/src/models/document.ts:139-153`）、
`buildWorkspaceWhere` / `buildScopeWhere` / `normalizeWorkspaceId`
（`packages/database/src/utils/workspace.ts:88-176`）、`notTrashed`
（`packages/database/src/utils/softDelete.ts:20`）、`TRASH_AWARE_TABLES`（包含 `documents`，
`workspace.ts:20-45`）。

| 输入                                               | 基线语义                                                                                                                          | 本层 SQL                                                                                  |
| -------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `WorkspaceID == nil` 或去空白后为空（personal）    | `user_id = caller AND workspace_id IS NULL`（visibility 被忽略）                                                                  | `user_id = $n AND workspace_id IS NULL`（`CallerAgentVisibility` 在 personal 模式不生效） |
| workspace，普通调用者                              | `workspace_id = ws AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private','owner') AND user_id = caller))` | 同左，参数化 `$n` / `$n+1`                                                                |
| workspace，`CallerAgentVisibility == "public"`     | `workspace_id = ws AND (visibility IS NULL OR visibility = 'public')`                                                             | 同左；只压紧，不检查 `user_id`                                                            |
| `CallerAgentVisibility` 为 `"private"` / 空 / 其它 | 不收紧，走标准过滤（基线只精确判断 `'public'`）                                                                                   | 同左                                                                                      |
| 软删除（默认）                                     | `is_deleted IS NOT TRUE`：`NULL` / `false` 可见，`true` 不可见                                                                    | 同左；`IncludeTrashed` / `FindByIDWithTrashed` 时去掉该谓词                               |
| 非空 `WorkspaceID`                                 | `normalizeWorkspaceId` 做 `trim`；空白视为 personal                                                                               | `strings.TrimSpace` 后按空 / 非空分派                                                     |

说明：

- `db/schema.sql` 中 `documents.visibility` 为 `TEXT DEFAULT 'public' NOT NULL`，当前 schema 无法插入
  NULL；SQL 仍保留 `visibility IS NULL` 分支以对齐基线对历史行的兼容。真实 PG 测试通过临时
  `DROP NOT NULL` 验证该分支后恢复约束。
- `owner` 虽然不在 Drizzle 的 `enum(['private','public'])` 中，但基线 `buildScopeWhere` 将其视为
  creator-scoped；本层原样处理并用测试锁定。
- 个人 / 团队隔离完全由 `workspace_id` 匹配判断，与基线一致（不检查 workspace 成员关系；成员权限由上层
  身份 / 资源权限决定）。

## 3. 普通访问作用域（`ordinaryDocumentAccessScope`）

基线 `DocumentModel.readScope` 额外叠加：

- `documentMatchesAccessScope(documents.metadata, ordinaryDocumentAccessScope)`
  → `notAgentShareDocument(metadata)` =
  `NOT COALESCE(metadata ? 'agentShare', false)`（`documentVisibility.ts:6-20`）。
- `notAgentShareFileReference(documents.fileId)`
  → `NOT EXISTS (SELECT 1 FROM files WHERE files.id = documents.file_id AND COALESCE(files.metadata ? 'agentShare', false))`
  （`fileVisibility.ts:38-61`）。

本层 SQL 逐字映射两者：

```sql
NOT COALESCE(metadata ? 'agentShare', false)
AND NOT EXISTS (
  SELECT 1 FROM files
  WHERE files.id = documents.file_id
    AND COALESCE(files.metadata ? 'agentShare', false)
)
```

要点（均已用真实 PG 测试验证）：

- 只看 **key 是否存在**（`?` 运算符），`{"agentShare": null}`、`{"agentShare": false}` 也被排除；
  嵌套键（`{"nested":{"agentShare":...}}`）不排除；`metadata IS NULL` 与 JSON `null` 不排除。
- 文件侧子查询只按 `files.id = documents.file_id` 关联，与基线一样**不**对 `files` 行做 workspace /user
  过滤；因此引用 “他人 workspace 文件且该文件带 agentShare provenance” 的文档同样被排除。
- 过滤在 personal 与 workspace 模式、以及 `IncludeTrashed` 下都生效（provenance 不是回收站状态）。
- LOBE-753 已实现基线 `DocumentAccessScope` 的 `agentShare` 变体（`shareId`/`topicId`/`visitorUserId`
  三元组匹配，`documentVisibility.ts:10-20`）：`DocumentStoreOptions.DocumentAccessScope` 选择作用域，
  文档 `readScope` 与 `QueryDocuments`/`FolderBreadcrumb`/`FindBySlug`/`FindBySource`/`FindByIDs`/
  `Create`/`Update`/`Delete` 全部套用，`scopeMetadata` 在 agentShare 下注入服务端 provenance；
  `FindByFileID` 接受 `core.FileAccessScope` ordinary/agentShare 变体。ordinary 行为保持不变。

## 4. 父链递归 CTE 与 depth 512

基线：`DocumentModel.isAncestorOf`（`document.ts:399-423`）、`isFileOnParentChain`
（`document.ts:425-443`）、`MAX_DOCUMENT_PARENT_WALK_DEPTH = 512`（`document.ts:65`）。

本层 SQL 与基线逐行等价：

```sql
WITH RECURSIVE ancestors (id, parent_id, depth) AS (
  SELECT documents.id, documents.parent_id, 1
  FROM documents
  WHERE documents.id = $1            -- nodeID
  UNION ALL
  SELECT documents.id, documents.parent_id, ancestors.depth + 1
  FROM documents
  JOIN ancestors ON documents.id = ancestors.parent_id
  WHERE ancestors.depth < 512
)
SELECT 1 AS found FROM ancestors WHERE ancestors.id = $2 LIMIT 1   -- ancestorID
```

`IsFileOnParentChain` 同构，额外携带 `file_id` 并把最终谓词换成 `ancestors.file_id = $2`。

- 起点 `nodeID` 为 depth 1，计入自身（self 算祖先 / 自身 page 命中）。
- depth 1..512 共 512 个节点被访问，即最多向上走 511 跳：512 节点链中 `depth_001` 是
  `depth_512` 的祖先，`depth_000` 不是。
- 环（`a→b→a` 或自指）在第 512 层被截断，查询会在有限步数内返回，不会挂起。
- 参数全部绑定（`$1` / `$2`），支持 `context.Context` 取消 / 超时（pgx 发送取消请求，阻塞中的查询可被
  及时中止；见测试）。
- **与基线一致，CTE 不加 workspace /visibility/provenance/trash 过滤**，只沿 `parent_id` /
  `file_id` 走链。`AssertValidDocumentParent` 先通过带作用域的 `FindByID` 验证父节点，再调用
  `IsAncestorOf`；`AssertValidFileParent` 在基线中同样不预查父节点。真实 PG 测试
  `TestParentWalkMatchesBaselineUnscopedSemantics` 明确锁定了 “跨 workspace / 已删除行仍在链上” 的基线
  行为。若后续要收紧，必须先作为差异评审，不能静默改变。

## 5. SQL 访问方式与安全

采用直接 `database/sql` + 参数化 SQL（`*sql.DB`，生产用 pgx v5 stdlib 驱动；测试同仓库其它 store 用
`pgx/v5/stdlib`），**不引入 sqlc 生成物**，原因：

- 本层只读且查询集很小（单条查找、批量查找、两条递归 CTE）；`FindByIDs` 需要可变长度 `IN` 占位符，
  `IncludeTrashed` /personal/workspace/public-agent 分派也只需 3 个固定作用域片段。
- 复用 sqlc 会为 `db/schema.sql` 全量 268 张表再生成一份约 4,600 行的 `models.go`，而本层不需要表模型；
  手写扫描也便于精确控制 NULL / 三值布尔 /jsonb/ 时间戳映射。
- SQL 字符串中只拼接固定片段与整数占位符编号（`$n`）；`UserID`、`WorkspaceID`、文档 id、`includeTrashed`
  全部作为 bind 参数传入。`TestDocumentStoreSQLInjectionAndSpecialCharacters` 验证含 `'`、`--`、`$1`、
  `%`、`_`、换行和 Unicode 的 id/workspace 不会改变查询结构，也不会泄露其它行。
- 每次调用使用 `QueryContext` / `QueryRowContext`，`context` 取消 / 超时生效；`FindByIDs` 的行游标由
  `defer rows.Close()` 关闭，错误路径同样释放连接。pgx 默认 `QueryExecModeCacheStatement` 会在每条连接
  上缓存并复用 prepared statement；`TestDocumentStorePreparedStatementReuse` 在单连接池上确认
  `pg_prepared_statements` 非空，连接池调用后 `InUse == 0`。

## 5.1 KnowledgeBase 读模型基线映射（L3-10）

基线：`KnowledgeBaseModel`（`packages/database/src/models/knowledgeBase.ts`）、
`isUserKnowledgeBase`（`packages/database/src/utils/knowledgeBaseType.ts:15-19`）、
`buildWorkspaceWhere` / `buildScopeWhere` / `normalizeWorkspaceId`
（`packages/database/src/utils/workspace.ts:88-178`）、`notTrashed`
（`packages/database/src/utils/softDelete.ts:20`）、`TRASH_AWARE_TABLES`（含 `knowledge_bases`，
`workspace.ts:20-45`）、schema（`packages/database/src/schemas/file.ts:342-435`，
`db/schema.sql:3093-3123`）。

| 方法                   | 基线行为（file:line）                                                                                                                                                                                            | 本层实现                                                                                                                                                                                                              |
| ---------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 构造 /ownership        | `new KnowledgeBaseModel(db, userId, workspaceId?)`（`knowledgeBase.ts:16-20`），`ownership`（`:22-26`）                                                                                                          | `NewKnowledgeBaseStore`；`normalizeWorkspaceId` trim，空白→personal；`ownership` 统一附加 `is_deleted IS NOT TRUE`（`knowledge_bases` 在 `TRASH_AWARE_TABLES`）                                                       |
| `FindByID`             | `findById`（`:235-239`）：`id = ? AND ownership(callerAgentVisibility)`；不套 `isUserKnowledgeBase()`                                                                                                            | 同左；含回收站过滤；专用库可按 id 读取；不存在 / 不可见 / 已删除返回 `(nil, nil)`；可选参数非空时覆盖默认 `CallerAgentVisibility`                                                                                     |
| `Query`                | `query`（`:203-233`）：`ownership(callerAgentVisibility) AND isUserKnowledgeBase() [AND visibility = ?]`，`ORDER BY updated_at DESC`，无 pagination/limit/keyword                                                | 同左；`isUserKnowledgeBase` 为 `type IS NULL OR type NOT IN ('agent','project')`；`Visibility` 非空才过滤；返回所有匹配行；无发明字段                                                                                 |
| `CountFileUsage`       | `countFileUsage`（`:241-257`）：`SUM(files.size)` from `knowledge_base_files INNER JOIN files`，where `knowledge_base_files.knowledge_base_id = ? AND buildWorkspaceWhere(scope, knowledge_base_files)`          | 同左；作用域只套 `knowledge_base_files`（无 visibility 列：workspace 仅按 `workspace_id`，personal 按 `user_id` + `workspace_id IS NULL`）；不按 `files.is_deleted` 或 `files.workspace_id` 过滤；无行 / 不存在返回 0 |
| `HasForeignLinkedRows` | `hasForeignLinkedRows`（`:423-449`）：按 kb id 取全部 link file ids（无作用域 / 回收站过滤）→ `files.user_id <> caller` 或 `documents.user_id <> caller`（`knowledge_base_id = id OR file_id IN link file ids`） | 同左，合并为一条 `EXISTS OR EXISTS` 参数化查询；不做 workspace/visibility/soft-delete 过滤；调用者参照为 store `UserID`                                                                                               |
| `FindExclusiveFileIDs` | `findExclusiveFileIds`（`:683-717`）：先取作用域内本 KB 的 file ids，再在作用域内按 `file_id` 统计 `knowledge_base_files` 行数 `count(knowledge_base_id) = 1`                                                    | 同左，`GROUP BY file_id HAVING count(*) = 1` 单查询；只以 `knowledge_base_files` 为准，不读取 documents；跨 workspace 的 link 不计入当前 workspace 统计；结果无序（基线无 `ORDER BY`）                                |

规则细节：

- **workspace/personal 作用域**（`workspace.ts:142-178`）：`WorkspaceID` 为空 / 空白 → personal：
  `user_id = caller AND workspace_id IS NULL`（忽略 visibility 与 `callerAgentVisibility`）；
  workspace 标准过滤：`workspace_id = ws AND (visibility IS NULL OR visibility = 'public' OR
(visibility IN ('private','owner') AND user_id = caller))`；`CallerAgentVisibility == "public"`
  收紧为 `workspace_id = ws AND (visibility IS NULL OR visibility = 'public')`。`private` / 空值 / 其它值
  保持标准过滤。
- **软删除**（`softDelete.ts:20`）：`is_deleted IS NOT TRUE`；`is_deleted` 为 NULL 或 false 可见，仅 true
  隐藏；仅 `deleted_at` 非空不隐藏。`knowledge_bases` 在 `TRASH_AWARE_TABLES`（`workspace.ts:34`），
  `FindByID`/`Query` 均生效。`knowledge_base_files` 不在该集合，因此 usage /exclusive 查询无回收站过滤。
- **专用 vs 用户知识库**：`isUserKnowledgeBase()`（`knowledgeBaseType.ts:15-19`）只用于 `Query`；
  排除 `type IN ('agent','project')`，保留 NULL 和其它 type（如 `custom`）。
- **`CountFileUsage` / `FindExclusiveFileIDs` 的链接作用域**：`knowledge_base_files` 没有
  `visibility` 列，`buildWorkspaceWhere` 在 workspace 模式仅匹配 `workspace_id`（不按 link `user_id`），
  personal 模式匹配 `user_id` + `workspace_id IS NULL`。`FindExclusiveFileIDs` 的独占性是在调用者作用域内
  统计：其他作用域 /workspace 的 link 不参与当前计数。
- **`HasForeignLinkedRows` 无作用域过滤**：基线直接按 `knowledge_base_id` 读取 `knowledge_base_files`、
  `files`、`documents`，本层逐字保留，不额外收紧。
- **参数化与连接**：全部值经 `$n` bind；SQL 只拼接固定片段、固定列名与整数占位符编号；`FindByID`/`Query`
  复用 §5 的 scope 片段生成器（仅将固定列名参数化版本用于 `knowledge_base_files`）。未新增 sqlc 生成物。

## 5.2 Document 写入与补充读基线映射（L3-12）

基线：`packages/database/src/models/document.ts`（`DocumentModel`）、
`packages/database/src/schemas/file.ts:34-37,105-215`（`nextDocumentUpdatedAt`、
`DOCUMENT_FOLDER_TYPE`、schema）、`packages/database/src/utils/workspace.ts:136-208`
（`normalizeWorkspaceId` / `buildScopeWhere` / `buildWorkspacePayload`）、
`packages/types/src/document/access.ts:19-38`（`stripAgentShareDocumentProvenance`）、
`packages/database/src/utils/fileBackedPlaceholder.ts:30-35`（`notFileBackedPlaceholder`）、
`packages/database/src/utils/fileVisibility.ts:38-56`（`fileReferenceMatchesAccessScope`）、
`packages/database/src/utils/idGenerator.ts:62-81`（`idGenerator` / `randomSlug`）。

| 方法（本层）           | 基线（file:line）     | 等价语义                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ---------------------- | --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `FindOrCreateFolder`   | `document.ts:168-191` | `readScope` + `file_type='custom/folder'` + `filename=name` + `parent_id` 精确匹配（`nil`/ 空串→`IS NULL`），`LIMIT 1`；未命中则 `Create` 文件夹 payload：`content=''`、`file_type='custom/folder'`、`filename=title=name`、`parent_id`、`source=''`、`source_type='api'`、counts 0。命中已存在（含 workspace 他人 public）直接返回。                                                                                                                |
| `Create`               | `document.ts:195-217` | `userId` / `workspace_id` 固定取 store scope（空白 workspace→personal/NULL）；未传 `visibility` 时落 schema 默认 `'public'`；`metadata` 去顶层 `agentShare`；`id` 空→`docs_<16>`（`idGenerator('documents',16)`）；`slug` 未提供→生成 3 段连字符 slug，显式 NULL 写 NULL；`INSERT ... RETURNING` 只取 summary 列，`content` / `editor_data` / `pages` 由入参回填。                                                                                   |
| `Update`               | `document.ts:551-566` | `readScope` + `id`；**忽略** `visibility` 与调用方 `updatedAt`；`metadata` 存在时同样去 `agentShare`；`updated_at` 固定为 `GREATEST(date_trunc('milliseconds', clock_timestamp()), documents.updated_at + interval '1 millisecond')`（`nextDocumentUpdatedAt`，`schemas/file.ts:34-35`），并发写得到严格递增版本；无匹配行返回 `(nil, nil)`（基线返回 `undefined`）。                                                                                |
| `SyncFromFile`         | `document.ts:577-611` | `name` 同时写 `title` / `filename`；`parent_id` 可移动或置 NULL；空 patch 不写库返回空切片；`readScope` + `file_id` + `NOT EXISTS (agent_documents WHERE document_id=documents.id AND created_at=documents.created_at)`；`updated_at` 用 `nextDocumentUpdatedAt`；返回更新 id。                                                                                                                                                                      |
| `Delete` / `DeleteAll` | `document.ts:222-228` | 基线是**硬 DELETE**（不写 `is_deleted`），不是软删；`readScope` 作用于 `documents`（含 `is_deleted IS NOT TRUE` 与 ordinary provenance），因此已回收行不会被此路径删除；外键 `ON DELETE CASCADE` / `SET NULL` 由 PostgreSQL 执行；返回受影响行数。                                                                                                                                                                                                   |
| `FindBySlug`           | `document.ts:518-523` | `readScope` + `slug`，`LIMIT 1`；返回完整行（含 body 列）；无匹配 `(nil, nil)`。                                                                                                                                                                                                                                                                                                                                                                     |
| `FindBySource`         | `document.ts:537-548` | `readScope` + `source` + `source_type`，`LIMIT 1`；只查 `id, content`（`DocumentSourceRecord`，SQL NULL→nil）。                                                                                                                                                                                                                                                                                                                                      |
| `FindByFileID`         | `document.ts:494-515` | `ownership`（workspace/visibility + `is_deleted IS NOT TRUE`，**不含**文档 metadata 的 `agentShare` 排除）+ `file_id` + `notFileBackedPlaceholder` + `fileReferenceMatchesAccessScope(ordinary)`，`ORDER BY created_at ASC, id ASC LIMIT 1`。跳过 `source_type='file' AND file_id IS NOT NULL AND COALESCE(content,'')='' AND file_type IS DISTINCT FROM 'custom/document'` 的占位行；文件 metadata 带 `agentShare`（任意值，含 null/false）时排除。 |

关键点：

- **scope / visibility**：写路径复用 §2 的 `readScope`（`ownership` + `is_deleted IS NOT TRUE` +
  ordinary document/file provenance）。workspace 成员可写 / 删彼此 public 行（基线如此，不额外加 owner
  限制）；他人 private/owner、跨 workspace、已回收、agent-share provenance 一律不可见。personal 模式
  忽略 visibility。`CallerAgentVisibility=public` 进一步隐藏自己的 private 行。
- **workspace visibility 默认**：`Create` 未提供 `Visibility` 时显式写 `'public'`（等价 schema 默认）；
  显式值（含 personal 模式）按入参存储，读取时 personal 忽略该列。`buildWorkspacePayload` 的
  `userId` / `workspaceId` 覆盖与 `normalizeWorkspaceId` trim / 空白→NULL 语义由 store scope 提供。
- **scopeMetadata**：ordinary 作用域做 `stripAgentShareDocumentProvenance`：对象 metadata 浅拷贝后
  删除顶层 `agentShare`，不修改调用方 map；嵌套 `agentShare` 保留；仅含 `agentShare` 的对象得到 `{}`；
  `nil` metadata 保持 SQL NULL。agentShare 作用域在剥离后注入 `agentShare: {shareId, topicId,
  visitorUserId}`（`nil` metadata 变为仅含 provenance 的对象），与基线 `DocumentModel.scopeMetadata`
  一致。
- **updatedAt 单调**：`Update` 与 `SyncFromFile` 均使用 DB 时钟的 `nextDocumentUpdatedAt`，而不是 Go
  时钟，避免应用与数据库时钟偏差；同一毫秒内的连续写由 `updated_at + 1ms` 保证严格递增。
- **sync 的 agent 绑定排除**：`agent_documents` 与文档同一事务（`defaultNow()` 固定）创建时
  `created_at` 相等，视为 agent 自有副本，不同步；后续 `associateDocument`（不同 `created_at`）不排除，
  继续跟随文件。精确比较 `timestamptz`。
- **删除语义**：`documents` 虽有 `is_deleted` / `deleted_at`，但基线 `DocumentModel.delete` /
  `deleteAll` 使用 Drizzle `.delete()` 硬删；本实现保持一致，不发明回收站写行为。readScope 的
  `is_deleted IS NOT TRUE` 使得已软删行不被这两个方法触碰。
- **错误映射**：写路径的 PostgreSQL 错误按 SQLSTATE 分类为 `WriteError`：`23505`/`23P01`→conflict、
  `23503`→missing reference、`23502`/`23514`/`220xx`→invalid input，其余→database failure；
  `Error()` 只含操作名、分类、SQLSTATE、约束名（可结构化读取），不含 SQL 文本、参数值或驱动原文；
  `Cause()` 供诊断。context 取消 / 超时原样 `%w` 传播。
- **SQL / 连接**：全部写 SQL 参数化（固定列名 + `$n`）；`FindOrCreateFolder` 与基线一样是先查后插的
  两条语句（并发同名创建可能产生重复行，基线无唯一约束；不发明 upsert）；无事务跨语句、无连接泄漏；
  `SyncFromFile` 的 `RETURNING id` 游标 `defer Close`；`Delete` / `DeleteAll` 用 `ExecContext`。
- **补充读的 baseline 细微差异**：`FindBySlug` / `FindBySource` 使用完整 `readScope`（排除文档
  metadata 的 `agentShare`）；`FindByFileID` 与基线 `findByFileId` 一样只套 `ownership` + 文件侧
  `fileReferenceMatchesAccessScope(ordinary)`，**不**排除文档 metadata 的 `agentShare`（测试锁定）。
  `FindByFileID` 的多候选按 `created_at ASC, id ASC` 取最旧；占位行跳过，`custom/document` 的空结果
  仍视为有效解析缓存。

## 5.3 KnowledgeBase 写入与文件关联基线映射（L3-13）

基线：`packages/database/src/models/knowledgeBase.ts`（`KnowledgeBaseModel`）、
`packages/database/src/schemas/file.ts:350-433`（`knowledgeBases` / `knowledgeBaseFiles` schema）、
`packages/database/src/utils/workspace.ts:88-207`（`buildWorkspaceWhere` / `buildScopeWhere` /
`normalizeWorkspaceId` / `buildWorkspacePayload`）、
`packages/database/src/utils/idGenerator.ts:62-71`（`idGenerator` 默认 size 12）。

| 方法（本层）                   | 基线（file:line）                                | 等价语义                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ------------------------------ | ------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Create`                       | `knowledgeBase.ts:30-42`                         | `buildWorkspacePayload({userId, workspaceId}, params)`：`userId` 取 store，`workspace_id` personal 为 NULL /workspace 为 trim 后的值；`visibility` 空→`'public'`（显式 private 原样）；`is_public` 空→schema 默认 false；`id` 空→`kb_<12>`（`idGenerator('knowledgeBases')`，`idGenerator.ts:62-71`）；`created_at`/`updated_at`/`accessed_at` 空→`now()`；`settings` jsonb；`.returning()` 返回完整行。                                                                                                                                                                                                                                                                                                                             |
| `Update`                       | `knowledgeBase.ts:260-284`                       | `{ id, type, userId, visibility, workspaceId, ...safe }` 剥离五个字段，权限 / 作用域列不能被通用更新绕过；`{...safe, updatedAt: new Date()}` 总是刷新 `updated_at`（空 patch 也刷新）；允许 `name`/`description`/`avatar`/`clientId`/`isPublic`/`settings`/`isDeleted`/`deletedAt`/`accessedAt`/`createdAt`；`where id AND ownership()`。                                                                                                                                                                                                                                                                                                                                                                                            |
| `Delete` / `DeleteAll`         | `knowledgeBase.ts:140-146`                       | Drizzle `.delete()`：**硬删除**，不写 `is_deleted`；作用域 `ownership()` 含 `is_deleted IS NOT TRUE`，已软删行不会被此路径删除；`knowledge_base_files` FK `ON DELETE CASCADE`，`documents.knowledge_base_id` FK `ON DELETE SET NULL`（`db/schema.sql:20750-20766,19806-19810`）。返回受影响行数。                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `AddFilesToKnowledgeBase`      | `knowledgeBase.ts:44-137`                        | ① `findFirst(id AND ownership())` 不存在返回 `[]`；② `docs_` 前缀分出 documentIds /directFileIds；③ 文档按 `buildWorkspaceWhere` + `is_deleted IS NOT TRUE` 解析 `file_id`，并先把这些文档的 `knowledge_base_id` 设为 KB（即使解析结果为空）；④ `resolvedFileIds = directFileIds + mirrorFileIds`，为空返回 `[]`；⑤ workspace 模式：对 creator-owned files 设 `updated_at=now()`、`visibility=kb.visibility`，对 `id IN documentIds OR file_id IN resolvedFileIds` 且 creator-owned 的文档设 `visibility=kb.visibility`；⑥ 批量 insert `knowledge_base_files`（`user_id=caller`、`workspace_id=scope`），`.returning()` 返回行。**不去重、不跳过已存在 link、不校验直接 file scope**；重复 → 23505，缺失文件 → 23503；无跨语句事务。 |
| `RemoveFilesFromKnowledgeBase` | `knowledgeBase.ts:148-200`                       | 不查 KB ownership / 存在；`docs_` 前缀分出 documentIds /directFileIds；文档按 `buildWorkspaceWhere` + `is_deleted` 解析 `file_id` 并清除 `knowledge_base_id`（仅当 `knowledge_base_id = 目标 KB`）；resolved 为空直接返回；删除 `knowledge_base_files` 时作用域谓词作用于 link 表（`user_id/workspace_id`；workspace 仅按 `workspace_id`），条件为 `knowledge_base_id` + `file_id IN resolved`。空输入 / 全部解析为空不写库；返回删除行数。                                                                                                                                                                                                                                                                                          |
| `ownership`                    | `knowledgeBase.ts:22-25` + `workspace.ts:88-176` | 写路径复用标准 `buildWorkspaceWhere`：personal `user_id = caller AND workspace_id IS NULL`；workspace `workspace_id = ws AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private','owner') AND user_id = caller))`；`knowledge_bases`/`documents`/`files` 在 `TRASH_AWARE_TABLES` 中附加 `is_deleted IS NOT TRUE`；`knowledge_base_files` 无 visibility / 软删列，只按 `user_id`/`workspace_id`。                                                                                                                                                                                                                                                                                                               |

补充说明：

- **`docs_` 前缀判定**：与基线一样只按字符串前缀 `docs_` 区分文档 id 与直接文件 id，不查库判断是否存在。
- **逐行核对结论（对照任务提示中的假设）**：
  - **去重 / 跳过已存在 link：基线没有**。`addFilesToKnowledgeBase`（`knowledgeBase.ts:44-137`）既没有数组去重，
    也没有 `onConflictDoNothing`；`resolvedFileIds` 原样批量 insert（`126-136`），重复 id 或已存在
    `(knowledge_base_id, file_id)` 触发复合主键 `23505` → `WriteErrorConflict`，整条 INSERT 不落行。
  - **直接 file id 的 scope 过滤：基线没有**。`directFileIds`（`52-53, 56`）不经 `files` 表查询，也不校验
    user/workspace；只要文件存在即可插入 link（缺失文件由 FK `23503` 拒绝）。workspace 的 visibility
    同步只对 `eq(files.userId, this.userId)` 的行生效（`98-107`）。
  - **`docs_*` 文档过滤：存在但仅 `buildWorkspaceWhere`**。按 `documents.id IN (...)` +
    `buildWorkspaceWhere`（`58-66`；含 workspace/visibility 与 `is_deleted IS NOT TRUE`）解析
    `file_id` 并更新 `knowledge_base_id`（`74-82`）；不套 ordinary `agentShare` provenance 过滤。
  - **KB 归属校验：存在**。`findFirst(id AND ownership())`（`46-49`），不存在 / 不可见 / 已软删返回 `[]`；
    不校验 `isUserKnowledgeBase`。
  - **多 KB 共享：允许**。主键是 `(knowledge_base_id, file_id)`，同一文件可在多个 KB 各有一条 link。
  - **归属字段与返回**：每条 link 用 caller `user_id` + store `workspace_id`（`129-134`），`.returning()`
    返回完整行（`136`）；空 `resolvedFileIds` 返回 `[]`（`86-88`）。
  - **`removeFilesFromKnowledgeBase`**：空 ids / 解析为空时在 `185-187` 提前返回；删除谓词只作用在
    `knowledge_base_files` 的 `buildWorkspaceWhere`（`193-196`），**不**先查 KB 归属；文档清理仅对
    `buildWorkspaceWhere` 可见且 `knowledge_base_id = 目标 KB` 的文档（`176-180`）。
- **`docs_*` 的空 `file_id`**：文档 `knowledge_base_id` 更新发生在 `resolvedFileIds` 空判断之前，因此仅关联
  `file_id IS NULL` 的文档时返回 `[]` 但文档已指向目标 KB（基线 `knowledgeBase.ts:74-88` 顺序）。
- **workspace 可见性同步只改 creator-owned 行**：`eq(files.userId, this.userId)` /
  `eq(documents.userId, this.userId)`（基线 `knowledgeBase.ts:98-123`）；成员可以向共享 public 库添加内容，
  但不会重写他人文件 / 文档的 visibility；他人 public 文档的 `knowledge_base_id` 仍可被赋值（基线行为）。
- **无事务**：基线的 `addFilesToKnowledgeBase` 没有 `db.transaction`，本层也不发明事务；link INSERT
  失败时前面的文档更新 / 可见性同步已提交，与基线一致。
- **写路径错误**：统一经 `mapWriteError` 分类（`23505`/`23P01` → `WriteErrorConflict`、`23503` →
  `WriteErrorReference`、`23502`/`23514`/`220xx` → `WriteErrorInvalidInput`、其它 →
  `WriteErrorDatabase`），不泄露 SQL / 绑定值。

## 5.4 DocumentHistory 基线映射（L3-15）

基线：`packages/database/src/schemas/documentHistory.ts:9-44`、`db/schema.sql:2239-2250`。

| 本层（`document_history.go`）         | 基线（file:line）                                                                                                                                                                                                                                                             | 语义                                                                                                                                                                                                                                                            |
| ------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `DocumentHistoryStoreOptions` / scope | `DocumentHistoryService` constructor `apps/server/src/services/document/history.ts:43-47`、`documentsOwnership` `:49-50`、`historiesOwnership` `:52-53`、`buildWorkspaceWhere` / `buildScopeWhere` / `normalizeWorkspaceId` `packages/database/src/utils/workspace.ts:88-176` | 身份只来自 options；documents 入口按 workspace/visibility + `is_deleted IS NOT TRUE`；histories 无 visibility 列，personal 按 user + workspace NULL，workspace 仅按 workspace 匹配                                                                              |
| `CreateHistory`                       | `createHistory` `history.ts:55-148`；常量 `src/const/documentHistory.ts:3,7,9-15`；id `packages/database/src/schemas/documentHistory.ts:12-14`、`packages/database/src/utils/idGenerator.ts:5-6`                                                                              | 文档校验 `:64-72`；`mergeEditorIds` `:27-30`；llm\_call run 合并 `:76-96`；10 分钟 autosave 窗口 `:98-128`；插入字段 `:130-143`（`user_id = editorIds[0] ?? caller`、`workspace_id`、`editor_data`、`editor_ids`、`operation_id`、`agent_id`）；随后裁剪 `:145` |
| `GetHistory`                          | `getDocumentHistoryItem` `history.ts:168-209`；`getDocumentEditorData` `:32-36`、`isValidEditorData` `src/libs/editor/isValidEditorData.ts:1-11`（复用 `core.IsValidEditorData`）                                                                                             | 先查可见文档 `:172-176`；`head` 返回当前文档 `:179-187`；历史行按 id + document + ownership + `historySince` 查 `:189-208`                                                                                                                                      |
| `GetHistoryItems`                     | `compareDocumentHistoryItems` `history.ts:150-166`                                                                                                                                                                                                                            | 只执行 from/to 两次 scoped 读取；返回 `{from,to}`，不计算 diff（diff 复用 `core.CreateJSONPatch` / `core.ApplyJSONPatch`）                                                                                                                                      |
| `ListHistory`                         | `listDocumentHistory` `history.ts:211-299`；`findHeadDocument` `:301-305`                                                                                                                                                                                                     | limit 默认 50 / 上限 100 `:215`；head 合成项 `:222-263`；`saved_at DESC, id DESC` + 游标 `:233-252`；slice/`hasMore`/cursor `:266-298`                                                                                                                          |
| `GetLatestHistory`                    | `DocumentHistoryModel.findLatestByDocumentId` `packages/database/src/models/documentHistory.ts:84-93`；service 内联 latest `history.ts:104-107`                                                                                                                               | 按 `saved_at DESC, id DESC LIMIT 1`，本层先校验 documents 可见性                                                                                                                                                                                                |
| `TrimHistoryBySource`                 | `trimHistoryBySource` `history.ts:307-341`                                                                                                                                                                                                                                    | 按 source 取 offset=limit、batch=100 的 id，再按同一 ownership + source 删除                                                                                                                                                                                    |
| schema / 列映射                       | `packages/database/src/schemas/documentHistory.ts:11-34`、`db/schema.sql:2239-2250`                                                                                                                                                                                           | 10 列全覆盖；`editor_data` jsonb、`editor_ids text[]`、`workspace_id` / `operation_id` / `agent_id` 可空                                                                                                                                                        |

## 5.5 AsyncTask 与 File task-id 基线映射（L3-18）

基线：`packages/database/src/schemas/asyncTask.ts:7-39`、`db/schema.sql:1608-1622`、
`packages/database/src/models/asyncTask.ts:25-58,117-122`、
`packages/types/src/asyncTask.ts:3-22`、`packages/database/src/models/file.ts:718-722`、
`db/schema.sql:2699-2720,20294-20306`。

| 本层（`async_task_store.go` / `file_task.go`） | 基线（file:line）                                                                                                                     | 语义                                                                                                                                                                                                                            |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `AsyncTaskStatus` / `AsyncTaskType`            | `packages/types/src/asyncTask.ts:3-22`                                                                                                | 全量枚举值与基线一致；schema 列为可空 `text`，空值映射 SQL NULL                                                                                                                                                                 |
| `NewAsyncTaskStore` / scope                    | `AsyncTaskModel` constructor + `ownership` `asyncTask.ts:25-32`、`buildWorkspaceWhere` / `normalizeWorkspaceId` `workspace.ts:88-177` | personal：`user_id = caller AND workspace_id IS NULL`；workspace：仅 `workspace_id = ws`（`async_tasks` 无 visibility 列）                                                                                                      |
| `CreateTask`                                   | `AsyncTaskModel.create` `asyncTask.ts:34-48`；schema `asyncTask.ts:10-25`、`db/schema.sql:1608-1622`                                  | `user_id` / `workspace_id` 取 store scope；写 `type` / `status` / `metadata` / `parent_id`；UUID 由 `gen_random_uuid()` 返回；`metadata` 缺省 `{}`                                                                              |
| `FindTaskByID`                                 | `AsyncTaskModel.findById` `asyncTask.ts:54-58`                                                                                        | `id = ? AND ownership`；不存在 / 不可见返回 `(nil, nil)`；全列回读含 jsonb error/metadata 与 nullable duration                                                                                                                  |
| `UpdateTask`                                   | `AsyncTaskModel.update` `asyncTask.ts:117-122`                                                                                        | `id + ownership` 内 patch，始终刷新 `updated_at`；不存在 / 越权显式 `ErrAsyncTaskNotFound`（基线无 returning，不暴露 0 行）                                                                                                     |
| `FileStore.UpdateTaskIDs`                      | `FileModel.update` `file.ts:718-722`；`files` 列与 FK `db/schema.sql:2699-2720,20294-20306`                                           | 写 `chunk_task_id` / `embedding_task_id` + `updated_at`；FK 指向 `async_tasks(id)` `ON DELETE SET NULL`；scope + `is_deleted IS NOT TRUE`，并按 `FileStore.FindByID` 排除 `agentShare` provenance；未命中显式 `ErrFileNotFound` |

## 5.6 Document query 与 FolderBreadcrumb 基线映射（store H / L3-22）

基线：`packages/database/src/models/document.ts:70-102`（`QueryDocumentParams` / `DocumentQuerySortBy`）、
`:236-358`（`DocumentModel.query`）、`:139-153`（`ownership` / `readScope`）、`:65`
（`MAX_DOCUMENT_PARENT_WALK_DEPTH`）；`apps/server/src/services/document/index.ts:366-368`
（`DocumentService.queryDocuments`）；`apps/server/src/routers/lambda/document.ts:371-395`
（`getFolderBreadcrumb`）、`:428-450`（`queryDocuments`，含 `excludeKnowledgeBaseIds`）；
`packages/const/src/agentDocument.ts:40`（`AGENT_ARTIFACT_SOURCE_TYPES`）；
`packages/database/src/utils/documentVisibility.ts:6-20`、`fileVisibility.ts:38-61`、
`workspace.ts:142-178`、`softDelete.ts:20`。

| 本层                                         | 基线（file:line）                                                                                                  | 语义                                                                                                                                                                                         |
| -------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `QueryDocuments`                             | `DocumentModel.query` `document.ts:236-358`；`DocumentService.queryDocuments` `services/document/index.ts:366-368` | 同一 `readScope` + 过滤条件 + 排序 + `LIMIT/OFFSET` + 同 WHERE 的 `count(id)`；返回 summary 投影与 total                                                                                     |
| `QueryDocumentsParams.Keyword`               | `document.ts:243-247`                                                                                              | `trim()` 后转义 `%` / `\` / `_`，`ilike(title, '%escaped%')`，大小写不敏感字面量子串                                                                                                         |
| `ParentID` / `FileTypes` / `SourceTypes`     | `document.ts:249-298`                                                                                              | `null`→root、空串 / 未设置不过滤、非空→eq；`IN` 过滤；`sourceTypes` 为空时 `NOT IN ('agent','agent-signal')`                                                                                 |
| `Creator`                                    | `document.ts:259-260`                                                                                              | `self` → `user_id = caller`；`others` → `user_id <> caller`                                                                                                                                  |
| `StandaloneOnly` / `ExcludeKnowledgeBaseIDs` | `document.ts:262-285`                                                                                              | `knowledge_base_id IS NULL` + `file_id IS NULL OR NOT IN (knowledge_base_files.file_id)`；排除列表同时作用于 `knowledge_base_id` 与经 `knowledge_base_files` 关联的 `file_id`                |
| 排序 / 分页                                  | `document.ts:241,300-310,322-351`                                                                                  | `updatedAt`/`createdAt` → `DESC, id ASC`；`title` → `title ASC, updated_at DESC, id ASC`；`offset = offsetParam ?? current*pageSize`，默认 `current=0`、`pageSize=9999`                      |
| 投影                                         | `document.ts:312-354`                                                                                              | 仅 SELECT summary 列，`content`/`editorData`/`pages` 映射为 null；未 SELECT 列保持未定义 / 零值                                                                                              |
| `FolderBreadcrumb`                           | `routers/lambda/document.ts:371-395`                                                                               | 先 `findBySlug(slug)` 再 `findById(slug)`；沿 `parent_id` 每次 `findById`（同 readScope），`unshift` 得到 root→current；字段 `{id, name: title\|\|filename\|\|'Untitled', slug: slug\|\|id}` |
| 递归 CTE /depth 512                          | 基线 router 为无深度上限 `while` 循环；depth 常量 `document.ts:65`、`IsAncestorOf` `document.ts:399-423`           | 本层把循环改写为带 readScope 的递归 CTE，增加 `depth < 512` 与 `path` 环保护（基线环会无限循环；本层截断），`IsAncestorOf` 的既有 CTE 未改动                                                 |
| 路由层 `excludeKnowledgeBaseIds`             | `routers/lambda/document.ts:441-449`、`getRestrictedKnowledgeBaseIds`                                              | 受限知识库推导属于 API/app 层，store 只接受显式 `ExcludeKnowledgeBaseIDs` 列表并在 SQL 内过滤                                                                                                |

要点：

- **与 `DocumentStore` 既有读取一致性**：`QueryDocuments` 与 `FindByID` / `FindBySlug` 使用同一
  `readScopePredicate`（含 `is_deleted IS NOT TRUE` 与 ordinary provenance），测试逐字段对照
  `FindByIDFull` 验证重叠字段一致；`FolderBreadcrumb` 的每个节点与 `FindBySlug` / `FindByID` 同 scope。
- **软删三值**：`is_deleted` 为 `NULL` / `false` 可见，仅 `TRUE` 隐藏；仅 `deleted_at` 非空不隐藏。
  `QueryDocuments` / `FolderBreadcrumb` 均忽略 `IncludeTrashed`（基线 `DocumentModel.query` 与 router
  均使用默认 readScope）。
- **NULL / JSON 映射**：字符串 NULL → 空串（与 `DocumentRecord` 一致）；`metadata` 仅 JSON 对象解码为
  `map[string]any`，SQL NULL / JSON null / 非对象 → nil map；`Content` / `EditorData` / `Pages` 在 query
  投影中为 nil。
- **agentShare 访问作用域（LOBE-753）**：文档/文件读与查询按 `DocumentAccessScope` /
  `FileAccessScope` 精确匹配 provenance（文档含 topicId，文件只含 shareId + visitorUserId），
  写入路径在 agentShare store 中剥离调用方 provenance 后注入服务端 provenance；ordinary 仍按
  `notAgentShareDocument` / `notAgentShareFile` 排除任何含 `agentShare` 键的行。

## 5.7 Chunk / Embedding 基线映射（L3-24）

基线：`packages/database/src/models/chunk.ts:11-268`、`packages/database/src/models/embedding.ts:8-72`、
`packages/database/src/schemas/rag.ts:19-135`、`packages/database/src/schemas/relations.ts:75-94`、
`packages/database/src/repositories/fileDeletion/index.ts:38-65`、`packages/database/src/utils/workspace.ts:88-140`、
`packages/database/src/utils/batchInsert.ts:7-17`；真实 schema：`db/schema.sql:2034-2048`（chunks）、
`:2646-2652`（file\_chunks）、`:2190-2197`（document\_chunks）、`:2323-2332`（embeddings）、
`:4983-4998`（unstructured\_chunks），以及其 PK / 唯一 / FK 约束 `:6848-6849,6896-6897,6952-6961,7072-7073,19633-19658,19841-19858,20217-20242`。

| 本层                                                                    | 基线（file:line）                                                                                                                                     | 语义                                                                                                                                                                                                                                |
| ----------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `NewChunkStore` / `ChunkStoreOptions`                                   | `ChunkModel` constructor / `ownership` / `fileChunksOwnership` `chunk.ts:17-27`；`buildWorkspaceWhere` / `normalizeWorkspaceId` `workspace.ts:88-140` | personal：`user_id = caller AND workspace_id IS NULL`；workspace：只按 `workspace_id = ws`（`chunks` / `file_chunks` 无 visibility）；空白 workspace 归 personal                                                                    |
| `BulkCreate`                                                            | `ChunkModel.bulkCreate` `chunk.ts:29-60`；`buildWorkspacePayload` `workspace.ts:142-176`；`insertInBatches` `batchInsert.ts:7-17`                     | 单事务内分 500 行批次写 `chunks`，随后写 `file_chunks(chunk_id, file_id, user_id, workspace_id)`；空输入 `[]`；失败回滚全部批次；返回输入顺序                                                                                       |
| `BulkCreateUnstructuredChunks`                                          | `ChunkModel.bulkCreateUnstructuredChunks` `chunk.ts:62-68`；schema `rag.ts:44-72`、`db/schema.sql:4983-4998`                                          | 写 `unstructured_chunks` 全部列（`metadata` jsonb、`composite_id` / `file_id` FK）；本层 scope 固定取 options，禁止单行 workspace 覆盖                                                                                              |
| `Delete` / `DeleteByFileID` / `DeleteByDocumentID`                      | `ChunkModel.delete` `chunk.ts:70-72`；`deleteFileChunks` `fileDeletion/index.ts:38-65`                                                                | scope 内硬删 `chunks`，FK 级联 `file_chunks` / `document_chunks` / `embeddings` / 子 `unstructured_chunks`；缺失 / 越权 `(0, nil)`                                                                                                  |
| `DeleteOrphanChunks`                                                    | `ChunkModel.deleteOrphanChunks` `chunk.ts:74-93`                                                                                                      | 基线全局查 `file_chunks IS NULL`；本层仅删 caller scope 且同时无 `file_chunks` / `document_chunks` 的行（见 §7）                                                                                                                    |
| `FindByID`                                                              | `ChunkModel.findById` `chunk.ts:95-99`                                                                                                                | `id = ? AND chunks scope`；缺失 / 越权 `(nil, nil)`；数据库 / 上下文错误 `%w` 包装                                                                                                                                                  |
| `FindByFileID`                                                          | `ChunkModel.findByFileId` `chunk.ts:101-125`                                                                                                          | join `file_chunks`；`where file_id = ? + chunks scope + file_chunks scope`；`ORDER BY chunks.index ASC`、`LIMIT 20 OFFSET page*20`；返回 `{abstract, createdAt, id, index, metadata, text, type, updatedAt, pageNumber}` 的超集     |
| `GetChunksTextByFileID`                                                 | `ChunkModel.getChunksTextByFileId` `chunk.ts:127-138`；`mapChunkText` `:255-267`                                                                      | 同文件 join + scope；`Table` 类型追加 `content in Table html is below:` 与 `metadata.text_as_html`；空文本过滤                                                                                                                      |
| `CountByFileIDs` / `CountByFileID`                                      | `ChunkModel.countByFileIds` / `countByFileId` `chunk.ts:140-164`                                                                                      | 仅按 `file_chunks` + `file_chunks` scope 统计 `chunk_id`；空 ids 返回 `[]`；`countByFileId` 无行返回 0                                                                                                                              |
| `FindByDocumentID` / `FindByKnowledgeBaseID`                            | 基线无对应方法；`document_chunks` schema `rag.ts:105-132`、`db/schema.sql:2190-2197`；`fileDeletion` 仅删除 document\_chunks `:56`                    | **扩展**：document join + 文档 scope/visibility/ 软删；KB 先校验 KB scope/visibility/ 软删，再合并 KB file → file\_chunks 与 KB document → document\_chunks，去重并按 index/id 排序                                                 |
| `ReplaceByFileID` / `ReplaceByDocumentID`                               | 基线无对应事务方法；删除语义参考 `fileDeletion/index.ts:38-65` 与 FK `ON DELETE CASCADE`                                                              | **扩展**：删除旧 chunk 与插入新 chunk + link 在同一事务，失败全回滚                                                                                                                                                                 |
| `NewEmbeddingStore` / scope                                             | `EmbeddingModel` constructor / `ownership` `embedding.ts:13-20`；`workspace.ts:88-140`                                                                | 与 chunk 相同 personal /workspace 模式；`embeddings` 无 visibility 列                                                                                                                                                               |
| `Create` / `BulkCreate`                                                 | `EmbeddingModel.create` `embedding.ts:22-29`；`bulkCreate` `:31-44`                                                                                   | `Create` 返回 UUID；`BulkCreate` 写 `(id, chunk_id, embeddings, model, user_id, client_id, workspace_id)` 并 `ON CONFLICT (chunk_id) DO NOTHING`                                                                                    |
| `Delete` / `Query` / `FindByID` / `CountUsage`                          | `EmbeddingModel.delete` / `query` / `findById` / `countUsage` `embedding.ts:46-71`                                                                    | scope 内删除 / 全量查询 / 单条查找 / 计数；缺失 `FindByID` 为 `(nil, nil)`、缺失 `Delete` 为 0                                                                                                                                      |
| `FindByChunkID` / `FindByFileID` / `DeleteByChunkID` / `DeleteByFileID` | 基线无对应导出方法；可用 `chunk.ts:166-253` 的 join 与 `fileDeletion/index.ts:53-57` 的 embeddings 删除理解                                           | **扩展**：把 embedding 与 `chunks` / `file_chunks` 关联起来，并套用三层 scope；不实现 ANN / 相似度排序                                                                                                                              |
| schema 约束映射                                                         | `rag.ts:19-40,44-72,76-96`、`relations.ts:75-94`；`db/schema.sql:6848-6849,6896-6897,6952-6961,7072-7073,19633-19658,19841-19858,20217-20242`         | `chunks` 唯一 `(client_id, user_id)`；`file_chunks` / `document_chunks` 复合主键；`embeddings.chunk_id UNIQUE`；`chunk_id` / `file_id` / `document_id` / `composite_id` / `user_id` / `workspace_id` 全部 FK 及 `ON DELETE CASCADE` |

**明确未移植的基线方法**：`ChunkModel.semanticSearch` / `semanticSearchForChat`
（`chunk.ts:166-253`）依赖 pgvector `cosineDistance` 排序与查询向量，属于向量检索而非持久化 CRUD；本层不
实现 ANN / 相似度排序，也不伪造 embedding provider 调用。`EmbeddingModel` 没有 update/upsert 状态方法，
`embeddings` 表也没有 `status` / `updated_at` 列；任务状态由 `AsyncTaskStore` 管理。`unstructured_chunks`
基线只有 bulk insert，没有读 / 删 /store 方法，本层也仅覆盖批量写入。

## 5.8 FileWriteStore 基线映射（L3-30）

基线：`packages/database/src/models/file.ts:75-84`（constructor / ownership）、`:101-133`（create）、
`:197-277`（delete / deleteInTransaction）、`:363-364`（deleteMany 转发）、`:370-500`（query）、
`:718-722`（update）、`packages/database/src/repositories/fileDeletion/index.ts:103-130,275-330`
（批量删除与级联）、`packages/database/src/utils/fileVisibility.ts:10-35`、
`packages/database/src/utils/workspace.ts:88-176`、`packages/database/src/utils/fileTypeCategory.ts:15-95`、
`packages/database/src/utils/softDelete.ts:16-38`、`packages/types/src/files/index.ts:17-72`、
`packages/types/src/files/upload.ts:141-146`、`packages/database/src/schemas/file.ts:221-295`、
`db/schema.sql:2699-2720,20320-20390`。

| 本层（`file_write_store.go`） | 基线（file:line）                                                                                       | 语义                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ------------------------------ | ------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `NewFileWriteStore` / scope    | `FileModel` constructor / `ownership`（`file.ts:75-84`）、`buildWorkspaceWhere`（`workspace.ts:88-176`） | 与 `FileStore` 相同的 personal / workspace / visibility 谓词；写路径附加 `is_deleted IS NOT TRUE` 与配置的 `AccessScope` provenance 谓词（零值 ordinary；agentShare 按 shareId+visitorUserId 匹配）；空白 workspace 归 personal，非空 trim；非法 scope 返回 `core.ErrInvalidFileAccessScope` |
| `CreateFile`                   | `FileModel.create`（`file.ts:101-133`）、`idGenerator('files')`（`idGenerator.ts:62-71`）、`stripAgentShareFileProvenance`（`upload.ts:141-146`） | `user_id` / `workspace_id` 取 store scope；`visibility` 缺省 `'public'`；`id` 缺省 `file_<12>`；`created_at` / `updated_at` / `accessed_at` 缺省 `Clock`；ordinary 作用域剥离调用方顶层 `agentShare`，agentShare 作用域剥离后注入 `{shareId, visitorUserId}`；`KnowledgeBaseID` 非空时同事务插入 `knowledge_base_files`（失败回滚）；`RETURNING` 完整 `FileRecord`。`insertToGlobalFiles` / `global_files` 不实现 |
| `UpdateFile`                   | `FileModel.update`（`file.ts:718-722`）                                                                 | `id + scope + 未软删 + 配置 AccessScope provenance` 内 patch 内容列，始终用 `Clock` 刷新 `updated_at`（空 patch 也推进），`RETURNING` 完整行；未命中返回 `(nil, nil)`。metadata 写入经 scopeFileMetadata（ordinary 剥离；agentShare 强制注入本 store provenance）；不模拟 Drizzle `accessed_at` 的 `$onUpdate` 副作用 |
| `DeleteFile` / `DeleteFiles`   | `FileModel.delete`（`file.ts:261-266`）、`deleteMany` / `FileDeletionRepository.deleteMany`（`fileDeletion/index.ts:103-130`）、`trashStamp`（`softDelete.ts:30-38`） | 按任务要求软删：`is_deleted = true`、`deleted_at = Clock`，不改 `updated_at`；空 ids 不查库；重复 id 去重；`RestrictToCreator` 对齐 `deleteMany`；`FileDeleteOptions.AccessScope` 可逐次覆盖 store 作用域；越权 / 缺失 / 已软删 / 非当前 provenance 不触碰。基线是硬删并级联 chunk / 镜像文档 / async task / `global_files`，本层不做这些级联与物理删除 |
| `HardDeleteFile` / `HardDeleteFiles` | `FileModel.delete` / `deleteInTransaction`（`file.ts:197-277`）、`deleteMany` / `FileDeletionRepository.deleteMany` / `deleteRows`（`fileDeletion/index.ts:103-130,275-330`） | 物理删除可见 live ordinary 行；`FOR UPDATE` 防并发引用；级联 `deleteFileChunks`（embeddings/document\_chunks/chunks/file\_chunks）、scope 内 `source_type='file'` 镜像 `documents`、`async_tasks`、`files`；`knowledge_base_files` 由 FK 级联；`RemoveGlobalFile` 默认 true 时回收无剩余文件/emoji 引用的 `global_files`，返回 `Released` 行。默认不改 S3 对象 |
| `QueryFiles`                   | `FileModel.query`（`file.ts:370-500`）、`libraryVisibleFile` / `ownChatAttachment`（`fileVisibility.ts:14-26`）、`buildFileCategoryFilter`（`fileTypeCategory.ts:57-95`） | scope + `is_deleted IS NOT TRUE` + 基线 ordinary 列表可见性（隐藏 source 除本人 `chat-attachment` 外排除，`agentShare` 恒排除，与配置 AccessScope 无关）+ `category` / `q`（原始 ILIKE）/ `visibility` / `sorter` + `sortType`（默认 `created_at DESC`）；扩展 `FileType` / `ParentID` / `Limit` / `Offset` / `Total` 与 `id ASC` tie-breaker。不实现 `knowledgeBaseId` join、`showFilesInKnowledgeBase`、`excludeKnowledgeBaseIds`、`callerAgentVisibility`、`sourceFilter`、`includeContentPreview` |
| 列 / JSON / NULL / 约束         | `schemas/file.ts:221-295`、`db/schema.sql:2699-2720,12218-12284,20320-20390`                               | 完整 `files` 20 列；`metadata` jsonb（非对象读取为 nil map）；NULL 字符串列映射空串；唯一 `files_pkey` / `files_client_id_user_id_unique` 与所有 FK / 长度错误经 `mapWriteError` 归类为 `WriteError`，不泄露 SQL / 绑定值                                                                                                                                                                                                                                                                                            |

**明确未移植的基线能力**：S3 上传 / 下载 / 预签名（`FileUploadModel` / `FileService`；签名与
`FileURLAccessor` 已由 LOBE-754 在 `internal/platform/storage` 与 `wiring` 交付；`file_uploads` 会话由
LOBE-762 §12 覆盖）、`insertToGlobalFiles` /
`global_files` 去重、实际 S3 对象删除、`fileShare` / `file_shares`、`trash_items`
回收站登记与 restore / purge、`transferTo` / `copyToWorkspace`、`publishToWorkspace` / `setVisibility`
的 creator-only 校验、文档解析与 embedding 编排、API / ConnectRPC 均不在本层。

## 6. 真实 PostgreSQL 17 测试矩阵

测试 harness（`main_test.go`）与 `identity/store` 相同：优先 `LOBE_NATIVE_TEST_POSTGRES_DSN`，否则
`127.0.0.1:5432`（支持 `POSTGRES_PASSWORD` / Docker 容器 `lobe-postgres` 探测），强制 PostgreSQL 17+；
每个测试包创建唯一临时库 `lobe_native_knowledge_store_<pid>_<token>_main`，执行全部 Goose 迁移，
测试结束 `DROP DATABASE ... WITH (FORCE)` 并校验本次前缀无残留库（不删除其它任务 / 既有库）。
所有测试不 skip、每次查询带 30s context 超时；单线程串行复用临时库，每个测试先清表。

| 测试                                                          | 覆盖                                                                                                                                                                                                                                                                                                    |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestDocumentStorePersonalScope`                              | personal `workspace_id IS NULL` + user；personal 忽略 visibility；NULL/false `is_deleted` 可见；他人 personal 与自己的 workspace 行不可见；空白且带空格的 workspace 归一为 personal，非空 workspace trim                                                                                                |
| `TestDocumentStoreWorkspaceScopeMatrix`                       | alice/bob/carol、ws1/ws2 矩阵：public/private/owner、同 workspace 他人 public 可见 /private 不可见、跨 workspace 隔离、personal↔workspace 隔离、`CallerAgentVisibility=public` 隐藏自己的 private/owner、`private` 与空值保持标准过滤、删除行不可见                                                     |
| `TestDocumentStoreNullVisibilityTreatedAsPublic`              | 临时放宽 `NOT NULL` 构造 NULL visibility，验证 workspace 标准 / 他人 /public-agent 都按 public 可见，随后恢复约束                                                                                                                                                                                       |
| `TestDocumentStoreTrashSemantics`                             | `is_deleted` true/false/NULL 三值；`is_deleted IS NOT TRUE`；仅 `deleted_at` 非空不隐藏；`FindByIDWithTrashed` 与 `IncludeTrashed` 的 SoftDeleted/DeletedAt；回收站读仍保持 workspace/visibility 隔离；personal 回收站                                                                                  |
| `TestDocumentStoreOrdinaryAccessScopeAndAgentShareProvenance` | metadata `agentShare` 存在（含 null/false）、嵌套、JSON null、NULL；文件 metadata `agentShare`；他人带 agentShare 的文件仍排除；personal 同样生效；`IncludeTrashed` 不绕过 provenance                                                                                                                   |
| `TestDocumentStoreAgentShareScopeAndProvenance` | LOBE-753：agentShare 文档作用域 create/update 注入并剥离伪造 provenance；FindByID/Full/IDs/Slug/Source/QueryDocuments/FolderBreadcrumb/FindOrCreateFolder/Delete 精确匹配 shareId+topicId+visitorUserId；ordinary/错 share/错 topic/错 visitor/错用户/跨 workspace 不可见；`FindByFileID` 支持 ordinary/agentShare 文件作用域；文档引用 agentShare 文件仍排除；非法 scope 报 `core.ErrInvalidDocumentAccessScope` / `core.ErrInvalidFileAccessScope` |
| `TestDocumentStoreFindByIDs`                                  | 空输入不查库（关闭的池上成功，非空输入报错）；输入顺序、去重、过滤不可见 / 删除；`IncludeTrashed`                                                                                                                                                                                                       |
| `TestDocumentStoreSQLInjectionAndSpecialCharacters`           | 含 `' OR '1'='1` 的 workspace/id、`; DROP` 标题、`%`、`_`、Unicode、换行、`$1`；参数化不扩大结果集、文档数不变                                                                                                                                                                                          |
| `TestDocumentStoreNilDBAndErrors`                             | nil db / nil store → `ErrNilDB`；nil lookup → `ErrNilDocumentStore`                                                                                                                                                                                                                                     |
| `TestDocumentStoreConcurrentIsolationAndPoolCleanup`          | 6 种调用者作用域并发 25 轮，各自只见可见行并隐藏私有 / 跨空间行；共享只读 store 并发安全；重复查询后 `InUse == 0`、`OpenConnections <= 8`                                                                                                                                                               |
| `TestDocumentStoreContextCancellation`                        | 已取消 context 在 FindByID / FindByIDs / 两条 CTE 上都返回 `context.Canceled`                                                                                                                                                                                                                           |
| `TestDocumentStoreContextTimeoutUnblocksLockedQuery`          | 另一事务 `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`，150ms 超时的 `FindByID` 与 `IsAncestorOf` 及时取消（deadline /query\_canceled），解锁后同一 store 恢复正常且连接归还                                                                                                                          |
| `TestDocumentStorePreparedStatementReuse`                     | 单连接池重复读取后 `pg_prepared_statements > 0`                                                                                                                                                                                                                                                         |
| `TestIsAncestorOfTreeAndSelf`                                 | self、直接 / 间接祖先、兄弟、无关、不存在、空 id                                                                                                                                                                                                                                                        |
| `TestIsAncestorOfCycleTerminates`                             | `a→b→a` 环与自环在有限时间返回                                                                                                                                                                                                                                                                          |
| `TestIsAncestorOfDepthBoundary512`                            | 513 节点链：距 511 跳（depth 512）命中，距 512 跳（depth 513）截断；`MaxParentWalkDepth == 512`                                                                                                                                                                                                         |
| `TestParentWalkMatchesBaselineUnscopedSemantics`              | 锁定基线无 workspace/trash 过滤语义（跨 workspace 父节点、已删除父节点仍在链上），同时 `FindByID` 仍隔离                                                                                                                                                                                                |
| `TestIsFileOnParentChainTree`                                 | 自身 page、直接 / 多层祖先、后代不命中、无关 / 不存在 / 空参数                                                                                                                                                                                                                                          |
| `TestIsFileOnParentChainCycleAndDepthBoundary`                | 文件链环与自环终止；文件在 depth 512 命中 /depth 513 截断                                                                                                                                                                                                                                               |
| `TestAssertValidDocumentParentWithRealStore`                  | 真实 store + `core.AssertValidDocumentParent`：valid、SELF→NOT\_FOUND→OUTSIDE\_KNOWLEDGE\_BASE→NOT\_FOLDER→CYCLE 顺序；他人 private / 已删 /agentShare 父节点 NOT\_FOUND；standalone 继承；fileBacked/libraryUnknown 与带 library 的例外；回收站 store 的适配器仍排除 trashed；store 错误不被吞成拒绝码 |
| `TestAssertValidFileParentWithRealStore`                      | 真实 store + `core.AssertValidFileParent`：SELF、自身 page / 后代 folder 的 CYCLE、无关 page/folder 允许、缺失父节点允许、链上已删 page 仍命中（基线口径）、错误传播                                                                                                                                    |

## 6.1 KnowledgeBase 真实 PG 测试矩阵（L3-10）

| 测试                                                      | 覆盖                                                                                                                                                                                                                                                                                                                 |
| --------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestKnowledgeBaseStorePersonalScopeAndRecordMapping`     | personal `workspace_id IS NULL` + user；空白 workspace 归一与 trim；personal 忽略 visibility / `CallerAgentVisibility`；NULL/false `is_deleted` 可见、仅 `deleted_at` 可见、trashed 隐藏；富字段映射（description/avatar/type/clientId/isPublic/settings/ 时间戳）与 NULL 映射（`IsPublic=nil`、空串、nil settings） |
| `TestKnowledgeBaseStoreWorkspaceVisibilityMatrix`         | alice/bob/carol、ws1/ws2：public/private/owner、workspace 标准过滤、他人 private/owner 不可见、跨 workspace 与 personal↔workspace 隔离、`CallerAgentVisibility=public` 隐藏自己的 private/owner、`private` 与空值保持标准、`FindByID` 逐次 public/private 覆盖                                                       |
| `TestKnowledgeBaseStoreNullVisibilityTreatedAsPublic`     | 临时放宽 visibility `NOT NULL` 构造 NULL 行，验证标准 / 他人 /public-agent 均按 public 可见，`Query` 默认包含而 `Visibility=public` 过滤不匹配；测试结束恢复约束                                                                                                                                                     |
| `TestKnowledgeBaseStoreQuerySemantics`                    | `updated_at DESC` 排序；`isUserKnowledgeBase` 排除 `agent`/`project` 但 `FindByID` 可读；visibility 过滤；personal 忽略 visibility/callerAgentVisibility；workspace `CallerAgentVisibility` 覆盖、他人私库隔离；Query 记录字段映射；无 pagination/limit 时返回全部匹配                                               |
| `TestKnowledgeBaseStoreQueryNoImplicitLimit`              | 写入 64 个 KB，`Query` 全部按 `updated_at DESC` 返回，证明没有隐藏默认 limit（对齐基线无 LIMIT）                                                                                                                                                                                                                     |
| `TestKnowledgeBaseStoreSQLInjectionAndSpecialCharacters`  | 注入 payload 的 id/workspace/visibility、`; DROP` 名称、`%`/`_`/Unicode/ 换行 /`$1`；参数化不扩权、不改变表数据，`knowledge_base_files` 仍可读                                                                                                                                                                       |
| `TestKnowledgeBaseStoreNilDBAndErrors`                    | nil db /nil store 在 5 个读方法上均返回 `ErrNilDB`                                                                                                                                                                                                                                                                   |
| `TestKnowledgeBaseStoreCountFileUsage`                    | 多 KB / 文件大小求和；personal 只计 `user_id` + `workspace_id IS NULL` 的 link；workspace 忽略 link 创建者按 `workspace_id` 统计；跨 workspace 排除；trashed file 仍计入（基线不 join 过滤）；他人 link 在 personal 不计；空 / 不存在 / 注入 id 返回 0                                                               |
| `TestKnowledgeBaseStoreHasForeignLinkedRows`              | 自有只 false；foreign file true；foreign document（按 `knowledge_base_id`，含已删除 / 跨 workspace）true；foreign document（仅按 linked `file_id`）true；无关 document 不影响；跨 workspace 的 foreign file true /own file false；trashed foreign file true；交换 caller 得到 foreign；无 link 返回 false            |
| `TestKnowledgeBaseStoreFindExclusiveFileIDs`              | exclusive vs shared vs 多 KB；仅 linked 文件（doc 的 mirror `file_id` 不直接产生 exclusive，unlinked doc 不返回）；跨 workspace 的同一文件在当前 workspace 仍 exclusive、在另一 workspace 也 exclusive；personal/workspace 互不可见；scope 内仅己方 link 的场景；空 KB / 不存在返回空                                |
| `TestKnowledgeBaseStoreContextCancellation`               | 已取消 context 在 `FindByID`/`Query`/`CountFileUsage`/`HasForeignLinkedRows`/`FindExclusiveFileIDs` 上返回 `context.Canceled`                                                                                                                                                                                        |
| `TestKnowledgeBaseStoreConcurrentIsolationAndPoolCleanup` | 6 种调用者 scope 并发 25 轮验证 `FindByID`/`Query`/usage/foreign/exclusive 隔离；共享 store 8 goroutine 并发查询；重复查询后 `InUse == 0`、`OpenConnections <= 8`                                                                                                                                                    |
| `TestKnowledgeBaseStorePreparedStatementReuse`            | 单连接池重复调用 5 个读方法后 `pg_prepared_statements > 0`                                                                                                                                                                                                                                                           |
| `TestKnowledgeBaseStoreContextTimeoutUnblocksLockedQuery` | 另一事务分别 `LOCK TABLE knowledge_bases` / `knowledge_base_files IN ACCESS EXCLUSIVE MODE`，150ms 超时的查询及时取消（deadline /query\_canceled），解锁后恢复且连接归还                                                                                                                                             |

## 6.2 Document 写入 / 补充读真实 PG 测试矩阵（L3-12）

全部用例基于真实 PostgreSQL 17 临时库（`main_test.go` harness，全部 Goose 迁移，结束后
`DROP DATABASE ... WITH (FORCE)` 并校验无残留），不 skip。

| 测试                                                      | 覆盖                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestDocumentStoreFindOrCreateFolder`                     | 新建 folder 全字段默认（`custom/folder`、`content=''`、`api`、counts 0、public、`docs_<16>`、slug）；重复调用复用；同名不同 parent；空 parent 视为 root；personal 跨用户隔离；workspace public 复用与他人 private 隔离（新建 caller-owned public，删除 bob 新建后 alice 命中自己 private）；跨 workspace 隔离；trashed /agentShare folder 不复用                                                                                                                          |
| `TestDocumentStoreCreateDefaultsAndScopes`                | personal 默认 `workspace_id NULL` + `visibility='public'`；workspace 默认 public、显式 private/public、workspace trim、空白→personal；personal 存 private 但读取忽略；metadata 剥离顶层 `agentShare`（保留 nested / 不修改调用方 map；仅 agentShare→`{}`；nil→SQL NULL）；`content` / `editor_data` / `pages` 回填与落库一致；显式 id/slug/ 三时间戳；`Slug` 显式 NULL；FindBySlug 读回完整行；public-agent 不读自己的 private                                            |
| `TestDocumentStoreCreateTypedErrors`                      | 不存在的 parent → `WriteErrorReference`（SQLSTATE `23503`，`errors.Is(ErrReferenceViolation)`）；重复 `(slug,user_id)` 与重复 id → `WriteErrorConflict`（`23505`，`ErrConflict`）；错误文本不包含绑定值；nil db /nil store → `ErrNilDB`                                                                                                                                                                                                                                   |
| `TestDocumentStoreUpdate`                                 | 更新所有可写列并返回与 DB 一致的 updatedAt；`Visibility` 与调用方 `UpdatedAt` 被忽略（包括 private 不被改成 public）；空 patch 仍推进 updatedAt；显式 NULL 清空 parent/file/title/metadata/editorData/pages；metadata 去 agentShare；跨 user / 跨 workspace / 他人 private /trashed/agentShare 文档与文件均不更新；workspace 成员可更新他人 public（基线）；public-agent 不能更新自己 private；4 路并发更新得到 4 个严格递增版本且最终值一致；FK 错误 typed；nil db/store |
| `TestDocumentStoreSyncFromFile`                           | 空 patch 不查库（关闭池成功）且不改行；`name` 同时改 title/filename 并推进 updatedAt；`parentId` 移动 / 置 NULL；两字段同改；`agent_documents` 同 `created_at` 的副本排除，`created_at` 不同的关联文档仍同步；多文档同名返回排序 id；跨 user / 他人 private / 跨 workspace /trashed/ 文档或文件 agentShare 均不更新；workspace 可同步他人 public；FK 错误 typed                                                                                                           |
| `TestDocumentStoreDeleteAndDeleteAll`                     | `Delete` 硬删并返回 1；重复删除与不存在 id 返回 0；跨 user / 跨 workspace / 他人 private /trashed/agentShare / 文件 agentShare 不删除；子文档 `parent_id` 由 FK `SET NULL`；`DeleteAll` personal 只删本人 personal 可见行；workspace 删 public（含他人）+ 自己 private，不删他人 private /trashed/ 跨空间 /agent-share/ 文件 agent-share；public-agent 只删 public；返回准确数量；nil db/store                                                                            |
| `TestDocumentStoreFindBySlug`                             | 完整字段映射（含 content/editorData/pages/counts/slug）；同 slug 不同用户 personal 各自命中；workspace public 共享、他人 private 隐藏、跨 workspace 隔离、public-agent 隐藏 private；trashed / 文档 metadata agentShare / 文件 metadata agentShare 不可见；注入 payload 与缺失 slug 返回 nil/nil                                                                                                                                                                          |
| `TestDocumentStoreFindBySource`                           | `(source, source_type)` 精确匹配；返回 `id` + `content`（SQL NULL→nil）；同 source 不同 sourceType 不匹配；personal /workspace 隔离、他人 private、跨 workspace、public-agent、trashed、agentShare 文档 / 文件均被排除；注入 payload 返回 nil/nil                                                                                                                                                                                                                         |
| `TestDocumentStoreFindByFileID`                           | 多候选按 `created_at ASC, id ASC` 取最旧（插入顺序无关 + 同时间 id 决胜）；跳过空 content / NULL content 的文件占位行；`custom/document` 空解析缓存不跳过；非 `file` source 空 content 不视为占位；文件 metadata `agentShare`（对象 /null/false）排除；文档 metadata `agentShare` 仍返回（锁定基线差异）；personal/workspace/private/public-agent/ 跨 workspace/trashed 隔离；注入 payload 返回 nil/nil                                                                   |
| `TestDocumentStoreWriteAPINilDB`                          | nil store /nil db 对 9 个新方法均返回 `ErrNilDB`                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `TestDocumentStoreWriteSQLInjectionAndSpecialCharacters`  | 含 `' OR '1'='1`、`; DROP TABLE`、`%`、`_`、`$1`、换行、Unicode 的 folder 名 /slug/source /fileId/metadata；参数化不扩大结果、不破坏表（count 保持不变）；`FindBySlug("slug")` 不对 `%`/`_` 做通配                                                                                                                                                                                                                                                                        |
| `TestDocumentStoreWriteConcurrentIsolationAndPoolCleanup` | 6 种调用者 scope（personal /workspace/public-agent）并发 15 轮 Create+Update+FindBySlug+FindBySource+FindByFileID+FindByID，写读隔离且跨 scope 不泄漏；同一 store 8 goroutine 并发 Create+Update；结束后 `InUse == 0`、`OpenConnections <= 8`                                                                                                                                                                                                                             |
| `TestDocumentStoreWriteContextCancellation`               | 已取消 context 在 9 个新方法（SyncFromFile 非空 patch）返回 `context.Canceled`；空 patch SyncFromFile 不查库返回空切片                                                                                                                                                                                                                                                                                                                                                    |
| `TestDocumentStoreWriteContextTimeoutUnblocksLockedTable` | 另一事务 `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`；150ms 超时的 Create / FindOrCreateFolder / Update / SyncFromFile / Delete / DeleteAll / FindBySlug / FindBySource / FindByFileID 全部及时取消；解锁后恢复并归还连接                                                                                                                                                                                                                                             |

## 6.3 KnowledgeBase 写入 / 文件关联真实 PG 测试矩阵（L3-13）

全部用例在真实 PostgreSQL 17 临时库（`main_test.go` harness，全部 Goose 迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并校验无残留）执行，不 skip、不并行重入同一测试库。

| 测试                                                           | 覆盖                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| -------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestKnowledgeBaseStoreCreateDefaultsAndScopes`                | personal 默认 `workspace_id NULL`、`visibility='public'`、`is_public=false`、`kb_<12>`、三时间戳；显式 id / 字段 /settings/private/ 时间戳 /`is_public=true` 完整回读；workspace 写入（含 workspace trim）默认 public 与显式 private；public-agent 读默认不影响写；空白 workspace 归一 personal；personal 忽略 visibility 仅读取侧。                                                                                                                                              |
| `TestKnowledgeBaseStoreCreateTypedErrors`                      | 重复主键 → `WriteErrorConflict`（23505，`knowledge_bases_pkey`），错误文本无 id / SQL；缺失 user /workspace → `WriteErrorReference`（23503，FK 约束名）；nil store /nil db → `ErrNilDB`；含引号 / `DROP TABLE` 的名称与 settings 原样落库且表完整。                                                                                                                                                                                                                               |
| `TestKnowledgeBaseStoreUpdateSemantics`                        | 全部允许列更新并回读；`ID`/`Type`/`UserID`/`Visibility`/`WorkspaceID`/`UpdatedAt` 被剥离；`updated_at` 刷新；空 patch 命中 1 且刷新时间；`ClearOptional` 清空 description/settings 为 NULL；不存在 / 已软删 → 0；`created_at` 显式 NULL → `WriteErrorInvalidInput`（23502）；跨 user / 跨 workspace / 他人 private → 0；workspace 成员可更新他人 public 且 scope 列仍被剥离；agent 类型库可更新；`IsDeleted` 更新后不可见；nil db/store。                                         |
| `TestKnowledgeBaseStoreDeleteAndDeleteAll`                     | `Delete` 硬删（表行消失）、cascade 删除 `knowledge_base_files`、`documents.knowledge_base_id` 置 NULL、重复删除 0；跨 user / 跨 workspace / 他人 private /personal 删 workspace / 已软删 → 0；workspace 成员删他人 public → 1；`DeleteAll` personal 仅删本人 personal 可见行、保留 trashed /workspace/ 他人；workspace 仅删 public（含他人）+ 自己 private/owner、保留他人 private /trashed/ 跨空间 /personal；nil db/store。                                                     |
| `TestKnowledgeBaseStoreAddFilesToKnowledgeBase`                | 直接文件批量插入与返回 `KnowledgeBaseFileRecord`、personal `workspace_id NULL`；`docs_` 解析 mirror file 并更新 `documents.knowledge_base_id`；空 `file_id` 文档返回空但先更新文档指针；混合 doc+file；空 ids → 空；重复 link / 单次重复 id → `WriteErrorConflict`（23505，复合主键）且不落行；不存在文件 → `WriteErrorReference`（23503）；跨 scope /trashed/ 不存在 / 注入 KB → 空；跨 user 文档不解析不更新；直接 file scope 不被过滤（基线）；nil db/store。                  |
| `TestKnowledgeBaseStoreAddFilesWorkspaceVisibility`            | workspace 添加时 creator-owned file 的 `visibility` 同步为 KB 可见性并推进 `updated_at`；他人 file 不改；trashed file 不被同步但仍可 link；文档 `knowledge_base_id` 与 visibility 同步（含通过 `file_id IN resolved` 命中的未传入文档）；他人 public 文档仅改 `knowledge_base_id`、不改 visibility；KB private 时 creator 内容转 private；成员可向共享 public KB 添加（link 归属 caller）；跨 workspace /personal→workspace / 他人 private KB 拒绝；nil db/store 由其他用例覆盖。 |
| `TestKnowledgeBaseStoreRemoveFilesFromKnowledgeBase`           | 直接 file link 移除；`docs_` 清除匹配 KB 的 `knowledge_base_id` 并删除 mirror link；空 `file_id` 文档清指针返回 0；不同 KB 文档指针不清（link 仍按 resolved id 删）；空 ids / 不存在 ids / 注入 ids → 0；重复 ids 只删一次；跨 user personal / 跨 workspace 拒绝；workspace 成员可移除 workspace link 并清除可见 public 文档指针，但不改他人 private 文档；personal 不能删 workspace link；nil db/store。                                                                         |
| `TestKnowledgeBaseStoreFilesSharedReadModelRegression`         | 共享文件关联两个 KB 后 685 读模型：`FindExclusiveFileIDs` 只返回独占文件（共享文件不在两者中），`CountFileUsage` 按各 KB 的 link 求和；从 KB A 移除共享 link 后 KB B 的该文件变为 exclusive；证明 685 读行为未变。                                                                                                                                                                                                                                                                |
| `TestKnowledgeBaseStoreWriteSQLInjectionAndSpecialCharacters`  | 注入样式的 KB id /file id 用于 Update / Delete / AddFiles / RemoveFiles 不扩大作用域、不破坏表与既有 link；含 `' OR`、`DROP TABLE`、`$1`、`%`、`_`、换行、Unicode 的名称原样存储。                                                                                                                                                                                                                                                                                                |
| `TestKnowledgeBaseStoreWriteConcurrentIsolationAndPoolCleanup` | 8 路并发 AddFiles 同一 `(kb, file)`：恰好 1 成功、7 `ErrConflict`、仅 1 条 link；8 路并发 Update 同一 KB 全部命中且最终名合法；5 种 scope 并发 10 轮 Update 可见 / 拒绝隐藏 / Create+Delete 临时 KB 且不劫持隐藏行；8 路共享 store 并发 Create+Update；结束后 `InUse == 0`、`OpenConnections <= 8`。                                                                                                                                                                              |
| `TestKnowledgeBaseStoreWriteContextCancellation`               | 已取消 context 在 Create / Update / Delete / DeleteAll / AddFiles / RemoveFiles（非空 ids）返回 `context.Canceled`；RemoveFiles 空 ids 不查库返回 `0, nil`；取消路径不改动既有 KB 与 link。                                                                                                                                                                                                                                                                                       |
| `TestKnowledgeBaseStoreWriteContextTimeoutUnblocksLockedTable` | 另一事务锁 `knowledge_bases IN ACCESS EXCLUSIVE MODE`：150ms 超时的 Create / Update / Delete / DeleteAll / AddFiles KB lookup 及时取消（deadline/query\_canceled）；锁 `knowledge_base_files`：AddFiles insert / RemoveFiles 取消；锁 `files`：workspace AddFiles visibility sync 取消；解锁后各自恢复且连接归还（`InUse == 0`）。                                                                                                                                                |

## 6.4 FileStore 真实 PG 测试矩阵（store E）

全部用例基于真实 PostgreSQL 17 临时库（`main_test.go` harness，全部 Goose 迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并校验无残留），不 skip；未触碰既有 `lobechat_test_hl`。若并发环境
出现 `SQLSTATE 53200`，以 `-p 1` 串行复跑并记录。

| 测试                                              | 覆盖                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestFileStorePersonalScopeAndRecordMapping`      | personal `workspace_id IS NULL` + user；空白 workspace 归一 personal / 非空 trim；`visibility` 在 personal 被忽略；`is_deleted` true/false/NULL 三值与仅 `deleted_at` 可见；全列映射（file\_hash、client\_id、source、parent\_id、时间戳、size、name/url/type）；NULL 字符串列→空串；metadata NULL/JSON null / 数组 / 标量→nil map，对象→map；`IncludeTrashed` 返回 `SoftDeleted`/`DeletedAt` 且保持隔离；bob 与跨 workspace 行不可见                                                                                              |
| `TestFileStoreWorkspaceScopeMatrix`               | alice/bob/carol、ws1/ws2：public /private/owner；workspace 标准过滤（public + NULL + 自己的 private/owner）；他人 private/owner 不可见、跨 workspace 与 personal↔workspace 隔离；同 workspace 他人 public 可见；`IncludeTrashed` 回收站读仍保持 visibility/workspace 隔离                                                                                                                                                                                                                                                          |
| `TestFileStoreOrdinaryScopeAndFindByIDs`          | metadata `agentShare` 存在（对象 /null/false）被排除、嵌套与 JSON null 不排除；`IncludeTrashed` 不绕过 provenance；`FindByIDs` 输入顺序、重复 id 去重、缺失 / 不可见 / 删除省略；注入样式 id 参数化不扩权；空 ids 对关闭池成功（不查库），非空在关闭池报错；FindByID 缺失返回 `(nil, nil)`                                                                                                                                                                                                                                         |
| `TestFileStoreAndWriteStoreAgentShareScope`       | LOBE-753：FileStore FindByID/FindByIDs agentShare scope 精确匹配 shareId+visitorUserId（含 topic 参数不影响），ordinary 排除 agentShare；personal/workspace/跨用户隔离；非法 scope 与 nil DB；AttachmentLookup agentShare；FileWriteStore AccessScope 创建/更新注入 provenance、DeleteFile/DeleteFiles 作用域与 override、QueryFiles 保持 ordinary 列表；非法写入 scope 报错 |
| `TestFileStoreNilDBAndContextCancellation`        | nil `*FileStore` / nil `*sql.DB` 的 `FindByID`/`FindByIDs` → `ErrNilDB`；已取消 context 返回 `context.Canceled`（`%w` 包装，不转 not-found）；缺失 id 返回 `(nil, nil)`                                                                                                                                                                                                                                                                                                                                                            |
| `TestFileStoreAttachmentLookupAndCoreIntegration` | 5 类非法 scope → `core.ErrInvalidFileAccessScope`；合法 `agentShare`（含带 topic）解析匹配 provenance 的附件（错误 visitor/share 为空，topic 不参与文件匹配）；nil lookup / nil store → `ErrNilDB`；ordinary 真实 PG 查询映射 `core.AttachmentFileRecord`（含 size 指针与 metadata）；空 ids 不查库；真实适配器驱动 `core.ResolveAttachmentMetadata`（fake URL accessor + `core.NewFileProxyURLBuilder`）：顺序 / 去重 / 缺失与隐藏省略、签名 URL / 原 URL、signUrls=false 不调用 accessor、`DownloadURL=/f/<id>`；agentShare scope 经 core 解析 provenance 附件；`TestFileStoreAndWriteStoreAgentShareScope` 覆盖 FindByID/FindByIDs agentShare 匹配、跨用户/workspace 隔离、FileWrite 注入/删除作用域与 QueryFiles 保持 ordinary |

基线映射（`file_store.go`）：

| 本层                        | 基线（file:line）                                                                                                                                                                                                                                                              | 语义                                                                                                                                                                                                                                                                                                             |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `NewFileStore` / scope      | `FileModel` constructor / `ownership`（`packages/database/src/models/file.ts:75-84`）、`buildWorkspaceWhere` / `buildScopeWhere` / `normalizeWorkspaceId`（`packages/database/src/utils/workspace.ts:88-176`）、`notTrashed`（`packages/database/src/utils/softDelete.ts:20`） | personal：`user_id = caller AND workspace_id IS NULL`（visibility 忽略）；workspace：`workspace_id = ws AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private','owner') AND user_id = caller))`；`files` 在 `TRASH_AWARE_TABLES` 中附加 `is_deleted IS NOT TRUE`（`IncludeTrashed` 跳过） |
| `FindByID`                  | `findById`（`file.ts:556-570`）                                                                                                                                                                                                                                                | `id = ? AND ownership() AND fileMatchesAccessScope(metadata, accessScope)`，`LIMIT 1`；ordinary = `notAgentShareFile(metadata)` = `NOT COALESCE(metadata ? 'agentShare', false)`；agentShare = `metadata->'agentShare'` 的 shareId + visitorUserId 精确匹配（`fileVisibility.ts:10-11, 29-49`） |
| `FindByIDs`                 | `findByIds`（`file.ts:506-514`）                                                                                                                                                                                                                                               | 同一 scope + `id IN (...)`；空输入直接返回；本层额外规定输入顺序 + 去重（基线不保证顺序）；支持 ordinary / agentShare scope 参数                                                                                                                                                                                  |
| `FileStoreAttachmentLookup` | `FileModel.findByIds(ids, accessScope)`（`file.ts:506-514`）、`FileAccessScope`（`packages/types/src/files/upload.ts:127-137`）                                                                                                                                                | 校验 scope；ordinary / agentShare 均委托真实 scoped 查询；输出 `core.AttachmentFileRecord` 供 `core.ResolveAttachmentMetadata` / `ResolveAttachmentsByFileIDs` 使用                                                                                                                                               |
| schema / 列映射             | `packages/database/src/schemas/file.ts:221-295`、`db/schema.sql:2699-2720`                                                                                                                                                                                                     | 读取 `public.files` 全列；NULL / 空串、jsonb metadata、三值软删除与 `DocumentRecord` 一致                                                                                                                                                                                                                        |

未做 / 缺口（store E，agentShare 文件作用域已由 LOBE-753 补齐；S3 URL 签名 / `FileURLAccessor`
实现由 LOBE-754 在 `internal/platform/storage` + `wiring` 交付，不在 store 层）：文件上传 / 创建 / 更新 /
删除、`deleteMany`、文档解析器、RAG/chunk/embedding、proto/API
与前端均不在本层。`FileStore` 只实现只读 `FindByID` / `FindByIDs`，未实现 `findMeetingAudio` /
`findKnowledgeBaseIds` / 列表过滤等其它 `FileModel` 方法。文件元数据写侧（创建 / 更新 / 软删 /
批量软删 / 列表查询）已由 L3-30 `FileWriteStore` 补齐，见 §1 / §5.8 / §6.9；S3 上传 / 存储对象删除、
`fileShare` 等仍不在本目录。

## 6.5 DocumentHistoryStore 真实 PG 测试矩阵（L3-15）

全部用例在真实 PostgreSQL 17 临时库（`main_test.go` harness，全部 Goose 迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并校验无残留）执行，不 skip，不触碰 `lobechat_test_hl`。若并发环境
出现 `SQLSTATE 53200`，以 `-p 1` 串行复跑并记录。

| 测试                                             | 覆盖                                                                                                                                                                                                                                                             |
| ------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestDocumentHistoryPersonalScopeCreateGetList`  | personal 写入 `user_id=caller` / `workspace_id NULL`；18 位 id；`editor_data` / `editor_ids` / `operation_id` / `agent_id` / `saved_at` 落库与回读；head 返回当前文档与 updated\_at；列表排序 + head；跨用户 / 跨 document / 不存在 id 的 not-found 与空列表语义 |
| `TestDocumentHistoryWorkspaceScope`              | ws1/ws2：public 文档历史成员互相可见、private 仅创建者可见；跨 user / 跨 workspace /workspace↔personal 拒绝；`CallerAgentVisibilityPublic` 收紧 own-private；空白 workspace 归 personal 且写 NULL                                                                |
| `TestDocumentHistoryAttributionAndJSONRoundTrip` | `user_id = editorIds[0]` 与 editorIds 去重；复杂 jsonb（嵌套对象 / 数组 / 布尔 /nil/Unicode/ 换行）往返；JSON `null` 写入与 nil 解码                                                                                                                             |
| `TestDocumentHistoryNullAndEmptyEditorIDs`       | SQL NULL vs 空数组 `{}` 的读取区分；autosave 合并时 NULL 用 `[userId]` 回退、空数组不回退；推演 latest 与 list 的 nil / 空 slice 映射                                                                                                                            |
| `TestDocumentHistoryLLMCallCoalescing`           | 同一 operationId 多次保存只留首个 snapshot；editorIds 依次合并；不同 operationId 新行；空 operationId 不合并；跨用户不合并                                                                                                                                       |
| `TestDocumentHistoryAutosaveCoalescing`          | 10 分钟桶内覆盖 editorData/savedAt/editorIds；跨桶新行；`breakAutosaveWindow` 新行；中间非 autosave 关闭窗口；合并后 next autosave 再入新行                                                                                                                      |
| `TestDocumentHistoryTrimBySourceLimits`          | 5 种 source 独立上限（20/20/5/5/5）；保留最新行；不触碰其他 source 与其他 document                                                                                                                                                                               |
| `TestDocumentHistoryTrimBatchAndScope`           | 每次最多删 100 行的分批语义；二次裁剪收敛至 limit；跨用户文档范围拒绝；未知 source → `ErrInvalidInput`                                                                                                                                                           |
| `TestDocumentHistoryPaginationAndHistorySince`   | 同 savedAt 的 `(saved_at DESC, id DESC)` 稳定排序与三页游标；head 不重复；limit=1 含 head 提升到 2；默认 50 / 上限 100；负 limit；`historySince` 过滤历史但保留 head；`beforeSavedAt` 单独严格 `<`                                                               |
| `TestDocumentHistoryGetHistoryItems`             | from/to 两个历史快照读取；与 head 组合；与 `core.CreateJSONPatch` 衔接（store 不求 diff）；无效 head editor\_data → nil；缺失 id / 文档                                                                                                                          |
| `TestDocumentHistoryNilDBAndErrors`              | nil store /nil db 全方法 `ErrNilDB`；取消 context 返回 `context.Canceled` 且不伪装 not-found；关闭连接池返回真实 DB 错误；注入样式 id 参数化不扩权                                                                                                               |

## 6.6 AsyncTaskStore 与 File task-id 写入真实 PG 测试矩阵（L3-18）

全部用例在真实 PostgreSQL 17 临时库（`main_test.go` harness，全部 Goose 迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并校验无残留）执行，不 skip，不触碰 `lobechat_test_hl`。若并发环境
出现 `SQLSTATE 53200`，以 `-p 1` 串行复跑并记录。

| 测试                                                 | 覆盖                                                                                                                                                                                                                                                                                                                                                                                                                |
| ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestAsyncTaskStoreCreateFindUpdateAndJSONRoundTrip` | DB 生成 UUID；scope 写入 `user_id` / `workspace_id`；固定 `Clock` 的 `created_at` / `updated_at` / `accessed_at`；`metadata` 缺省 `{}` 与对象往返；`status` / `error` / `duration` / `accessed_at` / `metadata` / `inference_id` patch；任意 JSON error（字符串与嵌套对象）往返；`ClearOptionalAny` 写 SQL NULL；JSON-null metadata 解码 nil；`metadata NOT NULL` 错误归类 `WriteErrorInvalidInput`；非法 UUID 输入 |
| `TestAsyncTaskStoreScopeIsolationAndNotFound`        | alice/bob/carol + ws1/ws2：personal 仅见本人 personal；workspace 仅按 workspace（同 workspace 成员共享，跨 workspace 隔离）；空白 workspace 归 personal、带空格 workspace trim；缺失 / 越权 `FindTaskByID` 为 `(nil, nil)`；缺失 / 越权 `UpdateTask` 返回 `ErrAsyncTaskNotFound` 且不改行                                                                                                                           |
| `TestAsyncTaskStoreNilDBAndContextCancellation`      | nil store /nil db 三方法均 `ErrNilDB`；缺失 id 返回 `(nil, nil)`；取消 context 的 Create / Find / Update 返回 `context.Canceled` 且不落行                                                                                                                                                                                                                                                                           |
| `TestFileStoreUpdateTaskIDsAndScopeIsolation`        | `chunk_task_id` / `embedding_task_id` 写入与 `ClearOptional` 置 NULL；刷新 `updated_at`；personal ↔ workspace、workspace 成员 public/own-private 与跨 workspace 隔离；他人 private、已软删（含 `IncludeTrashed` 读 store）、`agentShare` provenance、缺失文件均 `ErrFileNotFound` 且不修改；FK 缺失任务 → `WriteErrorReference`，非法 UUID → `WriteErrorInvalidInput`；空 patch 仅刷新 `updated_at`                 |
| `TestFileStoreUpdateTaskIDsNilDBAndCancellation`     | nil store / nil db → `ErrNilDB`；缺失文件 → `ErrFileNotFound`；取消 context → `context.Canceled` 且不改行                                                                                                                                                                                                                                                                                                           |

## 6.7 Document query 与 FolderBreadcrumb 真实 PG 测试矩阵（store H / L3-22）

全部用例基于真实 PostgreSQL 17 临时库（`main_test.go` harness，全部 Goose 迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并校验无残留），不 skip，不触碰 `lobechat_test_hl`。若并发环境
出现 `SQLSTATE 53200`，以 `go test -p 1 -count=1` 串行复跑并记录。

任务内并行拆分说明：本会话可用的 subagent 能力为只读审查（无法写入文件 / 不能并行改代码路径），
因此按任务允许的串行路径执行，逻辑上拆为两条不重叠子工作流并在主负责人整合：
A = `document_query.go` + `document_query_test.go`（过滤 / 投影 / 排序 / 分页）；
B = `document_breadcrumb.go` + `document_breadcrumb_test.go`（祖先链 CTE / 环与深度 /scope）；
最后统一更新本 README、补测试并执行门禁与唯一提交。

| 测试                                                 | 覆盖                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestQueryDocumentsScopeVisibilityAndSoftDelete`     | alice/bob/carol、ws1/ws2：personal `workspace_id IS NULL` + user、visibility 在 personal 被忽略；workspace public/private/owner 可见性（public 共享、他人 private 隐藏、自己的 private 可见）；`CallerAgentVisibilityPublic` 只留 public；跨 user / 跨 workspace /personal↔workspace 隔离；`is_deleted` true/false/NULL 三值与仅 `deleted_at` 非空；`IncludeTrashed` 仍隐藏 trashed；agentShare 文档 / 文件 provenance 排除                                                 |
| `TestQueryDocumentsFiltersProjectionAndCombinations` | Keyword 大小写不敏感 /trim/ `%` `_` `\` 字面量转义 / 注入串；ParentID 未设置、`Set(nil)` root、直接子节点、`Set("")` 不过滤；FileTypes 单 / 多值；SourceTypes 空默认排除 `agent`/`agent-signal` 与显式覆盖；Creator self/others；StandaloneOnly（含 KB 指针与文件 link 两种归属）；ExcludeKnowledgeBaseIDs（直接 KB 与经 `knowledge_base_files` 关联文件）且 total 同步；多条件组合；投影（body 为 nil、基线未 SELECT 列零值、metadata 解码）与 `FindByIDFull` 重叠字段一致 |
| `TestQueryDocumentsSortingPaginationAndEmpty`        | 固定时间戳验证 `updatedAt`（默认）/ `createdAt` 降序 + id 决胜、`title` 升序 + `updated_at DESC` + id 决胜；`current/pageSize` 分页与 total；`Offset` 覆盖 `current*pageSize`；`pageSize=0`；越界 offset 非 nil 空切片；无匹配非 nil 空切片 + total 0                                                                                                                                                                                                                       |
| `TestQueryDocumentsNilDBInvalidInputAndCancellation` | nil store / nil db → `ErrNilDB`；未知 sortBy /creator 与负 current /pageSize/offset → `ErrInvalidInput`；已取消 context → `context.Canceled`                                                                                                                                                                                                                                                                                                                                |
| `TestFolderBreadcrumbChainAndFallbacks`              | 嵌套 root→mid→leaf→untitled 链顺序 root→current；slug 与 id 两种解析；`title` 为空回退 filename、再回退 `Untitled`；`slug` 为空回退 id；slug 命中优先于 id 命中；根节点单元素链；缺失返回非 nil 空切片                                                                                                                                                                                                                                                                      |
| `TestFolderBreadcrumbScopeIsolation`                 | personal 跨用户隔离；workspace public 共享链；private 节点不可见时起始为空、可见子节点在不可见父节点前停止；public-agent 收紧；跨 workspace 父链截断与 personal↔workspace 隔离；trashed 起点隐藏 / 隐藏父节点截断；agentShare 文档与文件 provenance 起点隐藏 / 父节点截断；`IncludeTrashed` 不放开                                                                                                                                                                          |
| `TestFolderBreadcrumbCyclesAndDepthBoundary`         | 自环与 `a↔b` 环有限返回且不重复节点；环场景下 `IsAncestorOf` 语义不变；513 节点链从 `br_512` 返回 `br_001..br_512` 共 512 项、`br_000` 被 depth 截断；根节点单元素；耗时受控                                                                                                                                                                                                                                                                                                |
| `TestFolderBreadcrumbNilDBAndCancellation`           | nil store / nil db → `ErrNilDB`；已取消 context → `context.Canceled`；缺失文档非 nil 空切片 + nil error                                                                                                                                                                                                                                                                                                                                                                     |

## 6.8 ChunkStore / EmbeddingStore 真实 PG 测试矩阵（L3-24）

全部用例基于真实 PostgreSQL 17 临时库（`main_test.go` harness，全部 Goose 迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并校验无残留），不 skip，不触碰 `lobechat_test_hl`。若并发环境
出现 `SQLSTATE 53200`，以 `go test -p 1 -count=1` 串行复跑并记录。

| 测试                                                        | 覆盖                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| ----------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestChunkStoreBulkCreateRoundTripAndFileQueries`           | `BulkCreate` 显式 / 自动 UUID、`Clock` 时间戳、`user_id` / `workspace_id` 写入、`file_chunks` 关联；`text` / `abstract` / `type` / `client_id` / `metadata` 的 NULL vs 空串 vs 空对象往返；嵌套 jsonb 与 pageNumber；返回输入顺序、`FindByID`、`FindByFileID` 按 index 排序（含 20 条分页外的顺序与 pageNumber）、`GetChunksTextByFileID` 过滤空文本与 Table html 后缀、`CountByFileID` / `CountByFileIDs` 去重与缺失省略；取消 context 下空输入不查库                                                                                                                                                                       |
| `TestChunkStoreFilePaginationAndTableFallback`              | 25 条 chunk 的 20/20/5 分页、越界页非 nil 空切片、负 page `ErrInvalidInput`；Table chunk 缺 `text_as_html` 时安全生成 `undefined` 后缀（不因 metadata NULL 崩溃）                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `TestChunkStoreBulkCreateBatchingAndRollback`               | `ChunkInsertBatchSize*2+7` 行跨 3 条 INSERT 仍按输入顺序返回且 `file_chunks` 完整；500+2 行第二批非法 UUID 时首个 batch 全部回滚、不留下 chunk /link                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `TestChunkStoreScopeIsolationConstraintsAndErrors`          | alice/bob/carol + ws1/ws2：personal 仅见本人 personal；workspace 同空间共享、跨 workspace /personal↔workspace 隔离；空白 workspace 归 personal；`FindByFileID` / `Delete` 越权不扩散；缺失 file FK → `WriteErrorReference` 并回滚；非法 UUID → `WriteErrorInvalidInput`；重复 `(client_id,user_id)` → `WriteErrorConflict` 且约束名正确；非法 UUID 读错误不伪装 not-found；取消 context 的读 / 写返回 `context.Canceled` 且不落行；关闭连接池返回真实 DB 错误；nil DB /nil store 全部 `ErrNilDB`                                                                                                                             |
| `TestChunkStoreDocumentAndKnowledgeBaseAssociations`        | `BulkCreateDocumentChunks` 写 `document_chunks`（pageIndex /user/workspace / 创建时间）与输入顺序；缺失 document FK 回滚；`FindByDocumentID` 按 index/pageIndex 排序、软删文档隐藏、他人 private 文档隐藏、跨 workspace 不可见、自己的 private 文档可见；`FindByKnowledgeBaseID` 合并 KB file + KB document、去重、排除软删文件 / 文档、按 scope 隔离 KB；`ReplaceByFileID` / `ReplaceByDocumentID` 更新 chunk 并级联删除旧 embeddings，失败事务回滚保留旧行；`DeleteByFileID` / `DeleteByDocumentID` 及跨 scope 不删；`DeleteOrphanChunks` 仅删 caller scope 且无视有 file/document link 的行，跨用户 / 跨 workspace 行保留 |
| `TestChunkStoreBulkCreateUnstructuredChunks`                | 批量写入 `unstructured_chunks` 的 text /metadata/index /type/parent /composite/file 字段与 NULL；personal /workspace scope 写入；空输入不查库；非法 composite UUID → InvalidInput、缺失 file FK → Reference、nil DB → `ErrNilDB`                                                                                                                                                                                                                                                                                                                                                                                             |
| `TestEmbeddingStoreCreateBulkQueryDeleteAndVectorRoundTrip` | `Create` UUID / 1024 维 float32 向量 /model/client /scope 往返；全 NULL embedding 行；`BulkCreate` 批量写入与 `ON CONFLICT (chunk_id) DO NOTHING` 保留旧 model；`Query`、`FindByID`（缺失与非法 UUID 不伪装 not-found）、`FindByChunkID`、`FindByFileID`（排除 NULL chunk\_id）、`CountUsage`；`Delete` 单条 / 重复删除、`DeleteByChunkID`、`DeleteByFileID`（保留 NULL chunk\_id 行）；空输入不查库                                                                                                                                                                                                                         |
| `TestEmbeddingStoreScopeIsolation`                          | alice/bob/carol + ws1/ws2：personal /workspace/ 空白 workspace 的 Query / CountUsage / FindByID / FindByChunkID / FindByFileID 隔离；同 workspace 成员共享；跨用户 / 跨 workspace Delete / DeleteByChunkID / DeleteByFileID 返回 0 且不删行                                                                                                                                                                                                                                                                                                                                                                                  |
| `TestEmbeddingStoreValidationErrorsAndBatching`             | 1023 / 1025 / 空非 nil 向量与 NaN / Inf → `WriteErrorInvalidInput` 且不落行；nil 向量允许；缺失 chunk UUID → `WriteErrorReference` 并校验 FK 约束；非法 chunk UUID → InvalidInput；重复 `chunk_id` → `WriteErrorConflict` 并校验 `embeddings_chunk_id_unique`；500+1 行第二批非法 UUID 时首个 batch 回滚；取消 context 写失败且不落行；关闭连接池 Query / FindByID 报真实 DB 错误；nil DB /nil store 全方法 `ErrNilDB`                                                                                                                                                                                                       |

## 6.9 FileWriteStore 真实 PG 测试矩阵（L3-30）

全部用例基于真实 PostgreSQL 17 临时库（`main_test.go` harness，全部 Goose 迁移，结束
`DROP DATABASE ... WITH (FORCE)` 并校验无残留），不 skip，不触碰 `lobechat_test_hl`。若并发环境
出现 `SQLSTATE 53200`，以 `go test -p 1 -count=1` 串行复跑并记录。测试文件按场景拆分：
`file_write_store_test.go`（创建 / 更新 / 软删 / 约束 / nil-context）与
`file_write_store_query_test.go`（列表查询 / 分类 / 排序 / 分页 / scope）。

| 测试                                                   | 覆盖                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| ------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestFileWriteStoreCreateReadAndFieldMapping`          | 最小创建：`file_<12>` id、scope 写入 `user_id` / `workspace_id`、`visibility` 默认 `public`、`Clock` 三时间戳、NULL metadata / 空字符串列；完整创建：显式 id、file\_hash / source / parent\_id / client\_id / chunk\_task\_id / embedding\_task\_id / visibility / 显式时间戳、对象 metadata（含嵌套与顶层 agentShare 剥离）、`knowledge_base_files` link、`FileStore.FindByID` 往返；数组 / 标量 metadata 原样存 jsonb 并读取 nil map；typed-nil map 写 SQL NULL；生成 id 不重复；workspace trim / 空白归 personal；KB FK 失败整事务回滚且不留 file 行 |
| `TestFileWriteStoreCreateConstraintErrors`             | 重复 id → `WriteErrorConflict`（`files_pkey`）；重复 `(client_id,user_id)` → `WriteErrorConflict`（约束名、SQLSTATE 23505、错误文本不含 SQL / 绑定值）；缺失 user / workspace / file\_hash / parent document / chunk task FK → `WriteErrorReference` 且不落行；非法 task UUID 与超长 file\_type → `WriteErrorInvalidInput`；不可序列化 metadata 在写库前失败                                                                                                                                                                                                                                                                                                       |
| `TestFileWriteStoreUpdatePatchAndScope`                | 全字段 patch（含类型 / 名称 / 大小 / URL / metadata / hash / source / parent / client / task ids / visibility）与 `updated_at` 推进、`created_at` / `accessed_at` 不变；`ClearOptional` / `ClearOptionalAny` 置 NULL；数组 metadata 与非对象 JSON；空 patch 仍推进 `updated_at`；缺失 / 他人 / 已软删 / agentShare 行返回 `(nil,nil)` 且不改行；workspace 成员可更新 public 行与本人 private 行、不可更新他人 private / 跨 workspace / personal↔workspace；约束错误（唯一 client\_id、缺失 parent、非法 UUID、超长类型）归类且不改行                                                                                                                                                                                                       |
| `TestFileWriteStoreSoftDeleteAndBatch`                 | `DeleteFile` 写 `is_deleted=true` + `deleted_at=Clock`、不推进 `updated_at`，普通读不可见、`IncludeTrashed` 读回且 scope 隔离仍生效；重复删除保留原 `deleted_at` 并返回 0；缺失 / 他人 / agentShare 行不受影响；空 ids 不查库（含关闭连接池验证）；`DeleteFiles` 去重、只删可见 live 行并返回 affected；软删数据保留，清除印章后可恢复读取；workspace `RestrictToCreator` 只删本人行，非限制模式可删同 workspace 可见 public 行，private / agentShare / 跨 scope 不被误删                                                                                                                                                                                                                  |
| `TestFileWriteStoreQueryFilesScopeFiltersAndPagination` | personal default 列表排除 acceptance / tool-result / agent-document / skill / agentShare / soft-deleted / 他人 / workspace 行，保留本人 chat-attachment；`FileType` 精确匹配；`ParentID` 未设置 / `Set(nil)` root / 子目录 / `Set("")` 不约束；`Keyword` 大小写不敏感与基线原始 `%` 通配；`visibility` 过滤；`category` 覆盖 images / documents / files / audios / videos / websites / pages / all / unknown；`sorter` + `sortType`（name / size / updatedAt / 非法回退 / 缺 sortType 回退）；`Limit` / `Offset` / `Total`、`Limit 0`、负分页 `ErrInvalidInput`、空结果非 nil 切片；workspace alice/bob/carol 的 public / private / owner / chat-attachment / 隐藏 source 组合隔离 |
| `TestFileWriteStoreNilDBAndContextCancellation`        | nil store / nil `*sql.DB` 的五个方法均 `ErrNilDB`；已取消 context 的创建 / 更新 / 删除 / 批量删除 / 查询均 `context.Canceled`（含 KB 事务路径）；过期 deadline → `context.DeadlineExceeded`；空批量在取消 context 下短路返回 `0, nil`；真实行往返校验 helper 与 metadata 序列化                                                                                                                                                                                                                                                                                                                                                                                            |
| `TestFileWriteStoreHardDeleteCascadeAndGlobalFiles`    | 软删保留行与 KB link；`HardDeleteFile` 物理删文件 + KB link FK 级联 + chunks/embeddings/document\_chunks/file\_chunks + 镜像 `source_type='file'` 文档 + `async_tasks` + unreferenced `global_files`；非 file 文档 `file_id` 置空、`file_uploads.file_id` 置空；`Released` 仅含 global object 被回收的行；共享 hash 在仍有现存行时保留、custom emoji 引用时保留；批量硬删去重 / 缺失忽略 / 两个共享文件最后删除才回收 global；无 hash 文件不回收 global |
| `TestFileWriteStoreHardDeleteScopeAndGlobalFileOption` | personal / workspace / 跨 workspace / 他人 private / agentShare / 已软删隔离；`RemoveGlobalFile=false` 保留 global 且 `Released` 空；`RestrictToCreator` 只删本人行，非限制 workspace 成员可删可见 public 行；owner 可删本人 private |
| `TestFileWriteStoreHardDeleteNilDBAndContext`          | nil store / nil DB → `ErrNilDB`；空批量短路不查库（关闭连接池）；取消 context → `context.Canceled` 且不删行                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `TestFileWriteStoreHardDeleteObjectDeleterTransactionBoundary` | `ObjectDeleter` 失败返回 `*ObjectCleanupError`（固定安全消息）并回滚 files / global_files；重试成功；批量 `Released` 相同 URL 去重后只删一次；`RemoveGlobalFile=false` 不调用 deleter 且保留 global；`internal://` 等 URL 由 adapter 决定跳过 |

## 7. 明确未做 / 已知差异与限制

**未做（后续任务）**：

- 文档生命周期剩余写路径：`move` / 回收站恢复 / 清理、跨文档事务与事件、`transferTo` / `copyToWorkspace` /
  `setVisibility` / `publishToWorkspace`；Document 列表查询（`query`）与 folder 面包屑已由 store H
  交付，但对应 ConnectRPC / HTTP API 与 handler 留给后续任务。
- 写入 **app 层**：权限 / 父节点校验 / `writeFlow` 编排、内容编辑器转换（`resolveDocumentWrite`）、
  写额度 / 附件限制、mention 通知、live room；这些属于后续 `knowledge/app` 任务，不在 store 实现。
- **KnowledgeBase 写侧未做（后续任务）**：`setVisibility` / `publishToWorkspace` / `transferTo` /
  `copyToWorkspace` / `deleteWithFiles` / `deleteAllWithFiles`、`resolveAvailableName` 重名处理；
  对象存储删除（含 `deleteWithFiles` 的 exclusive file 清理）；成员权限 / 资源权限校验。本任务已交付
  `create` / `update` / `delete` / `deleteAll` /
  `addFilesToKnowledgeBase` / `removeFilesFromKnowledgeBase`（L3-13）。
- `files` 元数据创建 / 更新 / 软删 / 批量软删 / 列表查询已由 L3-30 `FileWriteStore` 交付（见 §1 /
  §5.8 / §6.9）；LOBE-754 补齐物理删除与 chunk / 镜像文档 / async task / `global_files` 级联，并在
  `internal/platform/storage` + `wiring` 交付 SigV4 presigner / `FileURLAccessor`；仍未做 S3 上传 / 下载 /
  `file_uploads` 上传会话、实际存储对象删除、`global_files` 去重、`fileShare`、文档解析器（只读
  `FileStore` 与 ordinary 附件查找由 store E 交付，L3-18 补 `UpdateTaskIDs` 的 task-id 写入）。
  L3-24 已交付 chunk /embedding 的持久化 store（见 §1 / §5.7）；
  向量 ANN / 语义检索排序、embedding provider /model runtime、后台 embedding/chunk 任务触发、ChunkService
  编排接线、API / ConnectRPC /proto/ 生成代码仍不在本层。
- `AsyncTask` 列表查询 / 删除 / 认领与取消、异步路由、队列 /worker/ River 触发、chunk/embedding 编排
  wiring；L3-18 只提供 `CreateTask` / `FindTaskByID` / `UpdateTask` 持久化原语。
- API / ConnectRPC /proto/ 路由；顶层 `knowledge/ports.go` re-export；`ListChildren` 及列表 / 搜索
  （store H 已提供 `QueryDocuments` / `FolderBreadcrumb` 存储原语，API/handler 尚未接线）。
- `agentShare` 访问作用域的写入/读取原语已由 LOBE-753 补齐（见 §1 / §6.4）；store 层不做
  agentShare 的 share 生命周期/权限校验（由上层 agent-share 鉴权与 visitor context 负责）。

**Document 已知差异 / 限制**：

1. **CTE 不做作用域过滤**：与基线一致（见 §4）；调用方必须先用带作用域的读取把关入口，尤其
   `AssertValidFileParent` 在基线中不预先校验 `parent.id` 的可见性。
2. **`FindByIDs` 顺序**：按输入顺序返回并对重复 id 去重；基线 `inArray` 无 `ORDER BY`，顺序不确定。
3. **`agentShare` 访问作用域（LOBE-753 已实现）**：`DocumentStoreOptions.DocumentAccessScope` 支持
   ordinary 与 agentShare（shareId + topicId + visitorUserId）精确匹配；`readScope` 仍叠加
   `notAgentShareFileReference`（基线 DocumentModel.readScope），`Create` / `Update` 注入服务端
   provenance，`FindByFileID` 接受 `FileAccessScope`（`FindByFileID` 不套文档 metadata 的 agentShare
   排除，保留基线不对称）。非法 scope 明确报错。
4. **Metadata 解码**：只把 jsonb 对象解码为 `map[string]any`；非对象 JSON 得到 nil map（数据库层 jsonb
   本身不会非法），不返回解码错误；作用域判断不受影响。
5. **读取投影分级**：`DocumentRecord` 含完整 schema 字段，但 `FindByID` / `FindByIDs` 延续 L3-8 的
   summary 查询（不读取 `content` / `editor_data` / `pages` 及写入侧列，这些字段为零值）；
   `Create` / `FindOrCreateFolder` / `FindBySlug` / `FindByFileID` 返回完整行。调用方需要 body 时用
   后两者，避免在父链校验等热路径反复下载大字段。
6. **找不到 / 不可见统一返回 `(nil, nil)`**：没有 typed not-found 错误（与 core `DocumentLookup` 约定一致）。
7. **无内置 statement timeout**：超时 / 取消由调用方 `context.Context` 控制（测试验证锁等待会被取消）；
   未在连接上修改 `statement_timeout` 会话参数。
8. **`FindByIDs` 占位符数量**：按 id 个数生成 `$1..$n`，极大输入会触及 PostgreSQL 参数上限；当前无分块 /
   分页（基线同样一次性 `inArray`）。

**Document 写入 / 补充读已知差异 / 限制（L3-12）**：

15. **slug 生成器不复刻 random-words 词典**：基线 `randomSlug(3)` 从英文词库取 3 词；本实现生成
    `xxxxx-xxxxx-xxxxx`（小写字母数字，每段 5 字符，crypto/rand），保持 3 段连字符形状与极低碰撞率，
    但词形不同。显式 `Slug` 原样写入；`Slug` 显式 NULL 保持 NULL。slug 唯一约束冲突按 `ErrConflict`
    返回，不自动重试（基线也不重试）。
16. **`FindOrCreateFolder` 并发同名**：与基线一致，先 SELECT 后 INSERT，无事务 / 唯一约束；并发同名
    创建可能得到两行，不发明 upsert（父目录与名称没有唯一索引）。
17. **`Create` metadata 只接受 JSON 对象**：`CreateDocumentRecord.Metadata` / `DocumentUpdate.Metadata`
    为 `map[string]any`，不能表达 JSON 数组等非对象 metadata；`nil` 写 SQL NULL，空 map 写 `{}`。
    基线 `stripAgentShareDocumentProvenance` 对非对象原样保留，此形状差异已记录，不静默改写。
18. **`Update` 可写列范围**：不暴露 `id` / `user_id` / `workspace_id` / `created_at` / `accessed_at`
    更新（基线的 `Partial<DocumentItem>` 理论上可 spread 这些列）；其余非所有权列（含 `is_deleted` /
    `deleted_at`）通过 `Optional` 可用。`visibility` / `updatedAt` 接受但忽略，与基线 destructuring 一致。
19. **删除是硬删且跳过已回收行**：这是基线 `DocumentModel.delete` / `deleteAll` 与 `readScope` 的
    组合结果，不是本层发明；需要回收站时由后续专用写路径实现，不能通过 `Update` 之外的发明行为替代。
20. **`FindByFileID` 的 agentShare 不对称**：基线 `findByFileId` 只用 `ownership` +
    `fileReferenceMatchesAccessScope`，不使用 `readScope`；因此文档 metadata 的 `agentShare` 不排除该
    结果（文件 metadata 的 `agentShare` 排除）。测试锁定该差异，后续收紧需作为差异评审。
21. **`FindByFileID` 的 `FileAccessScope`（LOBE-753 已实现）**：默认 ordinary，传
    `core.AgentShareFileAccessScope(shareId, visitorUserId)` 可按文件 provenance 读取 agent-share
    文件派生文档；非法 scope 返回 `core.ErrInvalidFileAccessScope`。文档 metadata 的 agentShare
    仍不参与本方法（见第 20 条）。
22. **`SyncFromFile` 返回顺序**：基线 `returning({ id })` 未规定顺序；本实现排序后返回（确定性）。
23. **数据库错误细节**：写路径只暴露 `WriteError` 的 Kind / SQLState / ConstraintName；原始驱动错误
    仅通过 `Cause()` 显式获取，不进入 `Error()` 文本或日志默认路径。

**KnowledgeBase 已知差异 / 限制**：

9. **`Query` 返回完整列**：基线 `query`（`knowledgeBase.ts:214-227`）只 select 一个子集（不含
   `workspace_id` / `client_id` / `accessed_at` / 回收站列）；本层 `Query` 与 `FindByID` 共用完整投影，
   新增列是超集，过滤 / 排序语义不变。
10. **无分页 /limit/keyword/parentId**：基线 `query` 只接受 `callerAgentVisibility` 与 `visibility`
    （`knowledgeBase.ts:203-206`），没有分页、limit、关键词或 parent 过滤；本层只实现真实存在的选项并返回
    全部匹配行（按 `updated_at DESC`）。
11. **排序并列未定义**：`Query` 仅 `ORDER BY updated_at DESC`；`FindExclusiveFileIDs` 基线没有
    `ORDER BY`。并列与返回顺序留给 PostgreSQL，与基线一致；测试按集合断言。
12. **保留基线无作用域读取**：`HasForeignLinkedRows` 不做 workspace/visibility/soft-delete 过滤；
    `CountFileUsage` 的 join 不按 `files.is_deleted` 或文件 workspace 过滤；`FindExclusiveFileIDs` 仅在
    `knowledge_base_files` 上按调用者作用域统计。以上均与基线一致，未额外收紧。
13. **NULL / JSON 映射**：`IsPublic *bool` 保留 `is_public IS NULL` 与 false 的区别；`Settings` 只把
    jsonb 对象解码为 `map[string]any`（其它 JSON 得到 nil）；字符串列 NULL 映射为 `""`。`db/schema.sql`
    的 `knowledge_bases` 没有 `slug` 列，因此记录不含该字段。
14. **`FindByID` 逐次 `callerAgentVisibility`**：除 store 默认外，调用可传 `public` 收紧或 `private`
    强制标准过滤；personal 模式始终忽略该参数（与基线一致）。

**KnowledgeBase 写入 / 文件关联已知差异 / 限制（L3-13）**：

24. **`Update` / `Delete` / `DeleteAll` 返回 `int64` 受影响行数**：基线 Drizzle `update`/`delete`
    返回驱动结果对象（`rowCount`）且不 `.returning()`；本层返回行数，未命中为 `0, nil`。`Create`
    保持 `.returning()`，返回完整 `KnowledgeBaseRecord`。
25. **`Create` 不能显式写 `is_public = NULL`**：`IsPublic *bool` 为 nil 时写 schema 默认 `false`；
    `Update` 使用 `Optional[*bool]`，可通过 `SetOptional[*bool](nil)` / `ClearOptional` 写 SQL NULL。
    基线 `NewKnowledgeBase` 允许显式 null。
26. **`Settings` 只接受 JSON 对象**：`map[string]any` 不能表达 jsonb 数组 / 标量；`nil` 写 SQL NULL、
    空 map 写 `{}`。读取侧同样只把 jsonb 对象解码为 map。基线 `settings` 列类型为任意 jsonb。
27. **`AddFilesToKnowledgeBase` 完整保留基线的校验缺口与顺序**：
    - 不校验 / 过滤直接 file id 的 user/workspace scope；只要文件存在，任意 `file_id` 都会插入 link
      （仅受 FK 约束），workspace 可见性同步也只改 caller 自己的行。
    - 不自动去重输入、不跳过已存在 link：重复 id 或已链接文件触发 PostgreSQL `23505`，整条 INSERT
      回滚并返回 `WriteErrorConflict`（基线同样是直接 `.insert(...).returning()`，无 `onConflict`）。
    - 不按 `isUserKnowledgeBase()` 排除 `type='agent'` / `'project'` 的 KB；KB 只受 ownership scope 约束。
    - 文档解析 / 更新只套 `buildWorkspaceWhere` + `is_deleted IS NOT TRUE`，不套 ordinary
      `agentShare` provenance 过滤（基线此处未用 `readScope`）。
    - 无跨语句事务：KB 查找、文档解析 / 更新、workspace 可见性同步、link 插入是独立语句；link 插入
      失败时之前的更新已提交（与基线一致）。
    - `documents.knowledge_base_id` 在 `resolvedFileIds` 空判断之前更新：仅传 `file_id IS NULL` 的
      `docs_*` 返回 `[]` 但文档已指向 KB（基线 `knowledgeBase.ts:74-88`）。
    - workspace 模式仅对 `user_id = caller` 的 files /documents 同步 `visibility`（files 还更新
      `updated_at`）；他人 public 文档的 `knowledge_base_id` 可被赋值（基线 `buildWorkspaceWhere`
      允许），但其 visibility 不被改写。
28. **`RemoveFilesFromKnowledgeBase` 完整保留基线的宽松归属**：
    - 不先校验 KB 是否存在 / 属于 caller；删除仅由 `knowledge_base_files` 的 scope 谓词约束。
    - workspace 模式下任意成员可删除该 workspace 内任何 KB 的 link（scope 只有 `workspace_id`）；
      personal 模式要求 `user_id = caller AND workspace_id IS NULL`。
    - 文档 `knowledge_base_id` 仅在文档在 caller 可见 scope 且现值等于目标 KB 时清除；若文档
      `file_id` 非空，仍会按 resolved file id 删除 link（即使文档指向别的 KB）。
    - 空 ids 或全部文档解析不到 `file_id` 时不清文档、不删 link，返回 `0, nil`（基线提前 return）。
29. **写路径不使用读侧 `CallerAgentVisibility` 默认**：基线写方法调用 `this.ownership()` /
    `buildWorkspaceWhere({ userId, workspaceId }, ...)` 时不传 `callerAgentVisibility`；本层
    `writeScope()` 显式回退到标准 workspace 过滤，`KnowledgeBaseStoreOptions.CallerAgentVisibility`
    仅影响 `FindByID` / `Query`。
30. **删除为硬删且忽略已软删行**：`Delete` / `DeleteAll` 不写 `is_deleted`；`is_deleted IS TRUE`
    的行因 scope 的 `is_deleted IS NOT TRUE` 不被触碰。`Update` 允许 `IsDeleted` / `DeletedAt`
    是因为基线 destructuring 未剥离它们（通用更新可软删 KB）；需要回收站专用路径时另行实现。
31. **并发语义**：不引入基线之外的事务 / 行锁 /upsert/ 重试；同一 `(knowledge_base_id, file_id)`
    并发 add 时 PostgreSQL 主键保证恰好一个成功，其余返回 `ErrConflict`；不同 scope 写并发互不
    影响（测试已覆盖）。
32. **写错误映射**：写 SQL 错误统一为 `*WriteError`（`23505`/`23P01` → conflict、`23503` →
    missing reference、`23502`/`23514`/`220xx` → invalid input、其它 → database failure）；
    `Error()` 只含操作、分类、SQLSTATE、约束名，不含 SQL / 绑定值 / 驱动原文；`Cause()` 供诊断；
    context 取消 / 超时 `%w` 传播；nil store /nil db → `ErrNilDB`。
33. **`AddFilesToKnowledgeBase` 的 link 返回顺序**：PostgreSQL `RETURNING` 不保证顺序；`CountFileUsage`
    / `FindExclusiveFileIDs` 的既有顺序语义不受本层影响（685 读 API 未改）。

**FileStore 已知差异 / 限制（store E）**：

34. **`FindByIDs` 顺序与去重**：按输入顺序返回并对重复 id 去重；基线 `findByIds` 的 `inArray` 没有
    `ORDER BY`，顺序由 PostgreSQL 决定。不存在 / 不可见 / 已软删 /agent-share 行被省略，统一不返回
    typed not-found 错误。
35. **仅只读 `FindByID` / `FindByIDs` + ordinary 附件查找**：不实现文件创建 / 更新 / 删除 / 上传 /
    `deleteMany`、`findMeetingAudio` / `findKnowledgeBaseIds` / 列表过滤；不实现 `FileURLAccessor`（S3
    签名）或文档解析器。`FileStoreAttachmentLookup` 的 `Size` 恒为非 nil 指针（`files.size` NOT NULL），
    `Metadata` 为只读解码 map，不修改行。
36. **`agentShare` 文件作用域（LOBE-753 已实现）**：`FileStore.FindByID/FindByIDs` 与
    `FileStoreAttachmentLookup.FindByIDs` 支持 ordinary / agentShare 两类 `core.FileAccessScope`；
    agentShare 按 `metadata->'agentShare'` 的 `shareId` + `visitorUserId` 匹配（topicId 不参与文件
    匹配），非法 scope 返回 `core.ErrInvalidFileAccessScope`，不会静默退回 ordinary。ordinary 仍按
    基线 `notAgentShareFile` 排除 metadata 含 `agentShare` 键（含 null/false）的文件。
37. **数据库与上下文错误**：`FindByID` / `FindByIDs` 用 `fmt.Errorf("%w")` 保留底层错误（`errors.Is`
    可匹配 `context.Canceled` / `context.DeadlineExceeded`），不转成 not-found；nil store /nil db 统一
    返回 `ErrNilDB`；空 ids 不查库（但在 nil db 上仍先返回 `ErrNilDB`，与 `DocumentStore` 一致）。

**Document query / FolderBreadcrumb 已知差异 / 限制（store H / L3-22）**：

56. **Query 投影保持基线子集**：`QueryDocuments` 只 SELECT 基线 `DocumentModel.query` 的 19 列，
    `content` / `editor_data` / `pages` 恒为 nil，未 SELECT 的 `knowledge_base_id` / `description` /
    `created_by_agent_id` / `is_deleted` / `deleted_at` 在 Go `DocumentRecord` 中保持零值（基线为
    undefined）；需要完整行时调用 `FindByIDFull` / `FindBySlug`。`Items` 无结果时返回非 nil 空切片
    （基线返回 `[]`），`Total` 为 `int64`。
57. **Query 忽略 `IncludeTrashed`**：与基线 `DocumentModel.query` 一致始终套 `readScope`（排除
    `is_deleted IS TRUE`）；`IncludeTrashed` 仅影响 `FindByID` / `FindByIDs` / `FindByIDFull`。
58. **参数校验差异**：基线 TS 枚举在编译期限制 `sortBy` / `creator`，负分页值会交给 PostgreSQL 报错；
    Go 侧对未知 `SortBy` / `Creator` 与负数 `Current` / `PageSize` / `Offset` 返回 `ErrInvalidInput`。
    `pageSize <= 100` 的 tRPC zod 上限属于 API 层，store 与 model 一样允许更大值（默认 9999）。
    `Current` / `PageSize` / `Offset` 用指针区分 “未提供” 与显式 0。
59. **`ParentID` 空串**：`SetOptional(ptr(""))` 不过滤，逐字保留基线 `else if (parentId)` 行为；
    只有 `SetOptional[*string](nil)` 才是 root（`parent_id IS NULL`）。
60. **FolderBreadcrumb 增加 depth 512 与环保护**：基线 router 是无上限 `while` 循环，遇到历史环会
    无限循环；本层用递归 CTE `depth < 512` + `path` 数组去重，链深超过 512 时保留离当前最近的 512
    个节点（从当前向上），不返回更远祖先；环中每个节点只出现一次。`IsAncestorOf` /
    `IsFileOnParentChain` 的既有 CTE 语义未改变。
61. **FolderBreadcrumb 参数与缺失语义**：方法参数名为 `slugOrID`，按基线先 slug 后 id 解析；
    起始文档缺失 / 不可见 / 已软删 /provenance 排除返回非 nil 空切片 + nil error（基线返回 `[]`）；
    不可见父节点处截断（保留当前及其可见祖先，不跳过父节点继续向上）；`IncludeTrashed` 不影响。
62. **查询 SQL 实现方式**：直接 `database/sql` 参数化 SQL（固定片段 + `$n`），未新增 sqlc 生成物、
    proto/gen/API/handler；`ExcludeKnowledgeBaseIDs` 由调用方显式传入，受限知识库推导与
    `queryDocuments` / `getFolderBreadcrumb` 路由接线留给后续 API 任务；`StandaloneOnly` 与
    `ExcludeKnowledgeBaseIDs` 的文件子查询与基线一样不做 workspace/user/ 软删过滤。

**DocumentHistory 已知差异 / 限制（L3-15）**：

38. **比较本身不在 store**：`GetHistoryItems` 只做 `compareDocumentHistoryItems` 所需的两次 scoped
    读取（顺序执行而非 `Promise.all`，错误优先级 from→to 确定），返回 `{From, To}`；JSON diff /
    patch 复用 `core.CreateJSONPatch` / `core.ApplyJSONPatch`，不在 store 重复实现。
39. **18 位 id 的字母表顺序**：`kernel.NewNanoID(18)` 与基线 `createNanoId(18)` 同为 62 字符、18 位、
    无前缀且均匀随机；`kernel.NanoIDAlphabet` 的常量排列与 `idGenerator.ts` 的字符串排列不同，但对
    相同字符集合均匀采样，格式与碰撞概率等价。
40. **空白 workspace 归一 personal**：基线 `history.ts:141` 写入原始 `this.workspaceId ?? null`，而其
    ownership 会经 `normalizeWorkspaceId` 把空白视为 personal；本层与 `DocumentStore` 一致，把空白
    workspace 统一视为 personal 并写 `workspace_id = NULL`（避免写入空串触发 FK 失败）。
41. **`CallerAgentVisibility` 是 Go 扩展**：基线 `DocumentHistoryService` constructor 无此参数；
    本层默认（空 / `"private"`）完全沿用基线的标准 workspace + visibility 过滤，仅 `"public"` 时收紧
    documents 入口（隐藏 creator-private 文档）；histories 表无 visibility 列，按 workspace 匹配。
42. **未知 `save_source` / 负 limit 显式拒绝**：baseline 的 TS 枚举在编译期阻止非法 source，数据库列
    无 CHECK；Go 侧对枚举外 source 返回 `ErrInvalidInput`，负 `limit` 也返回 `ErrInvalidInput`
    （基线会把非法 LIMIT 交给 PostgreSQL 报错）。`limit = 0` 保留基线的 effective-limit 计算。
43. **llm\_call 操作查找的确定性排序**：基线 `findFirst`（`history.ts:79-85`）没有 `ORDER BY`；本层按
    `saved_at DESC, id DESC LIMIT 1` 选择，避免运行内出现重复 operationId 行时结果不确定。列表与裁剪
    本来就按 `(saved_at DESC, id DESC)` 排序。
44. **`TrimHistoryBySource` 额外校验文档可见性**：基线私有 helper 只按 histories ownership 删除，调用前
    由 `createHistory` 已校验文档；本层导出的 `TrimHistoryBySource` 先做同一 documents 入口校验，
    不存在 / 不可见返回 `ErrDocumentNotFound`。每次仍只删一批 100 行（多出的行留给下一次调用）。
45. **personal 归属与可见性的基线特性**：`CreateHistory` 按 `history.ts:140` 写
    `user_id = editorIDs[0] ?? caller`。personal 模式下一次带非本人 `editorIDs` 的保存会把 `user_id`
    记为第一位 editor，从而该行在调用者的 personal scope 下不可见 —— 这是基线的可观察行为，测试锁定；
    store 不从输入接收调用者身份，scope 谓词始终取构造 options。
46. **`GetLatestHistory` 先校验文档**：基线 `DocumentHistoryModel.findLatestByDocumentId` 只套
    histories ownership；service 只在 `createHistory` 已校验 documents 后内联查询 latest。本层导出的
    latest 读取额外要求 documents 可见，避免 workspace 成员跨过 private 文档直接读到历史。
47. **`GetHistory` 的 head 校验与 `EditorData` 形状**：head 复用 `core.IsValidEditorData`（镜像
    `isValidEditorData.ts:4-11`）；仅当 `root.type === "root"` 且 `root.children` 为非空数组时返回
    `editor_data`，否则 nil。其他 JSON 形状（标量、空 children、缺 root）均按无效处理。
48. **不实现权限 / 删除 / 清理**：free-window `historySince` 由调用方 / API 传入（基线
    `routers/lambda/document.ts:57,303-329` 的 30 天窗口不在 store）；restricted-KB、资源权限 /
    RBAC、`delete` / `deleteByDocumentId` / `deleteAll`（`DocumentHistoryModel` 的删除方法）与
    RESTORE 后的历史清理均不在本层范围。

**AsyncTaskStore / File task-id 写入已知差异 / 限制（L3-18）**：

49. **创建时间戳来源**：基线 `AsyncTaskModel.create` 依赖数据库 `now()` 默认值；本层用注入
    `AsyncTaskStoreOptions.Clock` 显式写 `created_at` / `updated_at` / `accessed_at`（默认 `time.Now`），
    以便测试和调用方控制时间；UUID 仍由 PostgreSQL `gen_random_uuid()` 生成。
50. **空 `type` / `status` 写 NULL**：基线 TS 类型通常传非空枚举，但 schema 两列为可空 `text`。本层
    `CreateTask` / `UpdateTask` 将零值空串映射为 SQL NULL；`UpdateTask` 通过 `Optional` 区分未提供、
    显式值与清空。
51. **`UpdateTask` 不暴露所有权列且不返回 affected count**：`id` / `user_id` / `workspace_id` /
    `updated_at` 保持不可 patch（`updated_at` 恒由 clock 刷新）；基线的 `Partial<AsyncTaskSelectItem>`
    理论上可 spread 这些列，本层按 store 所有权约定收紧。缺失 / 越权返回 `ErrAsyncTaskNotFound`，而不是
    基线的无 returning 静默 0 行。
52. **`error` 为无损 JSON、`metadata` 仅对象 map**：`AsyncTaskRecord.Error` 使用 `any` 解码任意 jsonb
    （对象、字符串、数组等），写入侧用 `SetOptionalAny` / `ClearOptionalAny`；`Metadata` 沿用
    `map[string]any` 约定，非对象 JSON 读取为 nil，不能通过 `CreateTask` / `UpdateTask` 写入 JSON 数组或
    标量 metadata。schema 的 `metadata NOT NULL` 使显式清空返回 `WriteErrorInvalidInput`。
53. **workspace 成员共享任务**：`AsyncTaskStore` 严格按 `buildWorkspaceWhere`，workspace 模式只匹配
    `workspace_id`，不额外加 `user_id` 过滤；因此同一 workspace 成员可读写彼此任务，跨 workspace 与
    personal 模式仍隔离。若后续产品要求成员私有任务，需要先有 schema / 基线变化，不在本层发明。
54. **task-id 写入额外收紧 `agentShare` provenance**：基线 `FileModel.update` 只套 `ownership()`（含
    `is_deleted IS NOT TRUE`），不套 `fileMatchesAccessScope`；本层 `UpdateTaskIDs` 为与 `FileStore`
    读语义一致并避免对不可见文件写入，额外排除 metadata 带 `agentShare` 键的行。`IncludeTrashed`
    不放开写路径；缺失 / 不可见返回 `ErrFileNotFound` 而非 `0, nil`。
55. **只做 task-id 字段写入**：不实现文件创建 / 上传 / 删除 / `deleteMany` / `setVisibility` / S3
    签名，也不实现异步任务的列表、删除、认领、取消、队列 /worker 触发或 ConnectRPC；task-id 写入只依赖
    PostgreSQL 的两个 FK（`ON DELETE SET NULL`），不额外校验 task 的 type/status/scope。

**Chunk / Embedding 已知差异 / 限制（L3-24）**：

63. **`FindByFileID` 不继承 `files` 软删 /visibility**：与基线 `ChunkModel.findByFileId`
    （`chunk.ts:101-125`）一致，只 join `file_chunks` 并套 `chunks` + `file_chunks` scope，不 join
    `files`；因此已软删文件的既有 chunk 链接在文件硬删前仍可读。`FindByDocumentID` /
    `FindByKnowledgeBaseID` 是新扩展，额外 join `documents` / `files` 并要求未软删、文档可见性符合
    `readScope`；KB 查询还会校验 KB 自身可见且未软删，并同时检查文件 visibility。收紧 `FindByFileID`
    会改变基线行为，如需调整应单独评审。
64. **UUID / 时间戳生成位置**：基线 `bulkCreate` 用 DB default `gen_random_uuid()` / `now()`；本层在
    Go 侧为空 ID 生成 UUID，并用注入 `Clock` 显式写 `chunks` 与 link 表的时间戳，以保证返回顺序、可测试
    性与确定性。`EmbeddingStoreOptions` 不含 `Clock`，因为 `embeddings` 表没有时间戳列。
65. **`BulkCreateUnstructuredChunks` 不接受单行 workspace 覆盖**：基线
    `chunk.ts:62-68` 用 `p.workspaceId ?? this.workspaceId ?? null`，调用者理论上可把单行写到别的
    workspace；本层所有写入 scope 固定取 store options，避免跨租户写入。空输入不查库。
66. **`DeleteOrphanChunks` 按 caller scope 且同时检查 document 链接**：基线 `chunk.ts:74-93` 对全表
    查询 `file_chunks IS NULL`；本层只删除 caller scope 内既无 `file_chunks` 也无 `document_chunks`
    的 chunk，避免多租户误删以及误删仍被文档引用的行。多个 batch 的并发删除语义与基线不完全一致（单条
    参数化删除）。
67. **分页 / 顺序确定性**：`FindByFileID` 在基线 `chunks.index ASC` 后加 `chunks.id ASC` tie-breaker；
    `GetChunksTextByFileID` 加 `index, id` 排序（基线无 ORDER BY）；`CountByFileIDs` 按去重后的输入顺序
    返回（基线无 ORDER BY）；负 page 返回 `WriteErrorInvalidInput`（基线会交给 DB）。`FindByDocumentID`
    按 chunk index、page\_index、id 排序，`FindByKnowledgeBaseID` 按 chunk index、id 排序（均为扩展定义）。
68. **`document_chunks` / KB 查询和替换是原生扩展**：基线 `ChunkModel` 没有 document 或 KB 的 chunk
    读写方法；`document_chunks` 只被 `fileDeletion` 删除。本层覆盖真实 schema 的
    `BulkCreateDocumentChunks` / `FindByDocumentID` / `FindByKnowledgeBaseID` / `DeleteByDocumentID` /
    `ReplaceByDocumentID`，写入仅由 FK 检查父文档存在，读取时才做文档 / KB scope 与软删过滤；基线
    `file_chunks` 写入同样只依赖 FK 存在性。调用方（API/app）仍须先校验父资源权限，不能把 store 当权限层。
69. **Embedding 没有 upsert /update/status 方法**：基线 `EmbeddingModel` 只导出
    `create` / `bulkCreate`（`ON CONFLICT (chunk_id) DO NOTHING`）/ `delete` / `query` / `findById` /
    `countUsage`；`embeddings` 表也没有 `status` / `updated_at`。本层忠实保留 conflict-ignore 插入，
    不新造覆盖更新或状态机；任务状态归 `AsyncTaskStore`。新增的 `FindByChunkID` / `FindByFileID` /
    `DeleteByChunkID` / `DeleteByFileID` 明确标为扩展。
70. **vector 固定 1024 维且只接受 `float32`**：schema 为 `public.vector(1024)`；nil 写 SQL NULL，
    非 nil 必须 1024 个有限 `float32`（NaN / Inf 拒绝）。读取通过 `embeddings::text` 解析，维度不符会
    返回解码错误而不是截断；不引入 pgvector-go 依赖，也不实现 cosineDistance / HNSW /semanticSearch。
71. **未覆盖的外部能力**：不调用 embedding provider /model runtime，不触发 chunk/embedding 后台任务，
    不实现 `ChunkModel.semanticSearch` / `semanticSearchForChat` 的 ANN 排序，不新增 API /proto/
    ConnectRPC / ChunkService wiring；`unstructured_chunks` 只覆盖基线已有的 bulk insert，不发明读取 /
    清理方法。
72. **错误语义与 not-found**：nil store / nil DB → `ErrNilDB`；读错误 `%w` 传播，写错误经
    `mapWriteError` 归类为 `*WriteError`；chunk /embedding 的 `FindByID` 对缺失 / 越权返回
    `(nil, nil)`，Delete 返回 `(0, nil)`，不将 DB / 类型 / 约束错误伪装成 not-found；非法 UUID
    返回真实 DB 错误（写路径归类为 InvalidInput）。

**FileWriteStore 已知差异 / 限制（L3-30）**：

73. **软删与硬删分离**：基线 `FileModel.delete` / `deleteMany`
    （`file.ts:197-277,363-364`、`fileDeletion/index.ts:103-130,275-330`）硬删 `files` 行并级联
    chunk / 镜像文档 / async task / `global_files`；L3-30 的 `DeleteFile` / `DeleteFiles` 保留软删
    语义（可见 ordinary 行盖
    `is_deleted = true` + `deleted_at = Clock`（`trashStamp` 契约），不改 `updated_at`、不物理删除、
    不级联上述关联与 S3 对象），LOBE-754 新增 `HardDeleteFile` / `HardDeleteFiles` 对齐基线级联。
    软删行保留数据，`FileStore{IncludeTrashed: true}` 可读回；本层仍不提供回收站 restore / purge /
    `trash_items` 登记。硬删在传入 `FileHardDeleteOptions.ObjectDeleter` 时于事务提交前删除
    `Released` 行对应对象（失败回滚可重试）；未传 deleter 时仅返回 `Released` 行。
74. **写路径套用 ordinary `agentShare` provenance，比基线 `update` 更严**：基线 `FileModel.update`
    只套 `ownership()`（含 `is_deleted IS NOT TRUE`，但不排除 `agentShare`）；本层
    `UpdateFile` / `DeleteFile` / `DeleteFiles` 为与 `FileStore` ordinary scope 一致，额外排除
    metadata 含 `agentShare` 键（含 null / false）的行。该差异避免对不可见 provenance 行写入，已在
    测试中锁定。
75. **metadata 写侧剥离顶层 `agentShare`，非对象 JSON 原样保存**：`CreateFile` / `UpdateFile` 对对象
    metadata 剥离顶层 `agentShare`（对齐上传 / 更新路由的 `stripAgentShareFileProvenance`），非对象
    JSON（数组 / 标量 / JSON null）原样写入；nil / typed-nil map 写 SQL NULL。读取侧沿用
    `FileRecord.Metadata map[string]any`：仅 jsonb 对象解码，SQL NULL / JSON null / 数组 / 标量得到
    nil map。需要在读取侧无损读取数组 metadata 时须扩展 `FileRecord`，本层未改既有读取映射。
76. **`CreateFile` 只做元数据 + 可选 KB link**：不实现 `insertToGlobalFiles` / `global_files` 去重、
    `file_uploads` 会话 / 预签名 / S3 校验、`fileShare`；`KnowledgeBaseID` 非空时在同一事务写
    `knowledge_base_files`（失败整体回滚），不预先校验 KB 的可见性 / 权限（留给 app / API 层），
    仅受 FK 约束。`parent_id` 同样只依赖 FK（`documents` 存在性），不校验父子环 / 可见性。
77. **`UpdateFile` 可写列范围与返回**：只允许 `file_type` / `name` / `size` / `url` / `metadata` /
    `file_hash` / `source` / `parent_id` / `client_id` / `chunk_task_id` / `embedding_task_id` /
    `visibility`；`id` / `user_id` / `workspace_id` / `created_at` / `accessed_at` / `is_deleted` /
    `deleted_at` 不可 patch（基线 `Partial<FileItem>` 理论上可 spread）。每次更新（含空 patch）都推进
    `updated_at`；不额外模拟 Drizzle `accessed_at` 的 `$onUpdate` 副作用（与 `DocumentStore.Update`
    一致）。返回完整更新行，未命中返回 `(nil, nil)`（与 `DocumentStore.Update` 一致；既有
    `FileStore.UpdateTaskIDs` 仍保留 `ErrFileNotFound`，本任务不改其行为）。
78. **`DeleteFile` / `DeleteFiles` 返回 affected count，空输入短路**：`DeleteFile` 返回 0/1；
    `DeleteFiles` 空输入在 nil-db 检查之后、查库之前返回 `0, nil`，重复 id 去重，返回受影响行数；
    `FileDeleteOptions.RestrictToCreator` 对齐基线 `deleteMany`，workspace 非限制模式允许成员软删
    可见 public 行（与基线 ownership 一致）。未命中 / 已软删 / 越权返回 0，不返回 typed not-found。
79. **`QueryFiles` 在基线核心列表语义上增加显式筛选 / 分页**：基线 `FileModel.query` 忽略
    `parentId` / `fileType` / `limit` / `offset`（router schema 的 limit/offset 未下传），也不保证
    并列顺序；本层增加 `FileType`、`ParentID`、`Limit` / `Offset`、`Total` 并追加 `id ASC` 稳定
    tie-breaker（默认仍 `created_at DESC`）。`Keyword` 保留基线原始 ILIKE（`%` / `_` 不转义）；
    分类谓词逐项镜像 `buildFileCategoryFilter`（`pages` 恒空、未知值不约束）。未实现
    `knowledgeBaseId` join、`showFilesInKnowledgeBase`、`excludeKnowledgeBaseIds`、
    `callerAgentVisibility`、`sourceFilter`、`includeContentPreview`、`filesOnly`；返回完整
    `FileRecord`（基线为子集 + uploader join，本层不 join `users`）。
80. **`QueryFiles` 的 count 与 items 为两条语句**：与 `DocumentStore.QueryDocuments` 一致，不做同一
    快照事务；并发写可能让 `Total` 与当页 `Items` 有轻微偏差。空结果返回非 nil 空切片、`Total=0`；
    负 `Limit` / `Offset` 在查库前返回 `ErrInvalidInput`。
81. **错误映射与上下文**：所有写 / 查询 SQL 错误经 `mapWriteError`（不暴露 SQL 文本或绑定值；
    `Error()` 仅含操作、分类、SQLSTATE、约束名；`Cause()` 显式取原始错误）。`context.Canceled` /
    `context.DeadlineExceeded` 以 `%w` 传播；`DeleteFiles` 空输入短路不查库。nil store / nil DB 全部
    `ErrNilDB`，优先于空输入检查（与 `FileStore.FindByIDs` 一致）。
82. **未覆盖能力**：实际 S3 对象 I/O / edge 上传路由（预签名、对象客户端与
    `FileURLAccessor` 在 `internal/platform/storage` + `wiring` 实现；`file_uploads` 状态机由
    §12 的 `FileUploadStore` 实现）、`fileShare`、`trash_items`
    回收站登记 / restore / purge、`transferTo` / `copyToWorkspace`、
    `publishToWorkspace` / `setVisibility` 的 creator-only 校验、app 层权限 / 父节点 / KB 可见性校验、
    chunk / 解析 / embedding 连带处理、ConnectRPC / API 均不在本层。

## 8. 质量门禁

```bash
go test -p 1 -timeout 300s -count=1 ./internal/domain/knowledge/...
gofmt -l internal/domain/knowledge/store
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

本层未修改 `sqlc.yaml` / `db/queries/**` / 生成物，因此 `make gen-check` 保持零差异。

## 9. L3 User Memory store（`user_memory_*.go`）

本任务（LOBE-734）新增 `UserMemoryStore`，覆盖 `user_memories`、contexts、activities、identities、preferences、deprecated experiences、persona documents/histories 与 dossier-based context stories。基线：
`/home/hardy/Workspace/LobeHub/lobehub`（基线 SHA `a3f7da6488d6f4853836bf25dbd6989232e1709d`）。

### 9.1 基线 file:line 映射

| 基线位置 | 本层实现 | 语义 |
| --- | --- | --- |
| `packages/database/src/models/userMemory/where.ts:1-60` | `user_memory_store.go` `userMemoryVisibilitySQL` / `userMemoryChildParentSQL` | `user_id` 严格隔离；默认过滤 `is_deleted IS TRUE` 与 `state IN ('superseded','rejected')`；child 还要求父 memory 可见（context 支持 legacy `user_memory_ids`） |
| `model/create.ts:27-171`、`model/identities.ts:50-116` | `user_memory_store.go` `CreateMemory`、`user_memory_children.go` `Create*Memory` | 父 memory 与 child 单事务创建；`memory_` 12 位 ID；context 默认 `user_memory_ids=[memory.id]`、activities 默认 `pending`、identity 默认 `active`；identity relationship/type 归一 |
| `model/detail.ts:20-285` | `user_memory_query.go` `FindMemoryDetail`、`FindMemoryByID` | 按 layer 读取 child + 可见父 memory；`memory_layer` 不匹配返回 nil；`metadata.sourceId` 解析当前用户 topic source |
| `model/queryMemories.ts:19-560` | `user_memory_query.go` `QueryMemories` | layer 分页查询；categories/types/statuses/tags/q/states/relationships 过滤；历史按 capturedAt/updatedAt/type/scoreImpact/scorePriority/scoreUrgency/startsAt 排序；pageSize 1..100 |
| `model/search.ts:71-225`、`model/identities.ts:274` | `user_memory_query.go` `ListActivities/ListContexts/ListPreferences/ListIdentities` | recent 列表默认顺序与 parent 可见性；`GetIdentities` 默认无 limit |
| `utils/softDelete.ts`、`schemas/userMemories/base.ts` | `user_memory_store.go` `TrashMemory`/`RestoreMemory`/`UpdateMemory` | 软删同时写 `is_deleted=true` 与 `deleted_at`；恢复清回 NULL；状态可经 Update 流转并刷新 `updated_at` |
| `model/remove.ts:1-75`、`userMemory.ts:133` | `user_memory_store.go` `DeleteMemory`/`DeleteAllMemories`、`user_memory_children.go` `Delete*` | 硬删父 memory 由 FK 级联 child；context 删除 union(`user_memory_id`, `user_memory_ids`)；DeleteAll 清 persona 并把用户 topics 的 extraction status 重置为 `pending` |
| `model/contextStory.ts:40-205` | `user_memory_story.go` `ListContextStories`/`GetContextStory` | 只读 `synthesized_at`+`last_evidence_at` context；dossier counts/evidence 读 `user_memories_dossiers`/`activities`；500/1000/legacy cap 100 上限；workspace/agent scope 过滤 dossiers |
| `model/persona.ts:67-302` | `user_memory_persona.go` `UpsertPersona`/`GetPersona`/`ListPersonaVersions`/`RestorePersonaVersion`/`DeletePersona` | per-user `FOR UPDATE` 锁、版本递增、metadataPatch 合并、无变化不建 history、restore 以快照建新版本；18 位 NanoID；snapshot 缺失返回 `ErrPersonaSnapshotMissing` |
| `packages/types/src/asyncTask.ts`、`userMemory.ts:191` | `async_task_store.go` `FindActiveTaskByType` + `user_memory_store.go` `FindMemoryExtractionTask`/`UpdateMemoryExtractionTask` | 按 caller + workspace scope 读取 newest active/pending extraction task；超时状态由 app 层计算并写回 |

### 9.2 Scope / 错误 / 事务约定

- `UserMemoryStoreOptions{UserID, WorkspaceID, AgentID, Clock}` 每请求构造且不可变；主表/直接子表/persona 始终按 `user_id` 过滤（schema 没有 workspace/agent 列）；dossiers 在 personal scope 过滤 `workspace_id IS NULL AND agent_id IS NULL`，workspace/agent scope 按精确值匹配，避免跨 scope 证据泄漏。
- 所有写及查询数据库错误经 `mapWriteError` 归一：`23505/23P01` → conflict，`23503` → reference，`23502/23514/22001/...` → invalid input；`ErrNilDB` / 既有 `WriteError` 类型统一复用；错误消息不含 SQL 文本与绑定值。
- 多行写入使用 `BeginTx` + `defer Rollback`；context 删除/child 删除/DeleteAll/persona upsert 都在单事务内。`GetPersona` 无行返回 `(nil,nil)`；需要检测缺失的写/恢复路径返回 `ErrUserMemoryNotFound` / `ErrPersonaVersionNotFound`。
- JSONB 读取使用 `[]byte` 解码；text[] 通过 `to_jsonb(tags)` 读取以避免 database/sql 数组扫描限制；numeric 在 SELECT 中 cast 到 double precision。

### 9.3 真实 PG 测试

`user_memory_store_test.go`、`user_memory_persona_story_test.go` 复用本包 TestMain（临时库 `lobe_native_knowledge_store_*`，Goose 全量迁移，结束校验无残留），覆盖：

- 主表 CRUD、状态流转（rejected→active）、软删/恢复、跨用户隔离、重复冲突/FK 缺失/超长输入/取消 context、nil DB；
- context/activity/identity/preference/experience 事务创建、全部直接子表查询/详情/更新/删除、legacy context `user_memory_ids`、父记忆隐藏时 child 不可见、FK cascade；
- QueryMemories 的 categories/types/statuses/tags/q/state 过滤、score/capturedAt 排序、分页 total/page/pageSize、layer 与父 memory 层级不匹配排除；
- persona v1/v2/幂等 upsert、metadataPatch、history 排序、restore 生成新版本、snapshot 缺失、跨用户隔离、删除；
- context story 的 personal/workspace/agent dossier scope、legacy count cap、evidence topic source、dossier activityCount 汇总；
- DeleteAll 的 memory/persona 级联、topic 元数据重置、跨用户保留；extraction async task 读取/更新/跨用户隔离。

### 9.4 已知缺口 / 差异

- 不写 `*_vector*` 列、不做向量检索或图关系；`QueryMemories` 的 `q` 用文本子串匹配，不依赖 ParadeDB BM25。
- 不写 dossiers/entities/edges/operations/context_projects/entity_names；context story 只读 dossier/activity 既有行。
- `UpdateMemory` 对 non-trashed 的 hidden state 行开放状态恢复；`DeleteMemory` 可 purge 已软删的自有行，child delete 只命中可见父记忆。
- `CreateContextMemory` 对未显式传入的 context tags/associations 落空数组以对齐基线 create.ts；identity `labels` 由 API 层映射进 identity metadata（基线 router 忽略）。

## 10. Expertise 存储层（LOBE-735）

本层在既有 knowledge store 上新增 expertise 域的真实 PostgreSQL 存储（不修改既有
Document / KnowledgeBase / File / History / Chunk / AsyncTask 行为）：

| 文件 | 职责 |
| --- | --- |
| `expertise_records.go` | `ExpertiseStoreOptions`、scope 谓词（domain/workspace/insight/owner binding）、全部 record / input 类型、scan 解码与校验辅助 |
| `expertise_domain_store.go` | `ExpertiseDomainStore`：domains（`FindDomain` / `ListDomainsForAgent|Project|Owner` / `CreateDomain`（domain+binding 同事务）/ `CreateRuleGroup` / `UpdateDomain` / `DeleteDomain` 级联）、bindings（`ListBindings` / `CreateBinding` / `UpdateBinding` / `DeleteBinding`）、insights（`ListInsights` / `CreateInsight` / `DismissInsight`） |
| `expertise_lesson_store.go` | `ExpertiseLessonStore` 读与状态：`FindLesson`、`ListLessons`（hit 数排序+core/niche/unused tier）、`ListLessonHits`、`TeachLesson`、`ReviseLesson`、`ListLessonRevisions`（`salvaged_from_id` 链）、`RestoreLesson`、`RetireLesson`、lineage + `ListLessonSources` |
| `expertise_rule_write_store.go` | rules 写入：`CreateRule`（领域行锁 + P-nn 编号 + sortOrder min-1）、`UpdateRule`（wording versioned / switch 不 versioned）、`ReorderRule`、`MoveRule`（有 hits 时以 `salvaged_from_id` 重建）、`MergeRules`（计数汇总 + generalize revision + lineage hitRunCount）、`InsertMaterialRun` / `InsertMaterialHit`、`CommitDistilled`（单事务） |
| `expertise_rules_store.go` | `ListRules`（绑定 owner/scope/lessons/lineage 计数）与 `CountUndistilledRejectionRounds` |
| `expertise_metrics_store.go` | runs / hits / snapshots：`CreateRun`（max+1 或显式 index）、`CreateHit`、`SetHitDecision`、`CreateSnapshot`、`UpdateSnapshotFit`、`ListSnapshots` / `LatestSnapshots` / `SeriesForDomains` / `ReliabilitySeries` / `ListRuns` / `CountRuns` / `RunHumanFlags` / `LessonStats` / `LayerCounts` / `CanonAnchorCounts` |
| `expertise_portrait_store.go` | `ListLessonsWithRecent`（L0 portrait active lessons + 最近 outcome，排除 material run，topic title 左连接） |

### 10.1 基线 file:line 映射

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（冻结 `5270b46b30a`）。

| 基线对象 | 基线位置 | 本层实现 |
| --- | --- | --- |
| `expertise_domains` / `expertise_bindings` 等 8 表 schema | `packages/database/src/schemas/expertise.ts:123-835`；迁移 `0142_expertise_domain_tables.sql:1-322`、`0165`、`0171`、`0172`；native `db/schema.sql:2414-2630` | `expertise_records.go` 列常量/record/scan |
| domain scope（personal/workspace/private） | `packages/database/src/models/expertise/context.ts:27-28` | `expertise_domain_store.go` `FindDomain` 等使用 `domainPredicate` |
| `listDomainsBoundTo` / `ListDomainsForAgent/Project/Owner` | `domains.ts:41-109`；`index.ts:65-96` | `listDomainsBoundToQuery` 与公开方法（agent 先验证调用者可见性） |
| `findDomain` / `createDomain` / `deleteDomain` | `domains.ts:111-224` | `FindDomain` / `createDomainTx` / `DeleteDomain` |
| `createRuleGroup` / `updateRuleGroup` | `domains.ts:230-269` | `CreateRuleGroup` / `createRuleGroupTx` / `UpdateDomain` |
| `reachOf` / `sameReach` | `domains.ts:99-107`；`core/expertise.go` `ExpertiseReachKey` | `sameReachTx`（Move/Merge 守卫） |
| `teachLesson` / `reviseLesson` / `listLessonRevisions` / `restoreLesson` / `retireLesson` | `lessons.ts:22-214` | 同名 store 方法（revision/lineage 语义一致） |
| `createRule` / `insertMaterialRun` / `insertMaterialHit` / `reorderRule` / `moveRule` | `filing.ts:19-277` | `insertRuleTx` / `InsertMaterialRun` / `InsertMaterialHit` / `ReorderRule` / `MoveRule` |
| `listRules` / `countUndistilledRejectionRounds` | `rules.ts:43-259` | `ListRules` / `CountUndistilledRejectionRounds` |
| `listLessonSources` / `countHitsBySource` / `countLineageRuns` | `lineage.ts:29-230` | `ListLessonSources` / `hitsBySource` / `MergeRules` 内 lineage run 计数 |
| `updateRule` / `commitDistilled` / `mergeRules` | `packages/database/src/repositories/expertiseRules/index.ts:72-261` | `UpdateRule`（core.ApplyExpertiseRuleUpdate 计划）/ `CommitDistilled` / `MergeRules` |
| `ExpertiseModel` 指标查询 | `index.ts`（`latestSnapshots` / `seriesForDomains` / `reliabilitySeries` / `listLessonsWithRecent` / `lessonStats` / `layerCounts` / `canonAnchorCounts` / `setHitDecision` / `listInsights` / `dismissInsight`） | `expertise_metrics_store.go` + `expertise_portrait_store.go` + `expertise_domain_store.go` |

### 10.2 语义、错误与测试

- scope 与基线 `buildWorkspaceWhere` 一致：personal 为 `user_id = caller AND workspace_id IS NULL`；
  workspace 为 `workspace_id = ws AND (visibility IS NULL OR public OR (private/owner AND user_id = caller))`；
  topics/documents/agents 额外附加 `is_deleted IS NOT TRUE`；insights 表无 visibility 列，按
  `user_id + workspace_id IS NULL` 或 `workspace_id = ws` 过滤。
- 所有查询/写入均为参数绑定；写约束错误经 `mapWriteError` 分类为 `WriteError`
  （`ErrInvalidInput` / `ErrConflict` / `ErrReferenceViolation` / `ErrDatabase`），不携带 SQL
  文本或绑定值；`ErrExpertise*` 包装 `ErrNotFound`。
- 事务边界：`CreateDomain`（domain + binding）、`CreateRule` / `TeachLesson` / `UpdateRule` /
  `ReviseLesson` / `ReorderRule` / `MoveRule` / `MergeRules` / `InsertMaterialRun` /
  `InsertMaterialHit` / `CommitDistilled` / `CreateRun` / `CreateHit` / `CreateSnapshot` 均原子。
  domain/lesson 行锁用于编号、排序与合并并发安全（对齐基线 `FOR UPDATE`）。
- 真实 PG 测试：
  - `expertise_store_test.go`：domain 创建/作用域/绑定 CRUD/rule group/update/delete 级联、
    insights 排序与 dismiss、workspace 隔离、约束错误、nil DB/canceled ctx；
    metrics 的 run/hit/snapshot CRUD、冲突、跨 scope、`SetHitDecision`、统计、
    `ReliabilitySeries` 排除 material run、portrait recent outcome。
  - `expertise_lesson_store_test.go`：teach/revise/revision 链、create/update rule
    （wording versioned、switch 不 versioned）、reorder、move（零 hit 迁移与有 hit 重建 +
    `salvaged_from_id` 链）、reach 守卫、merge 计数/revision/lineage/hitRunCount、retire/restore、
    `ListRules` + undistilled rejection backlog、`CommitDistilled`（create/merge/new group、
    material run/hit、lineage sources）、错误与取消。

### 10.3 差异与缺口

- 未实现真实 LLM 抽取/拒绝/历史生成后台 workflow、River job、`retireStaleLessons` 定时任务
  与 `fillLessonDirections`（模型辅助分类）；`ExpertiseRun` 的 seed/反射调度编排也不在本层。
- 未实现 `expertise_lessons.compiled_criterion_id` 的编译连接（verify 编译由后续任务承接）。
- 文本长度/UTF-16 切分差异：`NormalizeExpertiseDomainSlug` 标题截断、`ExpertiseLessonTitleFromText`
  按 Go rune 而非 JS UTF-16 code unit 截断（ASCII 行为一致，含代理对字符时长度可能相差 1）。
- `tags` 在 Go record 中保留 `nil` 与空 slice 区别，proto 层映射为 repeated string，空/NULL
  在协议层不可区分。
- 基线 `teachLesson` 不锁 domain 行；本层统一锁 domain 行以避免并发 P-nn 编号冲突（语义增强）。
- 基线 `dismissInsight` / `updateRuleGroup` 对任意匹配行重复写；本层 `DismissInsight` 二次调用
  仍返回 true（幂等更新），`UpdateDomain` 无字段 patch 时仅刷新 `updated_at`。
- 删除 domain 依赖数据库外键级联（bindings/lessons/runs/hits/snapshots/insights 以及 lessons
  级联 revisions）；不执行额外的应用层清理。

## 11. Document FTS Sync Outbox 写入（LOBE-741）

`document_write.go` 的 Document 创建 / 更新 / 删除路径在业务行写入的同一
`database/sql` 事务内调用 `document_fts_outbox.go` 的
`enqueueDocumentFtsOutboxTx`，经 `queue.EnqueueSQLTx` 写入
`public.fts_search_sync_outbox`（entity 固定为 `documents`）。因此业务写失败或
outbox 写入失败会整体回滚，不存在业务行已提交而 outbox 行丢失的非事务窗口。

### 11.1 行为映射

基线事实来自 `/home/hardy/Workspace/LobeHub/lobehub`（`next`，冻结
`5270b46b30a`）：

| 本层实现 | 基线位置 | 说明 |
| --- | --- | --- |
| `Create` / `FindOrCreateFolder`（新建分支）/ `SyncFromFile` 的 `UPDATE` | `packages/database/src/repositories/ftsSearchSyncOutbox/captureInfrastructure.ts:47-107`、`:281-289` | `documents` AFTER INSERT / UPDATE OF 触发器；INSERT 优先级 10，UPDATE 在未改 `user_id`/`visibility`/`workspace_id` 时优先级 10 |
| `Update` | `captureInfrastructure.ts:47-107` | 行匹配并更新 `updated_at` 后入队优先级 10；`DocumentUpdate` 不接受 ownership 列且显式忽略 `Visibility`/`UpdatedAt`，因此本存储路径不会触发基线的优先级 0 分支 |
| `Delete` / `DeleteSubtree` / `DeleteAll` | `captureInfrastructure.ts:55, 98-107` | `DELETE ... RETURNING id` 收集实际删除的 document id，全部以优先级 0（破坏性变更）入队；未命中/不可见行不入队 |
| `enqueueDocumentFtsOutboxTx` → `queue.EnqueueSQLTx` | `packages/database/src/repositories/ftsSearchSyncOutbox/captureInfrastructure.ts:27-44` 与 `index.ts:324-360` | 复用同一 `INSERT ... ON CONFLICT (entity, document_id) DO UPDATE`：coalesce 为一行、`priority = LEAST(...)`、清空 attempts/dead_at/last_error/locked_until、`revision = nextval('fts_search_sync_revision_seq')`、`updated_at = now()` |

### 11.2 语义与边界

- `DocumentStore.Create`、`Update`、`SyncFromFile`、`Delete`、`DeleteSubtree`、
  `DeleteAll` 各自使用独立事务（`BeginTx` + `defer Rollback`）；outbox 行与
  documents 行同时提交或回滚。`FindOrCreateFolder` 命中已有 folder 时不写库、
  不入队；新建时走 `Create` 的同一事务。
- 无实际变更不入队：`Update` 未命中作用域行返回 `(nil, nil)`、`Delete` /
  `DeleteSubtree` / `DeleteAll` 未删除任何行时均在 enqueue 前返回；`SyncFromFile`
  无匹配行同样返回空结果且不入队。
- `wiring.DocumentWriter` / `RoomWriter` / `DocumentDeleter` 直接复用本存储方法，
  因此无需在 wiring 中重复入队。`RoomWriter` 的空 patch 分支
  （`buildDocumentUpdatePatch` 返回 `hasPatch=false`）不调用 `Update`，故不入队。
- LOBE-757 补齐了 KB / 文件关联写入路径：`KnowledgeBaseStore` 的 `Create` /
  `Update` / `Delete` / `DeleteAll` / `AddFilesToKnowledgeBase` /
  `RemoveFilesFromKnowledgeBase` 与 `FileWriteStore` 的 `CreateFile` / `UpdateFile`
  均在业务事务内入队 `knowledgeBases` / `files` / `documents`，详见 §11.4。

### 11.3 测试与缺口

- 真实 PG：`document_fts_outbox_test.go` 覆盖 create/update/revive/delete 的
  coalesce、优先级 10→0、revision 递增、subtree 全部删除 id（且不含越权/他人行）、
  无变更与越权路径不入队、`SyncFromFile` 入队，以及用故障触发器模拟 outbox 写入
  失败时 create/update/delete/subtree/deleteAll 全部回滚（outbox 无残留）。
- LOBE-757 新增 `knowledge_base_fts_outbox_test.go`：真实 PG 覆盖 KB create/update
  (`is_public` 变化 → 优先级 0)/delete/deleteAll、Add/Remove 文件关联 fan-out
  （`files` + 按 `file_id` 匹配的 `documents` 优先级 0，`knowledge_base_id` 更新
  优先级 10，workspace visibility 变化 0 / 未变化 10）、KB 删除级联 fan-out 与
  `documents.knowledge_base_id` 置空、FileWriteStore create/update/link，以及故障
  触发器下各写入路径（含 Add/Remove 的业务行、可见性同步与关联行）全部回滚。
- LOBE-819 新增 `user_memory_fts_outbox_test.go`：真实 PG 覆盖 `userMemories`
  create/update/trash/restore/delete、memory fanout、5 个 memory child 表的
  create/update/delete 与 `DeleteContext`、`DeleteAllMemories`、`personaDocuments`
  upsert/delete，以及故障触发器下 create/update/delete 全部回滚。
- 缺口：`agents` / `chatGroups` 等其它实体触发器、`FileWriteStore` 软删除（基线硬删除
  触发器路径不同）、identity 域 session/user 删除级联以及 Rust `lobe-fts-sync`
  消费/Elasticsearch 索引投影不在本层。

### 11.4 KB / 文件关联 outbox 覆盖（LOBE-757）

| 写入路径 | 基线触发器 | 本层入队 |
| --- | --- | --- |
| `KnowledgeBaseStore.Create` | `fts_search_sync_knowledge_bases` INSERT | `knowledgeBases:<id>` 优先级 10 |
| `KnowledgeBaseStore.Update` | 同上 UPDATE（`is_public`/`user_id`/`visibility`/`workspace_id` 变化 → 0） | 命中行入队 `knowledgeBases:<id>`；`is_public` 实际变化 0，否则 10；未命中/越权不入队 |
| `KnowledgeBaseStore.Delete` / `DeleteAll` | KB DELETE + `knowledge_base_files` 级联 DELETE + `documents.knowledge_base_id` FK SET NULL | `knowledgeBases:<id>` 0；链接 file id 的 `files:<id>` 与按 `file_id` 匹配的 `documents:<id>` 0；被置空的 `documents:<id>` 10（同 id 取最低优先级） |
| `KnowledgeBaseStore.AddFilesToKnowledgeBase` | `documents` UPDATE + workspace `files`/`documents` visibility UPDATE + `knowledge_base_files` INSERT | `documents` knowledge_base_id 更新 10；workspace 文件/文档 visibility 变化 0、未变化 10；链接插入的 file id 及其 mirror documents 0 |
| `KnowledgeBaseStore.RemoveFilesFromKnowledgeBase` | `documents` UPDATE + `knowledge_base_files` DELETE | 被清除 `knowledge_base_id` 的 documents 10；被删链接的 file id 及 mirror documents 0；无删除不入队 |
| `FileWriteStore.CreateFile` | `files` INSERT + 可选 `knowledge_base_files` INSERT | `files:<id>` 10；带 `KnowledgeBaseID` 时链接 fan-out 将同 row 取最低优先级 0 |
| `FileWriteStore.UpdateFile` | `files` UPDATE OF ... | `files:<id>`：visibility 实际变化 0，否则 10；未命中/越权不入队 |

所有路径均使用 `BeginTx` + `defer Rollback`，业务写与 outbox 写入在同一事务提交；
故障触发器下 Add/Remove/Create/Update/Delete 均整体回滚。去重、revision 递增、
priority 取最小与 dead-letter 复活沿用 `queue.EnqueueSQLTx` 的 upsert 语义。

### 11.5 messages / topics / userMemories outbox 覆盖（LOBE-819）

基线 `capture_fts_search_sync_*` 对消息、主题与用户记忆的覆盖在本任务补齐。共享实现位于
`internal/platform/ftsoutbox`：`EnqueueItemsTx` / `EnqueueIDsTx` 复用
`queue.EnqueueSQLTx` 的 upsert，`MessageUpdateItem` / `TopicUpdateItem` 复刻
`capture_fts_search_sync_change` 的搜索字段变化、消息可搜索性与 ownership 优先级判定，
`CollectCascadeTx` 在删除前展开 FK 级联删除集合。

| 实体 | 基线触发器语义（v2） | 本层写入路径与优先级 |
| --- | --- | --- |
| `messages` | INSERT 仅当 `role <> 'tool'` 且 content/summary 含非空白 → 10；UPDATE OF 搜索列（`agent_id,content,group_id,role,session_id,summary,thread_id,topic_id,user_id,workspace_id`）仅当旧/新至少一方可搜索且搜索列实际变化 → 10，`user_id`/`workspace_id` 变化 → 0；DELETE → 0（不做可搜索过滤） | `MessageStore.Create`/`BatchCreate`（10）；`Update` 的 Role/Content/Summary（10/0）；`Delete`/`DeleteMany`/`DeleteAll`/`Purge` 及 topic/thread/agent 级联（0）；`BatchMoveTopics`（10）；agent transfer（0/10）；soft-delete/restore 与 `parent_id` re-parent 不触发（v2 触发器不含这些列） |
| `topics` | INSERT → 10；UPDATE OF 9 个搜索列，仅实际变化 → 10，ownership 变化 → 0；DELETE → 0 | `Create`/`BatchCreate`、`BranchAtMessage`、`DuplicateTopic`、`ImportTopic`、goal handoff（`insertTopic`）、`Update`、`MarkRead`、`CancelRateLimitContinuation`、`SettleRunningOperation`、`BatchMoveTopics`；`Delete`/`BatchDelete`/`DeleteAll`/`Purge` 与 agent purge / workspace delete 级联（0）；soft-delete/restore 不触发（v2 不含 `deleted_at/is_deleted/updated_at`） |
| `userMemories` + fanout | INSERT → 10；UPDATE OF `captured_at,details,memory_category,memory_layer,status,summary,tags,title,updated_at,user_id`（含 `updated_at`，故 Go 的 `UpdateMemory`/`TrashMemory`/`RestoreMemory` 均入队 parent）；DELETE → 0；fanout 在 INSERT、UPDATE（除 `updated_at` 的同一列集合）与 DELETE 上将引用该 memory 的 fanout 行按同优先级入队 | `CreateMemory`/`insertMemory`（10 + fanout）；`UpdateMemory`（10，有 fanout 字段时 fanout）；`TrashMemory`/`RestoreMemory`（仅 parent 10，fanout 不触发）；`DeleteMemory` 与 child 删除（parent 0 + fanout 0）；`DeleteAllMemories`（全部 parent 0 + fanout 0 + persona 0） |
| `memoryContexts` / `memoryPreferences` / `memoryActivities` / `memoryIdentities` / `memoryExperiences`、`personaDocuments` | 各表 INSERT / UPDATE OF（含 `updated_at`）→ 10，DELETE → 0 | `Create*Memory`（10）、`Update*`（10）、`Delete*` / `DeleteContext`（0）、`UpsertPersona` / `RestorePersonaVersion`（10）、`DeletePersona` / `DeleteAllMemories`（0） |

- 所有路径都在业务写入的同一 `database/sql` 事务内完成 outbox 入队；outbox 写入失败时
  业务行、关联行与 outbox 一起回滚。重复写/删除由 `queue.EnqueueSQLTx` 的
  `ON CONFLICT (entity, document_id)` 合并为一行、取最低 priority 并递增 revision。
- `userMemories` 的 `UpdateMemory` 始终追加 `updated_at`，因此主触发器必然触发；fanout
  仅在 `captured_at/details/memory_category/memory_layer/status/summary/tags/title` 被
  patch 时触发，与基线 fanout 触发器列集合一致。

## 12. FileUploadStore（LOBE-762）

`file_upload_store.go` 实现 `public.file_uploads` 控制面状态机，对齐基线
`packages/database/src/models/fileUpload.ts`（`FileUploadModel`）、
`apps/server/src/services/fileUpload.ts`（`FileUploadService` / sweep constants）与
`apps/server/src/routers/lambda/upload.ts`。对象字节不经过 store；真实 S3/multipart
操作在 `internal/domain/knowledge/wiring`（§15）与 `api.UploadServiceHandler` 中编排。

### 12.1 导出 API 与基线映射

| 本层（`file_upload_store.go`） | 基线 | 语义 |
| --- | --- | --- |
| `NewFileUploadStore` / `FileUploadStoreOptions` | `FileUploadModel` constructor / `ownership`（`fileUpload.ts:13-24`） | `user_id` + `workspace_id` 精确作用域：personal 要求 `workspace_id IS NULL`，workspace 同时要求 `user_id` 与 `workspace_id`；`SessionTTL` 默认 2h、`CleanupLease` 15m、`TerminalRetention` 7d（`FILE_UPLOAD_*` 常量） |
| `Initiate` / `InitiateUploadInput` | `reserveUpload`（`fileUploadReservation.ts:34-110`）、`FileUploadModel.create` / `findActiveByPathname` / `touchActive` | 同 scope + 同 size + 同 partSize 的 active 行幂等续期；其他 scope、size/partSize 不一致或 cleaning 行返回 `ErrUploadConflict`；已过期 active 行返回 `ErrUploadExpired`，不通过续期复活；插入遇并发唯一索引冲突时重读并按同一规则处理 |
| `FindByID` / `FindLatestByPathname` | `findLatestByPathname` | 仅返回调用方 ownership 内行；缺失或越权返回 `(nil, nil)`，不泄露存在性 |
| `TouchActive` | `touchActive` | 仅 active 且未过期行续期 `expires_at` / `updated_at`；过期返回 `ErrUploadExpired`，终态/cleaning 返回 `ErrUploadInvalidTransition` |
| `AttachMultipartUpload` | `attachMultipartUpload` | active 行写入 `multipart_upload_id`；重复同 id 幂等，已有不同 id 返回 `ErrUploadConflict`，过期返回 `ErrUploadExpired` |
| `Fail` / `Abort` | `claimActiveForCleanup` + `release` | 将 active 行置为 `cleaning`（失败清理 / 显式取消共用），供上层删除 multipart 与对象；cleaning 返回原行以供重试，released/expired 幂等返回，settled 返回 `ErrUploadInvalidTransition` |
| `MarkReleased` / `MarkExpired` | `markReleased` / `markExpired` | 仅 `cleaning → released` 或 `cleaning → expired`；同终态幂等；其他迁移返回 `ErrUploadInvalidTransition` |
| `ClaimExpired` | `claimExpiredBatch`（当前 scope 版本） | 仅领取本 scope 内 `active AND expires_at <= now` 或超过 `CleanupLease` 的 `cleaning` 行，`FOR UPDATE SKIP LOCKED`；active 行迁至 cleaning，供上层清理后 `MarkExpired` |
| `DeleteTerminal` | `deleteTerminalBatch`（当前 scope 版本） | 仅删除本 scope 内 `settled` / `released` / `expired` 且 `updated_at <= now - TerminalRetention` 的行，`FOR UPDATE SKIP LOCKED`、最多 500 行；不删除关联 `files` 行 |
| `Complete` | `createFile` + `findLatestByPathnameForUpdate` + `settle`（`upload.ts:320-370`、`fileUpload.ts:80-96`） | 单个事务内 `FOR UPDATE` 锁定 upload，校验 active/未过期，调用 `FileWriteStore.createFileTx` 写 `files`（含 FTS outbox 与可选 `knowledge_base_files`），再写 `settled` / `completed_at` / `file_id`；任一步失败整体回滚，upload 保持 active 可重试 |
| `List` / `FileUploadListParams` | `FileUploadModel` 查询能力扩展 | 按 ownership scope、status 列表、`pathname` 前缀过滤；按 `created_at DESC, id DESC` 排序；可选 `Limit` / `Offset` 并返回 pre-pagination `Total` |

### 12.2 状态机与幂等 / 冲突 / 过期

合法迁移仅包括：

- `active → settled`：`Complete` 成功，且 File 元数据同事务创建；
- `active → cleaning`：`Fail` / `Abort` / `ClaimExpired`；
- `cleaning → released`：显式取消清理完成；
- `cleaning → expired`：TTL/lease 清理完成。

`settled` 行不能被 `Fail` / `Abort` / `MarkReleased` / `MarkExpired` 改写；`released` /
`expired` 为终态。`Complete` 对已 `settled` 行再次调用时校验请求元数据与既有 `files`
行一致（类型/名称/size/URL/hash/source/parent/client/visibility/metadata，以及显式 KB
link；`chunk_task_id` / `embedding_task_id` 由 LOBE-777 在 settle 后写入，仅当重放请求
显式提供时才比较），完全一致返回同一 file，不一致返回 `ErrUploadConflict`，不会重新插入
`files` 行。schema 没有 `failed` 状态：操作/对象清理失败通过 `active → cleaning` 或保持
`cleaning` 等待 lease 重试表达，不使用非法状态值。

错误映射：`ErrUploadNotFound` / `ErrUploadConflict` / `ErrUploadExpired` /
`ErrUploadInvalidTransition` 均为 typed sentinel；`mapWriteError` 仍负责 SQLSTATE
分类与上下文错误传播，不泄露 SQL 或绑定值。

### 12.3 真实 PG 测试

- `file_upload_store_test.go`：`TestFileUploadStoreStateMachineScopeAndExpiry` 覆盖
  创建/读取/续期、size/partSize 与跨用户路径冲突、多用户/多 workspace 作用域隔离、
  personal↔workspace 隔离、multipart 绑定幂等与冲突、合法/非法迁移、`ClaimExpired`
  领取与终态幂等、过期后 Touch/Attach/Complete/Initiate 拒绝、List 过滤/前缀/分页；
  `TestFileUploadStoreCompleteCreatesFileAndRollsBack` 覆盖 Complete 创建 File + KB link、
  重放幂等、冲突重放拒绝、缺失 KB 时 file/upload 整体回滚、修正后重试成功；
  `TestFileUploadStoreValidationAndNilDB` 覆盖 nil DB 与非法入参。

### 12.4 与基线的差异 / 缺口

- 不实现真实 S3 I/O、multipart HTTP 流式上传、`file_uploads` 后台周期 sweeper 或 edge 路由；
  `ClaimExpired` 只提供当前 scope 的领取原语，调度由后续装配/worker 负责；
- 不实现上传配额、`global_files` 去重、病毒扫描、RAG embedding；store 不自行编排
  文档解析/Chunk 自动工作流（LOBE-777 在 `wiring`/`api` 的 CompleteUpload 接线中调用
  `FindOrCreateByFileID` + `ChunkStore.ReplaceByDocumentID` 完成，见 §15）。
- `file_uploads` schema 只保存 `multipart_upload_id` 与 `multipart_part_size`，不新增分片表；
  分片 ETag/Size 由对象存储 `ListParts` 与 `Complete` 校验，数据库不持久化逐分片元数据；
- `Complete` 对已存在 `files.file_hash` 仍只依赖 FK 约束，不自动写入 `global_files`。

## 13. Document social stores（LOBE-769）

`document_comment_store.go`、`document_like_store.go`、`document_share_store.go`、
`file_share_store.go` 实现 `public.document_comments` / `public.document_comment_mentions`、
`public.document_likes`、`public.document_shares`、`public.file_shares` 的真实 PostgreSQL 持久化与原语，
对齐基线 `packages/database/src/models/{documentComment,documentLike,documentShare,fileShare}.ts`、
`apps/server/src/routers/lambda/{documentComment,documentLike}.ts` 与
`packages/business-server/src/lambda-routers/{pageShare,fileShare}.ts`；表结构以冻结
`db/schema.sql` 为准，不改 schema。

### 13.1 导出 API

- `DocumentCommentStore`（`NewDocumentCommentStore(db, DocumentCommentStoreOptions{UserID, WorkspaceID, Clock})`）：
  `Create(CreateDocumentCommentInput)`（幂等键 `(document_id, author_user_id, client_id)`、根/回复解析、
  回复丢弃 anchor、mention 同事务写入）、`Update(id, DocumentCommentUpdate)`（仅 live 作者，可 content/editorData
  与 mention 集合 diff）、`Delete(id, DocumentCommentDeleteOptions{OverrideAuthorScope})`（有回复根 soft tombstone：
  content `''` + editor_data NULL + deleted_at + 清 mention；叶节点 hard 删除，若父为 tombstone 且无剩余子节点则一并
  清理；返回 `"hard" | "soft" | ""`）、`FindByID`（含 tombstone，附 mentioned_user_ids）、
  `ListThreads`（根按 `(created_at,id)` 升序 keyset 分页、`Anchored *bool` 过滤、live replyCount）、
  `ListReplies`（升序 keyset、首屏 `Total` 为 live 回复数）、`ListAnchors`、`Summary`（live 计数）、
  `FilterActiveWorkspaceMemberIDs`（按输入保序去重，过滤 active `workspace_members` 并排除调用者本人）。
  分页默认 20/50、上限 50，游标为 `RFC3339Nano|uuid`。
- `DocumentLikeStore`（`NewDocumentLikeStore`）：`Like` / `Unlike`（文档 `FOR UPDATE` 行锁 + 唯一
  `(document_id,user_id)` 幂等、返回 post-write `DocumentLikeSummary`）、`Summary`（`FOR SHARE`）；
  summary 含 `Total`、`Liked`、最多 `DocumentLikeSummaryLikersLimit=200` 个 `Likers`（仅 id/username/full_name/avatar）。
- `DocumentShareStore`（`NewDocumentShareStore`，带 `ShareTTL`）：`CreateShare(documentID, visibility, permission)`、
  `GetByDocumentID`、`UpdateShare(documentID, DocumentShareUpdate)`、`DeleteShare`（受影响行数）、
  `GetSharedDocument(documentID, accessUserID)`；`DocumentShareRecord` 暴露 `ExpiresAt`/`Expired`，
  公共投影 `DocumentShareAccessRecord` 不含 share id / workspace id / share owner id。
- `FileShareStore`（`NewFileShareStore`，带 `ShareTTL`）：`CreateShare(fileID, visibility, config, metadata)`
  （CSPRNG 22 字符 base64url token、`user_id` 保留文件创建者、`ON CONFLICT (file_id)` 返回已有 share）、
  `GetByFileID`、`UpdateShare(fileID, FileShareUpdate)`（visibility/config/metadata 可选 patch）、`DeleteShare`、
  `GetSharedFile(shareID, accessUserID)`；公共投影 `SharedFileRecord` 不含 share token / owner id /
  object URL / config / metadata。

### 13.2 作用域、权限与过期语义

- 评论/点赞：`WorkspaceID` 必须非空（否则 `ErrInvalidInput`），所有读写以 `workspace_id = store.workspaceID`
  隔离；文档目标要求 live（`is_deleted IS NOT TRUE`）且 ordinary provenance（排除 document/file 顶层
  `agentShare` 键）。评论父评论必须同 workspace、同 document；不同 document/缺失返回
  `ErrDocumentCommentParentNotFound`。点赞读/写以 `(document_id, workspace_id)` 计数并过滤，跨 workspace
  文档返回 `ErrDocumentNotFound`。
- share 所有权谓词对齐基线 `buildWorkspaceWhere`：personal scope 为 `user_id = caller AND workspace_id IS NULL`，
  workspace scope 仅要求 `workspace_id = 当前 workspace`（workspace 内成员共享管理 share 行）；文件 share 的
  `user_id` 始终保持文件创建者，文档 share 创建者为调用者。创建 share 时文档要求可见（visibility 作用域）且
  live、文件要求可见且 live，均排除 `agentShare` provenance。`document_shares` / `file_shares` 的 `visibility`
  是 share 语义（`private|link`），不参与 workspace 行可见性过滤；文档 share `permission` 仅接受
  `read|comment|edit`。
- 过期：冻结 schema 没有 expiry 列，store 通过 `ShareTTL`（handler 级 `WithSocialShareTTL`，默认 0=不过期）
  按 `created_at + TTL` 派生 `ExpiresAt` 与 `Expired`；`GetSharedDocument` / `GetSharedFile` 在过期时返回
  `ErrShareExpired`，管理读 `GetByDocumentID`/`GetByFileID` 仍返回记录并标记 expired，删除/重建可恢复。
  公共解析规则：文档 owner（`documents.user_id`）始终可读，非 owner 需 `visibility=link`；文件 share
  `user_id` 为 owner 可读，其他调用者需 `visibility=link`；非 owner 成功访问 link share 时原子递增
  `page_view_count` 并返回新值，owner 访问不计数。
- 公共解析要求资源 live 且排除 `agentShare` provenance；硬删文档/文件外键级联清理对应 share/like/comment。

### 13.3 错误哨兵

`ErrDocumentCommentNotFound` / `ErrDocumentCommentParentNotFound`（wrap `ErrNotFound`）、
`ErrDocumentCommentForbidden`、`ErrDocumentShareNotFound` / `ErrFileShareNotFound`（wrap `ErrNotFound`）、
`ErrDocumentShareConflict` / `ErrFileShareConflict`、`ErrDocumentShareForbidden` / `ErrFileShareForbidden`、
`ErrShareExpired`；复用 `ErrNilDB` / `ErrInvalidInput` / `ErrDocumentNotFound` / `ErrFileNotFound` /
`WriteError`。错误不包含 SQL、绑定值或驱动原文。

### 13.4 真实 PG 测试与差异

`document_comment_store_test.go`（评论/回复/mention 过滤与 diff/幂等/tombstone/分页/anchors/summary/override/级联）、
`document_like_store_test.go`（幂等/取消/并发唯一/计数/scope/级联）、
`document_share_store_test.go`（创建/重复/冲突/个人↔workspace 隔离/可见性/过期/计数/撤销/级联）、
`file_share_store_test.go`（token 格式/创建重复/冲突/config+metadata patch/过期/owner 非 owner 视图/级联），
均使用 `store` 包真实 PG17 临时库 `lobe_native_knowledge_store_*` 与 `DROP DATABASE ... WITH (FORCE)` 清理。

与基线的差异/缺口：schema 无 expiry 列，故 expiration 是 handler/store TTL 策略而非逐 share 持久化字段；
public file share 响应不回显 share token/config/metadata/存储 URL（基线 `SharedFileData` 含 shareId 与
accessor 派生 URL，本层留给后续 S3/edge 装配）；文档 share 公共响应不回显 workspace id/share 行 id；
游标采用 RFC3339Nano|uuid（基线为 PG text 时间戳|id，均不透明）；create 冲突且已有 share 不在 caller
ownership 内时返回 conflict sentinel（基线 model 可能返回 null）；评论 mention 仅从 `editorData` 的
member mention 节点提取（不解析 markdown fallback）；通知/实时事件/评论活动投递不在本层。
## 14. KnowledgeBase 高级生命周期操作（LOBE-770）

新增 `knowledge_base_ops.go`、`knowledge_items_reorder.go`、`knowledge_tree_health.go`
与 `agent_spaces.go`，全部落在 `KnowledgeBaseStore` 上，复用其 `UserID` /
`WorkspaceID` 作用域（personal: `user_id = caller AND workspace_id IS NULL`；
workspace: `workspace_id = ws AND (visibility IS NULL OR public OR (private/owner AND
user_id = caller))`）与 `is_deleted IS NOT TRUE` 过滤。

### 14.1 基线 file:line 映射

| Store 方法 | 基线实现 | 语义 |
| --- | --- | --- |
| `SetVisibility(ctx, id, visibility)` | `packages/database/src/models/knowledgeBase.ts` `setVisibility` | 事务内 creator-only 翻转入库；仅当 visibility 变化时更新 KB 行与 `updated_at`；无论是否变化都把 creator 名下的 linked files（含 `updated_at`）与匹配 documents（`knowledge_base_id = id OR file_id IN linkedFileIds`，不改 `updated_at`）同步到目标 visibility；foreign-owned 行不动；返回 KB 行是否变化（基线 `returning` 行集） |
| `TransferTo(ctx, id, targetWorkspaceID, targetUserID, targetVisibility)` | 同文件 `transferTo` + `resolveAvailableName` | 事务内：作用域内查 KB；非空目标 workspace 经 `ensureTargetWorkspaceExistsTx` 校验存在（缺失返回 `ErrTargetWorkspaceNotFound`，wraps `ErrNotFound`）；目标作用域重名追加 ` (n)`；KB / `knowledge_base_files` / linked `files` / 匹配 `documents` 的 `user_id`、`workspace_id` 全部迁移；仅目标为 workspace 且给定 visibility 时覆盖；linked files 更新 `updated_at`、documents 不更新；返回原 id |
| `CopyToWorkspace(ctx, id, targetWorkspaceID, targetUserID, targetVisibility)` | 同文件 `copyToWorkspace` + `resolveAvailableName` | 事务内：作用域内查 KB；非空目标 workspace 经 `ensureTargetWorkspaceExistsTx` 校验存在（缺失返回 `ErrTargetWorkspaceNotFound`）；复制 KB（name/description/avatar/type/is_public/settings 原样；目标为 workspace 且有 visibility 时覆盖，否则目标 `public`）；按父子拓扑复制 documents（基线谓词不筛 `is_deleted`，软删源行也复制为活跃行；`client_id=null`、`file_id=null`、`metadata.duplicatedFrom`、父 id 重映射、`knowledge_base_id` 映射仅针对被复制的 KB）；复制 linked files（`chunk_task_id/embedding_task_id/client_id=null`、`metadata.duplicatedFrom`、`parent_id` 经 document 映射）；复制 `knowledge_base_files` 链接；回填 copied document 的 `file_id` |
| `ReorderItems(ctx, params)` | `packages/database/src/repositories/knowledge/index.ts` `reorderItems` | 事务内：KB 不可见返回 `(false, nil)`；同级列表按 file/document UNION 查询（file arm 含隐藏 source / agentShare / workspace visibility 过滤，document arm 排除 `source_type='file'`/`file_id IS NOT NULL`/`agent-tool-results`）；按 `custom`/`name`/`createdAt`/`size`/`updatedAt` 与 asc/desc 排序（folder 优先；`custom` 用 `metadata.sortOrder`，nulls last）；执行 folder/file 分组、前后插入与 folder↔file 边界移动；回写 `documents.metadata.sortOrder` 与（linked）`files.metadata.sortOrder = (index+1)*1000`，不改 `updated_at`；未知 target 返回 `(true, nil)` |
| `InspectDocumentTree(ctx, kbID)` | `packages/database/src/repositories/knowledge/treeHealth.ts` `inspectDocumentTree` | 递归 CTE：`library_file`（`knowledge_base_files`）→ `member`（`knowledge_base_id = kb OR file_id IN library_file`，按调用者 scope + 未软删）→ `reachable`（root 向下）→ `candidate`（`parent_present`、`filed_elsewhere`）→ `broken` → `walk`（512 深度、路径判环）→ `cycle_member`；返回 `cycle[]`、`orphan[]`（仅 parent 不在库内）与 `unreachable`（broken 行总数，含子节点） |
| `ReRootUnreachableDocuments(ctx, kbID)` | 同文件 `reRootUnreachableDocuments` | 调用 `InspectDocumentTree`，对 cycle + orphan 的唯一 top id 在事务内 `parent_id = NULL`，`updated_at = GREATEST(date_trunc('milliseconds', clock_timestamp()), updated_at + 1ms)`；对返回的 `file_id` 同步清空 `files.parent_id`；返回 `len(ids)` |
| `AgentSpaces(ctx)` | `packages/database/src/repositories/agentSpace/index.ts` `AgentSpaceRepository.list` | `agents_knowledge_bases` join `knowledge_bases` join `agents`；要求 agents 与 KB 都在调用者 scope 且未软删、`kb.type='agent'`、`kb.settings -> 'owner' ->> 'id' = agents.id`；按 `agents.updated_at DESC` 返回 `{id, agent_id, title, avatar, description, background_color}` |

### 14.2 事务、FTS outbox 与回滚

- 每个写操作（`SetVisibility`、`TransferTo`、`CopyToWorkspace`、`ReorderItems`、
  `ReRootUnreachableDocuments`）都在单个 `BeginTx` 内完成，`defer Rollback`；任何一步失败
  都不会留下部分写入。
- FTS outbox 与业务写同事务：
  - `SetVisibility`：KB/files/documents 变更按 destructive priority 0 入队；
  - `TransferTo`：KB、`knowledge_base_files` fan-out（files + mirror documents，priority 0）、
    files/documents（priority 0）；
  - `CopyToWorkspace`：新 KB、copied files、copied documents（priority 10）；
  - `ReorderItems`：被更新 documents/files（priority 10，metadata-only）；
  - `ReRootUnreachableDocuments`：被修复 documents/files（priority 10）。
- 回滚测试通过临时触发器强制 `UPDATE documents` / `INSERT knowledge_base_files` 失败，
  验证业务行与关联行完整回滚；触发器在 `t.Cleanup` 中删除。

### 14.3 真实 PG 测试

`knowledge_base_ops_test.go` 与既有 `main_test.go` 临时库
`lobe_native_knowledge_store_<pid>_<token>_main`（全量 Goose 迁移、结束 DROP 并校验
无残留）：

- `TestKnowledgeBaseStoreSetVisibilityReconcilesCreatorContent` /
  `TestKnowledgeBaseStoreSetVisibilityPersonalScope`：workspace/personal 成功、creator
  linked files/documents 同步、foreign/unrelated 不动、幂等调用保留 KB `updated_at`
  且仍修复漂移内容、非 creator/跨 workspace 不生效、无效 visibility `ErrInvalidInput`、
  FTS outbox 优先级。
- `TestKnowledgeBaseStoreTransferToScopeAndName` /
  `TestKnowledgeBaseStoreTransferToRollback`：workspace→workspace（重名 ` (1)`、
  ownership/visibility/updated_at、所有关联行）、→personal（重名 ` (1) (1)`、忽略
  targetVisibility）；缺失/越权 `ErrNotFound`；非法 visibility `ErrInvalidInput`；事务
  回滚。
- `TestKnowledgeBaseStoreCopyToWorkspaceGraph` /
  `TestKnowledgeBaseStoreCopyToWorkspaceRollback`：copy 到 workspace（KB 字段、文件/
  文档/链接图、`duplicatedFrom`、parent/file_id 重映射、保留非源 KB 归属、`is_public`
  与 settings 复制）、copy 到 personal（默认 public、workspace NULL）、缺失/非法入参、
  链接插入失败整图回滚。
- `TestKnowledgeBaseStoreReorderItemsCustomAndBoundary` /
  `TestKnowledgeBaseStoreReorderItemsRollback`：custom asc 排序与 `sortOrder` 回写、
  folder/file 边界移动、未知 target 静默成功、跨 workspace `(false,nil)`、非法入参、
  `updated_at` 不变、文档更新失败回滚。
- `TestKnowledgeBaseStoreTreeHealthAndRepair`：环（self + 2-cycle）、孤儿、子节点计数、
  `filed_elsewhere` 排除、`unreachable=6`、`repaired=4`、mirror file parent 清理、
  trashed/他人/跨库文档不受影响、修复后归零。
- `TestKnowledgeBaseStoreAgentSpacesScopeAndOrdering`：personal/workspace 作用域、
  public/private agent 与 space、trashed 排除、`settings.owner.id` 匹配、按
  `agents.updated_at DESC` 排序、跨用户隔离。
- `TestKnowledgeBaseStoreTargetWorkspaceNotFound`（LOBE-832）：`TransferTo`/`CopyToWorkspace`
  目标 workspace 不存在返回 `ErrTargetWorkspaceNotFound`（`errors.Is(..., ErrNotFound)` 也成立）
  且知识库/文件/文档/链接零写入。
- `TestKnowledgeBaseStoreCopyAndTransferSoftDeletedDocuments`（LOBE-832）：`CopyToWorkspace`
  复制软删源文档（含 knowledge_base_id 与 file_id 匹配）为活跃副本并保留 `duplicatedFrom`；
  `TransferTo` 搬运软删行并保留 `is_deleted`。

### 14.4 已知差异 / 缺口

- store 层只负责数据与作用域，不执行 RBAC/creator/dedicated/目标 workspace 权限判断；
  这些由 `api` + `wiring.KnowledgeBaseAccess` 完成（见 `../api/README.md` §12）。目标
  workspace 存在性校验是数据前提：store 事务内预检并返回 `ErrTargetWorkspaceNotFound`。
- `CopyToWorkspace` 沿用基线不筛 `is_deleted` 的行为，软删源文档复制为活跃副本；`TransferTo`
  同样搬运匹配到的全部行（含软删行）；真实 PG 测试（`kb_contract_ops_test.go`）固定该语义。
- `ReorderItems` 的 natural sort 在 Go 侧实现（与基线 SQL `naturalNameKey` 相同编码），
  不受数据库 collation 影响；PostgreSQL `lower()` 与 Go `strings.ToLower` 在极端 Unicode
  大小写映射上可能存在细微差异。
- 不实现基线 `AgentSpaceRepository.ensure` / `migrateBatch` / `ejectSkillFilesWithTx`：
  它们属于 agent document 空间迁移/后台流程，不在本任务范围。
- 存储配额（`businessFileTransferStorageCheck`）由 API 层可注入 `app.FileTransferStorageChecker`
  端口在 Transfer/Copy 写前调用（默认 nil 不检查，见 API README §12.5 #3），store 不实现 billing；
  `deleteWithFiles` 文件对象清理已在 store 的 Delete/Purge 路径（§17）。

## 15. 入库文档幂等创建（LOBE-777）

`store/document_ingest.go` 新增：

```go
func (s *DocumentStore) FindOrCreateByFileID(
    ctx context.Context,
    input CreateDocumentRecord,
) (*DocumentRecord, bool, error)
```

行为：

1. 校验 `DocumentStore` / DB / access scope；`input.FileID` 为空或纯空白返回
   `*WriteError{Kind: WriteErrorInvalidInput}`（`errors.Is(err, ErrInvalidInput)`）。
2. 开启单事务，先 `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`，参数为
   `"parseFile:" + fileID`，与基线 `DocumentService.parseFile` 的文件级串行化一致。
3. 在事务内用与 `FindByFileID` 相同的谓词复查：ownership/visibility scope、
   `is_deleted IS NOT TRUE`、`notFileBackedPlaceholder`、ordinary file-reference
   provenance；命中返回 `(record, false, nil)` 并提交。
4. 未命中则复用 `createDocumentTx` 插入（`id` / `slug` 默认、scope metadata 剥离
   `agentShare`、`workspace_id` 归一化、`visibility` 默认 `public`、返回 summary 列并回填
   content/editor_data/pages），同事务 `enqueueDocumentFtsOutboxTx` 入队后提交，返回
   `(record, true, nil)`。

并发/重放保证：同一 `file_id` 的并发或重复调用经 advisory lock 串行化，最多插入一行；
错误经 `mapWriteError` 包装，上下文取消/超时仍可用 `errors.Is` 判断。

`file_upload_store.go` 的 `settledFileMatchesInput` 补充：settle 后由 ingest 写入的
`files.chunk_task_id` / `embedding_task_id` 在重放请求未显式提供时不再导致
`ErrUploadConflict`，对齐基线上传重试不比较 async task id 的行为；显式提供不同 task id
仍冲突。

真实 PG 测试 `store/document_ingest_test.go`（`lobe_native_knowledge_store_*` 临时库）：

- `TestDocumentStoreFindOrCreateByFileIDIdempotent`：首次创建字段/outbox/计数、重放返回
  同一行且不改标题/不新增行、既有可见文档直接复用、workspace 成员复用 public 文档；
- `TestDocumentStoreFindOrCreateByFileIDConcurrent`：4 个并发调用同一 file id，仅 1 次
  `created=true`，全部返回同一 document id，DB 仅 1 行；
- `TestDocumentStoreFindOrCreateByFileIDValidation`：缺失/空白 file id 返回
  `WriteErrorInvalidInput`，nil DB 返回 `ErrNilDB`，预取消 context 返回
  `context.Canceled`。

与基线的差异：`FindOrCreateByFileID` 是原生扩展方法（基线逻辑内嵌在
`DocumentService.parseFile`），把 advisory lock、复查与创建合并到 store 事务中；不修改
schema，不新增唯一约束（由 advisory lock 保证本路径串行化）。

## 16. 入库 embedding 写入与文档 chunks 文本读取（LOBE-784）

```go
func (s *EmbeddingStore) BulkUpsert(ctx context.Context, inputs []EmbeddingInput) (int64, error)
func (s *ChunkStore) GetChunksTextByDocumentID(ctx context.Context, documentID string) ([]ChunkTextRecord, error)
```

- `EmbeddingStore.BulkUpsert`：与 `BulkCreate` 共用单事务分批写入（每批 500），冲突目标
  `chunk_id`，`ON CONFLICT (chunk_id) DO UPDATE SET embeddings = EXCLUDED.embeddings,
  model = EXCLUDED.model WHERE embeddings.user_id = EXCLUDED.user_id AND
  embeddings.workspace_id IS NOT DISTINCT FROM EXCLUDED.workspace_id`；保留原行 id/client_id，
  重复运行不新增行，内容/模型变化原地更新，跨作用域不覆盖他人行；同批重复 chunk id 返回
  `WriteErrorInvalidInput`；维度/有限值仍由 `encodeEmbeddingVector` 校验，失败整批回滚。
- `ChunkStore.GetChunksTextByDocumentID`：对应基线 `getChunksTextByFileId` 的文档版本，
  按 `chunks.index ASC NULLS LAST, chunks.id ASC` 读取 `document_chunks` 关联 chunks，
  过滤空文本并按基线把 `Table` chunk 拼接 `text_as_html` 后缀；chunks/document_chunks/documents
  均应用 caller scope，软删文档不返回。

真实 PG 测试：`embedding_store_test.go`（`TestEmbeddingStoreBulkUpsertUpdatesAndIsIdempotent`）
覆盖插入/原地更新/保留行 id 与 client_id/重复幂等/跨用户保护/重复 chunk id/多批回滚/
nil DB；`chunk_store_test.go`（`TestChunkStoreGetChunksTextByDocumentID`）覆盖排序/空文本过滤/
Table 后缀/软删与跨用户隔离/nil DB。与基线差异：`BulkCreate` 保持 `DO NOTHING` 语义不变，
自动 embedding 使用新增的 `BulkUpsert` 以满足「重复不重复插入、内容变更时更新」。


## 17. LOBE-799 存储清理闭环：Document / KnowledgeBase 级联对象与过期上传 scope

新增/扩展：

```go
type DocumentDeleteOptions struct {
    RestrictToCreator bool
    RemoveGlobalFile *bool
    ObjectDeleter    FileObjectDeleter
    IncludeTrashed   bool
}
func (s *DocumentStore) DeleteSubtree(ctx, id string, options ...DocumentDeleteOptions) (int64, error)
func (s *DocumentStore) PurgeSubtree(ctx, id string, options ...DocumentDeleteOptions) (int64, error)

type KnowledgeBaseDeleteOptions struct {
    RestrictToCreator bool
    RemoveGlobalFile *bool
    ObjectDeleter    FileObjectDeleter
    IncludeTrashed   bool
}
func (s *KnowledgeBaseStore) Purge(ctx context.Context, id string) (int64, error)

type FileUploadCleanupScope struct { UserID, WorkspaceID string }
type FileUploadCleanupScopeQuery struct {
    Now time.Time; CleanupLease, TerminalRetention time.Duration; Limit int
}
func ListFileUploadCleanupScopes(ctx, db, query FileUploadCleanupScopeQuery) ([]FileUploadCleanupScope, error)
```

- **Document 语义映射**：`DeleteSubtree` 对应基线 `DocumentService.deleteDocument`（`apps/server/src/services/document/index.ts:643-685`）：
  递归删除可见 `custom/folder` 子树；删除每个文档 `file_id` 关联文件；删除被删除文件夹下
  `files.parent_id` 的可见文件；文件删除复用 `hardDeleteFilesTx`（与 `HardDeleteFile(s)` 同一事务内
  级联），最后删除 `documents` 行并入队 FTS outbox。`files.parent_id` 作用域使用标准 workspace
  scope（不被 public-agent visibility 收紧，对齐基线 `new FileModel(db, userId, workspaceId)`）；
  只删除当前用户/workspace 可见的 live ordinary 文件，他人、跨 workspace、私有他人文件、软删文件与
  `agentShare` provenance 文件均不删除，外部/`internal://` URL 由 deleter 跳过。
- **软删 vs 硬删 / 回收站 purge**：普通 `DeleteSubtree` 只处理 live 文档（根/子节点均过滤
  `is_deleted IS NOT TRUE`）与 live 文件；软删文档默认不可见且返回 0，软删文件行/对象保留（基线
  `FileModel.delete` 走 `buildWorkspaceWhere(notTrashed)`）。`PurgeSubtree` 为回收站 purge 钩子，置
  `IncludeTrashed` 后在 caller scope 内一并删除软删文档、软删文件并释放对象，仍不跨用户/workspace。
- **KB `deleteWithFiles` 语义映射**：`Delete` / `DeleteAll` 对齐基线
  `KnowledgeBaseModel.deleteWithFiles` / `deleteAllWithFiles`（`packages/database/src/models/knowledgeBase.ts:719-803`）：
  事务内先锁 scope 内 live KB，随后按 `knowledge_base_files` 的 caller scope 聚合，只选「所有可见
  link 都指向本次目标 KB 集合」的 exclusive file ids（共享给幸存 KB、软删 KB 或 scope 外 link 的文件
  保留），调用 `hardDeleteFilesTx` 物理删除文件行并级联 chunks/镜像文档/async task/global files/
  object deleter，再删除 KB 行与既有 FTS fanout/outbox；`documents.knowledge_base_id` 仍由 FK
  `SET NULL` 解绑。`DeleteAll` 先锁全部 live scope KB，因此多 KB 共享文件在整批删除时也会被回收；
  `Delete` 逐个调用时后删除的 KB 会重新评估 exclusive 文件（与基线顺序调用等价）。`Purge` 对
  soft-deleted KB 使用 `IncludeTrashed` 删除其软删文件并释放对象。
- **对象删除原子性/失败语义**：对象删除在 DB 事务提交前执行；`ObjectDeleter` 返回错误时整笔事务
  回滚并返回 `*store.ObjectCleanupError`，文档/KB/文件/global 行均保持原状，修好存储后重试即可。
  若对象已成功删除而后续 DB commit 失败，行仍在而对象缺失，重试时 deleter 把已缺失对象视为幂等
  no-op（`InMemoryObjectStorage`/`FileObjectDeleter` 的 `storage.ErrObjectNotFound` 语义）并完成
  落库；部分对象删除失败时已删除对象不回滚（外部对象存储无法随 DB 回滚），但 DB 行完整回滚，
  重试幂等完成。未传 `ObjectDeleter` 时退化为 DB-only（与 `FileService` 旧行为一致，调用方负责清理）。
- **过期上传 scope 发现**：`ListFileUploadCleanupScopes` 只读查询有「expired active / stale cleaning /
  terminal past retention」行的 distinct `(user_id, workspace_id)`，供 wiring runner 对每个 actor
  scope 调用现有 `SweepExpiredUploads`；不改变 `file_uploads` 状态机，失败行仍留 `cleaning` 由
  `CleanupLease` 后重试。

真实 PG 测试：`store/cleanup_cascade_test.go` 覆盖 Document 多文件/文件夹锚定文件/软删文件与 purge/
跨用户与跨 workspace 越权/对象删除失败回滚重试/重复调用幂等、KB exclusive vs 共享/软删/他人文件、
DeleteAll 与 Purge、对象失败回滚重试。

已知缺口：不实现真实 S3 集群、周期调度守护进程、对象存储 GC 或文档协同 room 清理；`DeleteAll`
仍按 live scope KB 集合预聚合，极端并发下与基线一样由行锁/重试兜底。

## 18. LOBE-816：Document 可见性 / transfer / FileUpdate 镜像同步

### 18.1 新增方法

| 方法 | 基线位置 | 语义 |
| --- | --- | --- |
| `DocumentStore.SetVisibility(ctx, id, visibility)` (`document_visibility.go`) | `DocumentModel.setVisibility` (`document.ts:618-690`) | 事务内 `UPDATE documents SET visibility, updated_at=nextDocumentUpdatedAtExpr` 限定 `id + user_id=caller + readScope + is_deleted IS NOT TRUE`，未命中返回 `ErrDocumentNotFound`；配对 `files` 行按 caller+scope（不筛 visibility）镜像 visibility/updated_at；`works` 行按 `resource_type='document' + resource_id + scope + is_deleted IS NOT TRUE` 镜像 visibility/updated_at；documents/files 各写 destructive FTS outbox；返回 `[id]` |
| `DocumentStore.TransferTo(ctx, documentID, targetWorkspaceID, targetUserID, targetVisibility, forbidForeignRows)` (`document_transfer.go`) | `DocumentModel.transferTo` (`document.ts:805-935`) | 事务 BFS collectSubtree（ownership scope+not trashed）→ 锁全部子树行 FOR UPDATE → 可选 foreign 检查（他人 doc / comment author 为 NULL 或他人 / 他人 like / 他人 anchored file，返回 `ErrDocumentTransferForeignRows`）→ target scope slug 冲突 `-1..-99` 再 `UnixMilli` fallback → 迁移 documents ownership/visibility（`updated_at` 单调）；target workspace 时迁移 comments（保留 `updated_at`）、comment mentions、likes、histories workspace；target personal 时删除 comments（mentions 级联）与 likes、histories 改 `user_id=target, workspace_id=NULL`；anchored files 迁移 ownership/visibility/updated_at；documents/files 写 destructive FTS outbox；返回子树 ids |
| `syncDocumentsFromFileTx` (`document_sync_from_file.go`) | `DocumentModel.syncFromFile` (`document.ts:577-611`) | 与 `DocumentStore.SyncFromFile` 相同谓词（readScope + ordinary document/file provenance + NOT EXISTS agent import copy），`Name` 同写 title/filename、`ParentID` set/clear parent_id、`updated_at` 单调；不自行入队/提交，由 `FileWriteStore.UpdateFile` 在同一事务收尾（files/documents outbox） |

### 18.2 测试与差异

- API 真实 PG 测试覆盖 `SetVisibility`（documents/files/works 镜像、权限行 staged/清理、幂等）、
  `TransferTo`（workspace/workspace、personal、slug 冲突、comments/mentions/likes/histories/files、
  source/target permissions、foreign docs/comments、owner override、目标 private）、
  `UpdateFile` mirror sync（多 mirror、slug/id parent、detach、metadata-only、self/cycle、FK 回滚、
  workspace public 同步）；见 `../api/README.md` §20.3。
- 差异：transfer 不调用 `businessFileTransferStorageCheck`（无配额子系统）、不触发资源事件/room；
  target workspace 不存在仍由 `DocumentStore.TransferTo` 的 FK/DB 错误路径处理（KB 的
  `TransferTo`/`CopyToWorkspace` 已改为显式 `NotFound` 预检，见 §14.4 与 API README §12.5 #9）；
  `SetVisibility` 的 works 更新
  使用数据库 `now()` 而非应用时钟（基线 Drizzle `$onUpdate new Date()` 为应用时钟近似）。

## 19. 回收站登记 / 恢复 / purge（LOBE-824）

`store/trash.go` 新增 knowledge 根资源的统一回收站持久化原语，复用既有 scope/access 谓词
与清理管线；写 `public.trash_items` 与源表在同一事务（purge 的硬删/对象清理复用现有实现）：

| 方法 | 语义 |
| --- | --- |
| `DocumentStore.TrashDocumentSubtree(ctx, id)` | 事务内按 caller readScope+access 递归选中 live 文档及 `custom/folder` 子文档（CTE，可见性与 `is_deleted IS NOT TRUE`），统一 stamp `is_deleted=true/deleted_at`，写 document root（`meta{kind,private,childCount}`）与子文档 child registry；已 trashed 在 caller scope 幂等 re-register；跨 user/workspace/private/agentShare/trashed parent 隔离 |
| `DocumentStore.RestoreTrashedDocument(ctx, id)` | 校验 root 在 scope 且 `is_deleted IS TRUE`；`parent_id` 指向 trashed 文档返回 `ErrTrashParentTrashed`；清除 root + `root_id` registered child 的软删双列并删除 registry root（children FK cascade） |
| `DocumentStore.PurgeTrashedDocument(ctx, id, opts...)` | 校验 trashed root 后调用 `PurgeSubtree`（IncludeTrashed）清理子树文档、doc.file_id/文件夹 anchored files、chunks/镜像文档/async tasks/global_files/对象；随后删除对应 document/file registry 行（仍存在的源行不误删） |
| `FileWriteStore.TrashFiles(ctx, ids)` | 事务内锁定 caller scope+access 的 live ordinary files，stamp 并登记 file root（`meta{kind,size,private}`）；缺失且无既有 registry root 返回 `ErrFileNotFound`；重复入 bin 幂等 |
| `FileWriteStore.RestoreTrashedFile(ctx, id)` | 校验 trashed file 在 scope/access；`parent_id` trashed 返回 `ErrTrashParentTrashed`；清软删双列并删 registry root |
| `FileWriteStore.PurgeTrashedFile(ctx, id, opts...)` | 校验 trashed 后调用 `HardDeleteFiles(IncludeTrashed)` 复用 chunks/mirror documents/async tasks/global_files 与 ObjectDeleter 级联；再清理 file registry root |
| `KnowledgeBaseStore.TrashKnowledgeBases(ctx, ids)` / `RestoreTrashedKnowledgeBase` / `PurgeTrashedKnowledgeBase` | 事务内 stamp/登记 KB root（`meta.private`）；恢复清双列 + root；purge 复用 `KnowledgeBaseStore.Purge`（exclusive files + 对象 + 文档解绑）并清理 KB/file orphan registry |

私有快照：knowledge trash 写 `meta.private`（直接按 own `visibility IN (private,owner)`；
document 额外检查 `knowledge_base_id` 指向的 KB visibility）；缺失父/对象在统一
`trashPrivateRootSQL` 中 fail-closed。错误：`ErrKnowledgeBaseNotFound`、
`ErrTrashParentTrashed`、`ErrTrashScopeConflict`；`ObjectCleanupError` 仍由既有对象清理
路径返回，统一 service 映射为 `blocked` 并保持源行/registry 可重试。

真实 PG 验证由 `../api/README.md` §18 与 `internal/domain/conversation/api/
unified_trash_pg_test.go` 覆盖（document subtree/KB exclusive file/file chunk+
mirror+global+object 清理、失败回滚重试、跨 scope），并回归既有 `cleanup_cascade_test.go`
与 `cleanup_closure_pg_test.go`。

