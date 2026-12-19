# knowledge/wiring — Document writeFlow 真实 PostgreSQL 适配器（L3 Knowledge app B）

本包把 `internal/domain/knowledge/app` 的 Document 写入端口接到真实 PostgreSQL store：
`DocumentLookup`、`ResourceMetaReader`、`DocumentWriter`、`RoomWriter`。`app/write_flow.go`
的编排与端口契约保持不变；RBAC / 知识库访问、资源权限写入、workspace 权限、mention 通知等
仍由调用方注入。

基线事实来自只读基线 `5270b46b30a`（`/home/hardy/Workspace/LobeHub/lobehub`），
实现基于 `fd65f2026502b591c454808bf3ea450c0f5fcdeb`。

## 1. 导出 API

```go
func NewDocumentLookup(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *DocumentLookup
func (l *DocumentLookup) FindByID(ctx context.Context, id string) (*app.DocumentRecord, error)
func (l *DocumentLookup) FindBySlug(ctx context.Context, slug string) (*app.DocumentRecord, error)
func (l *DocumentLookup) IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error)

func NewResourceMetaReader(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *ResourceMetaReader
func (r *ResourceMetaReader) GetResourceMeta(ctx context.Context, resourceType app.ResourceType, resourceID string) (*app.ResourceMeta, error)

func NewDocumentWriter(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *DocumentWriter
func (w *DocumentWriter) CreateDocument(ctx context.Context, params app.CreateDocumentParams) (app.CreateDocumentResult, error)

func NewRoomWriter(db *sql.DB, actor app.Actor, callerAgentVisibility ...store.CallerAgentVisibility) *RoomWriter
func (w *RoomWriter) UpdateDocumentThroughRoom(ctx context.Context, documentID string, params app.UpdateDocumentParams, actor app.Actor) (app.UpdateDocumentResult, error)
```

- 所有构造器都按请求创建不可变适配器，调用方应为每个已认证请求构造一组实例；`actor` 的
  `UserID` / `WorkspaceID` 决定 store 作用域。可选 `callerAgentVisibility` 透传
  `store.CallerAgentVisibilityPublic` 的 public-agent 收紧规则。
- 四个类型在编译期断言实现 `app.DocumentLookup`、`app.ResourceMetaReader`、
  `app.DocumentWriter`、`app.RoomWriter`，可被 `app` 的外部调用方直接使用，也可直接注入
  `app.DocumentWriteContext`。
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
| `DocumentLookup.IsAncestorOf`                                 | `packages/database/src/models/document.ts:399-421` `isAncestorOf`                                                                                               | 直接委托 `store.DocumentStore.IsAncestorOf`：深度上限 512、含自身、沿 `parent_id` 的递归 CTE；与基线一样不过滤作用域 / 回收站，写流在调用前已用 scoped 查找校验父节点       |
| `ResourceMetaReader.GetResourceMeta`                          | `apps/server/src/services/resourcePermission/index.ts:93-127` `getResourceMeta`                                                                                 | 只实现 document；从 `store.DocumentStore` 读取 `user_id` / `visibility` / `workspace_id`，不存在或 `is_deleted IS TRUE` 返回 `(nil, nil)`                                   |
| `DocumentWriter.CreateDocument`                               | `apps/server/src/services/document/index.ts:184-304` `DocumentService.createDocument`                                                                           | 复用 `core.AssertValidDocumentParent`、`store.DocumentStore.Create`、`store.KnowledgeBaseStore.FindByID` 与 `core.MeasureDocumentCharCount`；不创建 KB mirror file          |
| `RoomWriter.UpdateDocumentThroughRoom`                        | `apps/server/src/services/document/index.ts:710-910` `updateDocument` + `apps/server/src/services/pageCollab/bodyWriter.ts:254-300` `updateDocumentThroughRoom` | 仅实现直接行更新的子集：content / 计数、editorData、标题 / 文件名、fileType、parentId、metadata，以及 `expectedUpdatedAt` 预检查                                            |
| `app.CreateDocumentFromInput` / `app.UpdateDocumentFromInput` | `apps/server/src/services/document/writeFlow.ts:150-266`                                                                                                        | 未修改；通过真实适配器端到端执行父 slug 解析、父 / 知识库校验、editorData 解析、字符额度、权限默认回填与移动守卫                                                            |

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
6. 通过 `store.DocumentStore.Create` 插入并返回完整结果（含真实 `created_at` / `updated_at`）。

写前校验（KB 存在性、父守卫）均发生在 `Create` 之前，失败不会产生 `documents` 行。

## 4. `RoomWriter` 行为与明确差异

`RoomWriter` 是直接 PostgreSQL 行更新适配器，**不是** `updateDocumentThroughRoom` 的完全等价实现。
它先按作用域读取当前行（不存在或不可见时返回错误），处理 `expectedUpdatedAt` 预检查，然后通过
`store.DocumentStore.Update` 更新：

- `content`：写入 `content`，同时按 core 规则重算 `total_char_count` / `total_line_count`；
- `editorData`：非 HTML 且非 nil 时写入；有效 HTML 文档会清空 `editor_data`（对应基线 HTML 丢弃规则）；
- `title`：同时更新 `title` / `filename`；
- `fileType`、`parentId`（含显式 NULL detach）、`metadata`（store 继续剥离顶层 `agentShare`）；
- 返回真实数据库提交的 `UpdatedAt`，`SavedAt` 指向同一时间戳；`HistoryAppended=false`，
  `AddedMentionUserIDs` 为空；
- 当 `expectedUpdatedAt` 与当前行毫秒版本不一致时返回
  `app.NewConflictError("Document has been updated by another session")`。

**未实现 / 与基线不同（不得对外声称等价）：**

1. 不做 collab room 投影、live room 条件写、`origin="room-projection"` 分支或 room 冲突重试；
2. 不做 edit lock 检查 / 续租与 `DocumentLocked` 冲突；
3. 不 append `document_history`，不计算 history attribution /autosave window，`HistoryAppended` 恒为
   `false`；因此无基线的 history 触发的 `savedAt` 语义：本适配器为了返回真实保存时间，
   将 `SavedAt` 设为实际 `UpdatedAt`（基线无 history 时 `savedAt` 为 `undefined`）；
4. 不做 mention diff（`AddedMentionUserIDs` 恒为空），也不发送 mention 通知；
5. 不同步 `files` 行的 name/parentId、不发布 resource event、不写 work projection；
6. 不执行更新路径的每文档字符额度检查（`DocumentService.updateDocument:817-828`）；创建路径额度仍由
   `app.CreateDocumentFromInput` 在 writer 前执行；
7. `expectedUpdatedAt` 为预检查而非 `SELECT ... FOR UPDATE` 事务内检查：`store.DocumentStore.Update`
   接口本身不接受版本谓词，因此并发写存在 TOCTOU 窗口；
8. 无字段变化时不调用 `store.Update`，返回当前行的真实 `UpdatedAt`/`SavedAt`，不推进版本。

## 5. `DocumentLookup` / `ResourceMetaReader` 细节

- `DocumentLookup` 每次调用基于构造器 `actor` 构造作用域 `store.DocumentStore`：
  personal 强制 `user_id = actor.UserID AND workspace_id IS NULL`，workspace 强制匹配
  `workspace_id` 并应用 visibility/creator private 规则；软删除行永远排除；SQL NULL 关系列
  映射为空串。
- `DocumentLookup.FindByID` 使用 `store.DocumentStore.FindByID`（summary 投影），因此
  `Content` / `EditorData` 为零值；`FindBySlug` 使用完整投影并保留 `content` / `editor_data` /
  `pages`。当前 `app` 写流只从 lookup 读取 id / 父 / 文件 / KB/fileType/title/visibility，不依赖
  `FindByID` 的正文列。
- `DocumentLookup.IsAncestorOf` 与 store / 基线一致，使用**不做作用域过滤**的递归 CTE（深度上限
  512，起点算自身）；安全边界由 `writeFlow` 先做 scoped 父可见性与父存在性检查完成，跨用户 /
  跨 workspace 的父节点在进入 cycle 判断前已拒绝。
- `ResourceMetaReader` 只支持 `app.ResourceTypeDocument`；其他资源类型返回 `(nil, nil)`。
  与基线不带作用域的 `getResourceMeta` 相比，本适配器复用 scoped `DocumentStore`，因此
  - 跨用户 / 跨 workspace / 他人 private / 软删除 /ordinary `agentShare` 行返回 `(nil, nil)`；
  - `UserID` / `Visibility` / `WorkspaceID` 的 SQL NULL 映射为 `""`；
  - 该差异不会放宽写流：scope 隔离是验收要求，且 `app.AssertCanCreateUnderParent` 对 nil meta
    直接返回 `NOT_FOUND "Parent document not found"`。

## 6. 保持注入的端口与未实现范围

本包**不实现**以下能力，调用方需继续注入（或后续任务实现）：

- `app.KnowledgeBaseAccess`（知识库可浏览 / 受限知识库内容拒绝）；
- `app.ResourcePermissionWriter`（workspace 创建后的默认 `document=edit` 权限行）；
- `app.WorkspacePermissionsReader`、`app.DocumentContentAccessChecker`、
  `app.DocumentMentionNotifier`、`app.AfterResponseScheduler`；
- RBAC /identity 权限模型、S3 存储、知识库 mirror file（因此创建出的文档 `file_id` 为 NULL）、
  文件上传 / 解析 / RAG、协同 room、edit lock、history、mention 通知、API/ConnectRPC 路由与
  `cmd/lobe-core` 装配。

其他已知差异 / 边界：

- `strings.TrimSpace` 与 JS `String.prototype.trim()` 在极端 Unicode 空白码点上可能有差异；
- `DocumentWriter` 的 KB / 父校验与插入不在同一事务中；校验失败保证不写，但并发删除父节点 /
  知识库后的外键竞争仍可能由数据库报错（store 返回 typed `*store.WriteError`，app 映射为内部错误）；
- `DocumentLookup.IsAncestorOf` 的 CTE 与 store 一样不受作用域、visibility 或回收站过滤；
- 本包只映射 `document` 资源；`ResourceMetaReader` 不读取 agent /knowledgeBase/group 的元数据；
- `RoomWriter` 接受但不执行 `BreakAutosaveWindow`、`History`、`LockOwnerID`、`Origin`、
  `RestoreFromHistoryID`、`SaveSource`、`WriteSource` 等协同 / 历史字段（仅字段透传契约存在）。

## 7. 测试与门禁

真实 PostgreSQL 集成测试使用独立临时数据库前缀 `lobe_native_knowledge_wiring_`：

- `TestMain` 创建临时数据库、执行全部 Goose migration，测试结束只 DROP 自己的临时数据库并检查
  `lobe_native_knowledge_wiring_*` 残留；**不会创建、读取或删除 `lobechat_test_hl`**；
- 覆盖矩阵：
  - `personal_integration_test.go`：personal `app.CreateDocumentFromInput` 真实写入、slug 父解析、
    UTF-16 字符计数、行数、metadata agentShare 剥离、visibility、missing parent 写前拒绝；
  - `workspace_integration_test.go`：workspace 创建（KB 存在性、public/private visibility 继承、
    KB 缺失拒绝、默认权限端口回填）、`app.UpdateDocumentFromInput` 移动父节点 + content/title/
    metadata 更新、真实 `UpdatedAt`/`SavedAt`、`expectedUpdatedAt` 冲突无写入；
  - `rejection_integration_test.go`：跨 workspace、他人 private、跨用户 personal、跨 KB 父、
    非 folder 父、self parent、祖先环均在写前拒绝，跨作用域更新不改行；
  - `adapters_integration_test.go`：真实 PG 上的 `FindByID`/`FindBySlug`/`IsAncestorOf`/
    `GetResourceMeta`、作用域隔离、软删除过滤、NULL→`""` 映射、public-agent 收紧、nil db /nil
    receiver / 空输入 /nil context / 已取消 context、HTML editorData 清理。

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
