# knowledge/store — Document 读模型与父链递归 CTE（L3-8 knowledge store A）

本目录是 `knowledge` 限界上下文 A 的 **Document 读侧存储**：从真实 PostgreSQL
`public.documents` / `public.files` 读取调用者作用域内的文档，并实现基线
`DocumentModel.isAncestorOf` / `isFileOnParentChain` 的递归 CTE。全部基线事实来自只读基线
`/home/hardy/Workspace/LobeHub/lobehub`（`next`，LOBE-608 冻结 `5270b46b30a`），行号即该 commit。

本层不做写入（create/update/move/delete/回收站恢复）、知识库模型、文件模型/附件、RAG、
API/ConnectRPC。核心规则仍在 `internal/domain/knowledge/core`，本层只实现其读端口与基线查询语义。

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
- `FindByID` 不存在、不可见、已删除返回 `(*DocumentRecord)(nil), nil`；数据库/上下文错误用 `%w`
  原样包装，绝不转成 not-found。
- `FindByIDWithTrashed` 仅跳过 `is_deleted IS NOT TRUE`，作用域/可见性/agent-share provenance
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

## 2. 作用域 / 可见性 / 软删除映射

基线：`DocumentModel.ownership` / `readScope`（`packages/database/src/models/document.ts:139-153`）、
`buildWorkspaceWhere` / `buildScopeWhere` / `normalizeWorkspaceId`
（`packages/database/src/utils/workspace.ts:88-176`）、`notTrashed`
（`packages/database/src/utils/softDelete.ts:20`）、`TRASH_AWARE_TABLES`（包含 `documents`，
`workspace.ts:20-45`）。

| 输入 | 基线语义 | 本层 SQL |
| --- | --- | --- |
| `WorkspaceID == nil` 或去空白后为空（personal） | `user_id = caller AND workspace_id IS NULL`（visibility 被忽略） | `user_id = $n AND workspace_id IS NULL`（`CallerAgentVisibility` 在 personal 模式不生效） |
| workspace，普通调用者 | `workspace_id = ws AND (visibility IS NULL OR visibility = 'public' OR (visibility IN ('private','owner') AND user_id = caller))` | 同左，参数化 `$n` / `$n+1` |
| workspace，`CallerAgentVisibility == "public"` | `workspace_id = ws AND (visibility IS NULL OR visibility = 'public')` | 同左；只压紧，不检查 `user_id` |
| `CallerAgentVisibility` 为 `"private"` / 空 / 其它 | 不收紧，走标准过滤（基线只精确判断 `'public'`） | 同左 |
| 软删除（默认） | `is_deleted IS NOT TRUE`：`NULL` / `false` 可见，`true` 不可见 | 同左；`IncludeTrashed` / `FindByIDWithTrashed` 时去掉该谓词 |
| 非空 `WorkspaceID` | `normalizeWorkspaceId` 做 `trim`；空白视为 personal | `strings.TrimSpace` 后按空/非空分派 |

说明：

- `db/schema.sql` 中 `documents.visibility` 为 `TEXT DEFAULT 'public' NOT NULL`，当前 schema 无法插入
  NULL；SQL 仍保留 `visibility IS NULL` 分支以对齐基线对历史行的兼容。真实 PG 测试通过临时
  `DROP NOT NULL` 验证该分支后恢复约束。
- `owner` 虽然不在 Drizzle 的 `enum(['private','public'])` 中，但基线 `buildScopeWhere` 将其视为
  creator-scoped；本层原样处理并用测试锁定。
- 个人/团队隔离完全由 `workspace_id` 匹配判断，与基线一致（不检查 workspace 成员关系；成员权限由上层
  身份/资源权限决定）。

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
- 文件侧子查询只按 `files.id = documents.file_id` 关联，与基线一样**不**对 `files` 行做 workspace / user
  过滤；因此引用“他人 workspace 文件且该文件带 agentShare provenance”的文档同样被排除。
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

- 起点 `nodeID` 为 depth 1，计入自身（self 算祖先/自身 page 命中）。
- depth 1..512 共 512 个节点被访问，即最多向上走 511 跳：512 节点链中 `depth_001` 是
  `depth_512` 的祖先，`depth_000` 不是。
- 环（`a→b→a` 或自指）在第 512 层被截断，查询会在有限步数内返回，不会挂起。
- 参数全部绑定（`$1` / `$2`），支持 `context.Context` 取消/超时（pgx 发送取消请求，阻塞中的查询可被
  及时中止；见测试）。
- **与基线一致，CTE 不加 workspace / visibility / provenance / trash 过滤**，只沿 `parent_id` /
  `file_id` 走链。`AssertValidDocumentParent` 先通过带作用域的 `FindByID` 验证父节点，再调用
  `IsAncestorOf`；`AssertValidFileParent` 在基线中同样不预查父节点。真实 PG 测试
  `TestParentWalkMatchesBaselineUnscopedSemantics` 明确锁定了“跨 workspace / 已删除行仍在链上”的基线
  行为。若后续要收紧，必须先作为差异评审，不能静默改变。

## 5. SQL 访问方式与安全

采用直接 `database/sql` + 参数化 SQL（`*sql.DB`，生产用 pgx v5 stdlib 驱动；测试同仓库其它 store 用
`pgx/v5/stdlib`），**不引入 sqlc 生成物**，原因：

- 本层只读且查询集很小（单条查找、批量查找、两条递归 CTE）；`FindByIDs` 需要可变长度 `IN` 占位符，
  `IncludeTrashed` / personal / workspace / public-agent 分派也只需 3 个固定作用域片段。
- 复用 sqlc 会为 `db/schema.sql` 全量 268 张表再生成一份约 4,600 行的 `models.go`，而本层不需要表模型；
  手写扫描也便于精确控制 NULL/三值布尔/jsonb/时间戳映射。
- SQL 字符串中只拼接固定片段与整数占位符编号（`$n`）；`UserID`、`WorkspaceID`、文档 id、`includeTrashed`
  全部作为 bind 参数传入。`TestDocumentStoreSQLInjectionAndSpecialCharacters` 验证含 `'`、`--`、`$1`、
  `%`、`_`、换行和 Unicode 的 id/workspace 不会改变查询结构，也不会泄露其它行。
- 每次调用使用 `QueryContext` / `QueryRowContext`，`context` 取消/超时生效；`FindByIDs` 的行游标由
  `defer rows.Close()` 关闭，错误路径同样释放连接。pgx 默认 `QueryExecModeCacheStatement` 会在每条连接
  上缓存并复用 prepared statement；`TestDocumentStorePreparedStatementReuse` 在单连接池上确认
  `pg_prepared_statements` 非空，连接池调用后 `InUse == 0`。

## 6. 真实 PostgreSQL 17 测试矩阵

测试 harness（`main_test.go`）与 `identity/store` 相同：优先 `LOBE_NATIVE_TEST_POSTGRES_DSN`，否则
`127.0.0.1:5432`（支持 `POSTGRES_PASSWORD` / Docker 容器 `lobe-postgres` 探测），强制 PostgreSQL 17+；
每个测试包创建唯一临时库 `lobe_native_knowledge_store_<pid>_<token>_main`，执行全部 Goose 迁移，
测试结束 `DROP DATABASE ... WITH (FORCE)` 并校验本次前缀无残留库（不删除其它任务/既有库）。
所有测试不 skip、每次查询带 30s context 超时；单线程串行复用临时库，每个测试先清表。

| 测试 | 覆盖 |
| --- | --- |
| `TestDocumentStorePersonalScope` | personal `workspace_id IS NULL` + user；personal 忽略 visibility；NULL/false `is_deleted` 可见；他人 personal 与自己的 workspace 行不可见；空白且带空格的 workspace 归一为 personal，非空 workspace trim |
| `TestDocumentStoreWorkspaceScopeMatrix` | alice/bob/carol、ws1/ws2 矩阵：public/private/owner、同 workspace 他人 public 可见/private 不可见、跨 workspace 隔离、personal↔workspace 隔离、`CallerAgentVisibility=public` 隐藏自己的 private/owner、`private` 与空值保持标准过滤、删除行不可见 |
| `TestDocumentStoreNullVisibilityTreatedAsPublic` | 临时放宽 `NOT NULL` 构造 NULL visibility，验证 workspace 标准/他人/public-agent 都按 public 可见，随后恢复约束 |
| `TestDocumentStoreTrashSemantics` | `is_deleted` true/false/NULL 三值；`is_deleted IS NOT TRUE`；仅 `deleted_at` 非空不隐藏；`FindByIDWithTrashed` 与 `IncludeTrashed` 的 SoftDeleted/DeletedAt；回收站读仍保持 workspace/visibility 隔离；personal 回收站 |
| `TestDocumentStoreOrdinaryAccessScopeAndAgentShareProvenance` | metadata `agentShare` 存在（含 null/false）、嵌套、JSON null、NULL；文件 metadata `agentShare`；他人带 agentShare 的文件仍排除；personal 同样生效；`IncludeTrashed` 不绕过 provenance |
| `TestDocumentStoreFindByIDs` | 空输入不查库（关闭的池上成功，非空输入报错）；输入顺序、去重、过滤不可见/删除；`IncludeTrashed` |
| `TestDocumentStoreSQLInjectionAndSpecialCharacters` | 含 `' OR '1'='1` 的 workspace/id、`; DROP` 标题、`%`、`_`、Unicode、换行、`$1`；参数化不扩大结果集、文档数不变 |
| `TestDocumentStoreNilDBAndErrors` | nil db / nil store → `ErrNilDB`；nil lookup → `ErrNilDocumentStore` |
| `TestDocumentStoreConcurrentIsolationAndPoolCleanup` | 6 种调用者作用域并发 25 轮，各自只见可见行并隐藏私有/跨空间行；共享只读 store 并发安全；重复查询后 `InUse == 0`、`OpenConnections <= 8` |
| `TestDocumentStoreContextCancellation` | 已取消 context 在 FindByID / FindByIDs / 两条 CTE 上都返回 `context.Canceled` |
| `TestDocumentStoreContextTimeoutUnblocksLockedQuery` | 另一事务 `LOCK TABLE documents IN ACCESS EXCLUSIVE MODE`，150ms 超时的 `FindByID` 与 `IsAncestorOf` 及时取消（deadline / query_canceled），解锁后同一 store 恢复正常且连接归还 |
| `TestDocumentStorePreparedStatementReuse` | 单连接池重复读取后 `pg_prepared_statements > 0` |
| `TestIsAncestorOfTreeAndSelf` | self、直接/间接祖先、兄弟、无关、不存在、空 id |
| `TestIsAncestorOfCycleTerminates` | `a→b→a` 环与自环在有限时间返回 |
| `TestIsAncestorOfDepthBoundary512` | 513 节点链：距 511 跳（depth 512）命中，距 512 跳（depth 513）截断；`MaxParentWalkDepth == 512` |
| `TestParentWalkMatchesBaselineUnscopedSemantics` | 锁定基线无 workspace/trash 过滤语义（跨 workspace 父节点、已删除父节点仍在链上），同时 `FindByID` 仍隔离 |
| `TestIsFileOnParentChainTree` | 自身 page、直接/多层祖先、后代不命中、无关/不存在/空参数 |
| `TestIsFileOnParentChainCycleAndDepthBoundary` | 文件链环与自环终止；文件在 depth 512 命中/depth 513 截断 |
| `TestAssertValidDocumentParentWithRealStore` | 真实 store + `core.AssertValidDocumentParent`：valid、SELF→NOT_FOUND→OUTSIDE_KNOWLEDGE_BASE→NOT_FOLDER→CYCLE 顺序；他人 private/已删/agentShare 父节点 NOT_FOUND；standalone 继承；fileBacked/libraryUnknown 与带 library 的例外；回收站 store 的适配器仍排除 trashed；store 错误不被吞成拒绝码 |
| `TestAssertValidFileParentWithRealStore` | 真实 store + `core.AssertValidFileParent`：SELF、自身 page / 后代 folder 的 CYCLE、无关 page/folder 允许、缺失父节点允许、链上已删 page 仍命中（基线口径）、错误传播 |

## 7. 明确未做 / 已知差异与限制

**未做（后续任务）**：

- 写入路径：`create` / `update` / `move` / `delete` / 回收站恢复/清理、事务与事件。
- `knowledge_bases` / `files` 模型与文件上传/附件解析；`resolveAttachments`、RAG/chunk/embedding。
- API / ConnectRPC / proto / 路由；顶层 `knowledge/ports.go` re-export；`ListChildren` 及列表/搜索。
- `agentShare` 访问作用域（按 share/topic/visitor 匹配 provenance 的 `DocumentAccessScope` 变体）。

**已知差异 / 限制**：

1. **CTE 不做作用域过滤**：与基线一致（见 §4）；调用方必须先用带作用域的读取把关入口，尤其
   `AssertValidFileParent` 在基线中不预先校验 `parent.id` 的可见性。
2. **`FindByIDs` 顺序**：按输入顺序返回并对重复 id 去重；基线 `inArray` 无 `ORDER BY`，顺序不确定。
3. **`agentShare` 访问作用域未实现**：当前仅支持 `ordinaryDocumentAccessScope` 的文档/文件 provenance
   排除，绝不实现更宽松匹配。
4. **Metadata 解码**：只把 jsonb 对象解码为 `map[string]any`；非对象 JSON 得到 nil map（数据库层 jsonb
   本身不会非法），不返回解码错误；作用域判断不受影响。
5. **读取列子集**：`DocumentRecord` 不含 `content` / `editor_data` / `pages` 等大字段，也不含
   `source_type` / `source` / `slug` / `description` / `created_by_agent_id`；当前 core 与任务要求的最小集
   已覆盖。
6. **找不到 / 不可见统一返回 `(nil, nil)`**：没有 typed not-found 错误（与 core `DocumentLookup` 约定一致）。
7. **无内置 statement timeout**：超时/取消由调用方 `context.Context` 控制（测试验证锁等待会被取消）；
   未在连接上修改 `statement_timeout` 会话参数。
8. **`FindByIDs` 占位符数量**：按 id 个数生成 `$1..$n`，极大输入会触及 PostgreSQL 参数上限；当前无分块/
   分页（基线同样一次性 `inArray`）。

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
