# knowledge/store — Document 与 KnowledgeBase 读模型（L3-8 / L3-10）

本目录是 `knowledge` 限界上下文的**读侧存储**，包含两部分：

- **L3-8（store A）**：从真实 PostgreSQL `public.documents` / `public.files` 读取调用者作用域内的
  文档，并实现基线 `DocumentModel.isAncestorOf` / `isFileOnParentChain` 的递归 CTE。
- **L3-10（store B）**：从 `public.knowledge_bases` / `public.knowledge_base_files` / `public.files` /
  `public.documents` 读取 KnowledgeBase 读模型，对齐基线 `KnowledgeBaseModel` 的 `findById` / `query` /
  `countFileUsage` / `hasForeignLinkedRows` / `findExclusiveFileIds`。

全部基线事实来自只读基线 `/home/hardy/Workspace/LobeHub/lobehub`（`next`，LOBE-608 冻结
`5270b46b30a`），行号即该 commit。本层不做写入（create/update/move/delete/ 回收站恢复 / 转移 / 复制）、
KnowledgeBase 写侧 / 成员权限、文件上传 / 附件解析、RAG、API/ConnectRPC。核心规则仍在
`internal/domain/knowledge/core`，本层只实现读端口与基线查询语义。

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
}

type DocumentRecord struct {
    ID, KnowledgeBaseID, ParentID, FileID, FileType, UserID string
    WorkspaceID, Visibility, Title, Filename         string
    Metadata                                           map[string]any
    SoftDeleted                                        bool
    DeletedAt                                          *time.Time
    CreatedAt, UpdatedAt                               time.Time
}

func NewDocumentStore(db *sql.DB, opts DocumentStoreOptions) *DocumentStore

func (s *DocumentStore) FindByID(ctx context.Context, id string) (*DocumentRecord, error)
func (s *DocumentStore) FindByIDWithTrashed(ctx context.Context, id string) (*DocumentRecord, error)
func (s *DocumentStore) FindByIDs(ctx context.Context, ids []string) ([]*DocumentRecord, error)
func (s *DocumentStore) IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error)
func (s *DocumentStore) IsFileOnParentChain(ctx context.Context, fileID, nodeID string) (bool, error)

func NewDocumentParentLookup(store *DocumentStore) *DocumentParentLookup

type DocumentParentLookup struct{} // 实现 core.DocumentLookup
var _ core.DocumentLookup   = (*DocumentParentLookup)(nil)
var _ core.FileParentLookup = (*DocumentStore)(nil)
```

约定：

- `DocumentStore` 构造后不可变，可并发使用；调用方按请求构造实例（`UserID` / `WorkspaceID` /
  `CallerAgentVisibility` 不跨请求共享）。
- SQL NULL 的 `KnowledgeBaseID` / `ParentID` / `FileID` / `WorkspaceID` / `Title` / `Filename`
  映射为空字符串；`SoftDeleted` 仅在 `is_deleted IS TRUE` 时为 true；`Metadata` 仅在 jsonb 为
  对象时解码为 map（SQL NULL、JSON `null` 与非对象 JSON 得到 nil map；作用域判断仍在 SQL 内完成）。
- `FindByID` 不存在、不可见、已删除返回 `(*DocumentRecord)(nil), nil`；数据库 / 上下文错误用 `%w`
  原样包装，绝不转成 not-found。
- `FindByIDWithTrashed` 仅跳过 `is_deleted IS NOT TRUE`，作用域 / 可见性 /agent-share provenance
  仍生效；`IncludeTrashed: true` 让普通 `FindByID` 采用同样语义。
- nil `*sql.DB` 返回 `ErrNilDB`；nil `*DocumentParentLookup` 或其 store 返回
  `ErrNilDocumentStore`。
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
- 基线 `DocumentAccessScope` 还有 `agentShare` 变体（按 `shareId/topicId/visitorUserId` 匹配
  provenance，见 `documentVisibility.ts:10-20`、`fileVisibility.ts:29-49`）；本任务只交付**普通**
  作用域，不提供 `agentShare` 访问作用域（不发明更宽松权限，见 §7）。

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
- **与基线一致，CTE 不加 workspace /visibility/provenance /trash 过滤**，只沿 `parent_id` /
  `file_id` 走链。`AssertValidDocumentParent` 先通过带作用域的 `FindByID` 验证父节点，再调用
  `IsAncestorOf`；`AssertValidFileParent` 在基线中同样不预查父节点。真实 PG 测试
  `TestParentWalkMatchesBaselineUnscopedSemantics` 明确锁定了 “跨 workspace / 已删除行仍在链上” 的基线
  行为。若后续要收紧，必须先作为差异评审，不能静默改变。

## 5. SQL 访问方式与安全

采用直接 `database/sql` + 参数化 SQL（`*sql.DB`，生产用 pgx v5 stdlib 驱动；测试同仓库其它 store 用
`pgx/v5/stdlib`），**不引入 sqlc 生成物**，原因：

- 本层只读且查询集很小（单条查找、批量查找、两条递归 CTE）；`FindByIDs` 需要可变长度 `IN` 占位符，
  `IncludeTrashed` /personal/workspace /public-agent 分派也只需 3 个固定作用域片段。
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

## 7. 明确未做 / 已知差异与限制

**未做（后续任务）**：

- 写入路径：`create` / `update` / `move` / `delete` / 回收站恢复 / 清理、事务与事件。
- KnowledgeBase 写侧与权限读写：`create` / `update` / `delete` / `deleteAll` / `setVisibility` /
  `publishToWorkspace` / `transferTo` / `copyToWorkspace` / `deleteWithFiles` / `deleteAllWithFiles` /
  `addFilesToKnowledgeBase` / `removeFilesFromKnowledgeBase` / 成员权限。
- `files` 模型与文件上传 / 附件解析；`resolveAttachments`、RAG/chunk/embedding。
- API / ConnectRPC /proto/ 路由；顶层 `knowledge/ports.go` re-export；`ListChildren` 及列表 / 搜索。
- `agentShare` 访问作用域（按 share/topic/visitor 匹配 provenance 的 `DocumentAccessScope` 变体）。

**Document 已知差异 / 限制**：

1. **CTE 不做作用域过滤**：与基线一致（见 §4）；调用方必须先用带作用域的读取把关入口，尤其
   `AssertValidFileParent` 在基线中不预先校验 `parent.id` 的可见性。
2. **`FindByIDs` 顺序**：按输入顺序返回并对重复 id 去重；基线 `inArray` 无 `ORDER BY`，顺序不确定。
3. **`agentShare` 访问作用域未实现**：当前仅支持 `ordinaryDocumentAccessScope` 的文档 / 文件 provenance
   排除，绝不实现更宽松匹配。
4. **Metadata 解码**：只把 jsonb 对象解码为 `map[string]any`；非对象 JSON 得到 nil map（数据库层 jsonb
   本身不会非法），不返回解码错误；作用域判断不受影响。
5. **读取列子集**：`DocumentRecord` 不含 `content` / `editor_data` / `pages` 等大字段，也不含
   `source_type` / `source` / `slug` / `description` / `created_by_agent_id`；当前 core 与任务要求的最小集
   已覆盖。
6. **找不到 / 不可见统一返回 `(nil, nil)`**：没有 typed not-found 错误（与 core `DocumentLookup` 约定一致）。
7. **无内置 statement timeout**：超时 / 取消由调用方 `context.Context` 控制（测试验证锁等待会被取消）；
   未在连接上修改 `statement_timeout` 会话参数。
8. **`FindByIDs` 占位符数量**：按 id 个数生成 `$1..$n`，极大输入会触及 PostgreSQL 参数上限；当前无分块 /
   分页（基线同样一次性 `inArray`）。

**KnowledgeBase 已知差异 / 限制**：

9. **`Query` 返回完整列**：基线 `query`（`knowledgeBase.ts:214-227`）只 select 一个子集（不含
   `workspace_id` / `client_id` / `accessed_at` / 回收站列）；本层 `Query` 与 `FindByID` 共用完整投影，
   新增列是超集，过滤 / 排序语义不变。
10. **无分页 /limit/keyword /parentId**：基线 `query` 只接受 `callerAgentVisibility` 与 `visibility`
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

## 8. 质量门禁

```bash
go test -timeout 300s -count=1 ./internal/domain/knowledge/... ./internal/kernel/...
gofmt -l internal/domain/knowledge/store
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

本层未修改 `sqlc.yaml` / `db/queries/**` / 生成物，因此 `make gen-check` 保持零差异。
