# knowledge API — `KnowledgeService` KnowledgeBase + Document 读/历史 ConnectRPC handler

本目录把 `lobehub.v1.knowledge.KnowledgeService` 中 12 个 unary RPC 接到
Layer 3 已有的 PostgreSQL store `internal/domain/knowledge/store`（`NewKnowledgeBaseStore` /
`NewDocumentStore` / `NewDocumentHistoryStore`）：

- 既有 8 个 KnowledgeBase RPC（行为不变）；
- 新增 4 个 Document 读/历史 RPC：`GetDocument`、`ListDocumentHistory`、
  `GetDocumentHistoryItem`、`CompareDocumentHistoryItems`。

业务规则（作用域谓词、软删除、`knowledge_base_files` 关联、文档 `knowledge_base_id`
同步、workspace visibility 同步、历史游标/保留窗口、写错误分类）在 `../store`；本层只做
协议适配：生成接口实现、请求校验与映射、响应映射、错误码翻译、actor 注入消费与按请求
构造 store。

本任务只修改 `proto/lobehub/v1/knowledge/knowledge.proto` 与 `gen/**` 的
`KnowledgeService` 契约，并一并提交 Go（pb/gRPC/Connect）、Rust（prost/tonic）、TS
（protobuf/connect-es）生成物。为支持 `GetDocument` 的完整内容读取，在
`../store/document_store.go` 新增 `FindByIDFull`（不改变既有 `FindByID` 的 summary
投影契约），并在 `../store/document_full_test.go` 用真实 PG 覆盖。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `knowledge_base_handler.go` | `KnowledgeBaseHandler`：实现生成的 `KnowledgeServiceHandler` 接口（8 个 KnowledgeBase + 4 个 Document RPC）、`NewKnowledgeBaseHandler(db)`、`Handler`/`Mount` 挂载辅助、actor 解析与按请求构造 store 工厂 |
| `document_handler.go` | 4 个 Document RPC：`GetDocument`、`ListDocumentHistory`、`GetDocumentHistoryItem`、`CompareDocumentHistoryItems`；请求校验、`historySince` 30 天窗口、按 actor 构造 `DocumentStore` / `DocumentHistoryStore` |
| `mapping.go` | `KnowledgeBaseVisibility` 枚举 ↔ `private`/`public` 字符串；`store.KnowledgeBaseRecord` → `KnowledgeBase`（optional/Timestamp/Struct 映射）；`KnowledgeBaseFileRecord` → `KnowledgeBaseFile`；基线 `mergeKnowledgeBaseCover` |
| `document_mapping.go` | `Document` / `DocumentHistoryListItem` / `DocumentHistoryItem` 映射；`DocumentVisibility` 与 `DocumentHistorySaveSource` 枚举映射；JSON object/array → `Struct` / `ListValue` |
| `errors.go` | store `WriteError`/sentinel → `connect.Code` 映射；`ErrDocumentNotFound` / `ErrHistoryNotFound` → `NotFound`；Internal/未知错误固定通用消息，不携带 cause/SQL/绑定值 |
| `doc.go` | 包注释 |
| `knowledge_base_handler_internal_test.go` | 包内单元/fake store 测试：请求→store input/patch 映射、scope（personal `WorkspaceID=nil` / workspace 指针）、错误码映射与脱敏、NotFound、dedicated library 拒绝 |
| `knowledge_base_handler_test.go` | 无 DB Connect 端到端测试：8 个 RPC actor 缺失/匿名 → `Unauthenticated`；参数校验 → `InvalidArgument`；nil DB 与伪造请求头 → 通用 `Internal` |
| `document_handler_internal_test.go` | 包内单元/fake 测试：4 个 Document RPC 的 actor 缺失/匿名、请求校验、scope 构造、完整 Document/History 映射、30 天 `HistorySince` 默认窗口、错误码映射与脱敏 |
| `knowledge_base_pg_test.go`、`main_test.go` | 真实 PostgreSQL 17 集成测试（唯一临时库 + 全量 Goose 迁移，结束 `DROP DATABASE ... WITH (FORCE)` 且校验无残留）：8 个 KnowledgeBase RPC 生命周期、personal/workspace 作用域隔离、不可见资源 `NotFound`、workspace 文件/文档关联、DeleteAll 作用域与专用库保护 |
| `document_handler_pg_test.go` | 真实 PG 集成测试：`GetDocument` 全字段（content/editorData/pages/metadata）与 scope 隔离；历史列表/head/游标分页/30 天窗口/compare；跨用户与跨 workspace 不可见、空列表、软删与 agentShare provenance 隐藏 |

## 2. Proto 契约与 RPC ↔ 基线 procedure 映射

`proto/lobehub/v1/knowledge/knowledge.proto`
（`package lobehub.v1.knowledge`，`go_package` → `gen/go/lobehub/v1/knowledge`）：

```protobuf
service KnowledgeService {
  rpc CreateKnowledgeBase(CreateKnowledgeBaseRequest) returns (CreateKnowledgeBaseResponse);
  rpc GetKnowledgeBase(GetKnowledgeBaseRequest) returns (GetKnowledgeBaseResponse);
  rpc ListKnowledgeBases(ListKnowledgeBasesRequest) returns (ListKnowledgeBasesResponse);
  rpc UpdateKnowledgeBase(UpdateKnowledgeBaseRequest) returns (UpdateKnowledgeBaseResponse);
  rpc DeleteKnowledgeBase(DeleteKnowledgeBaseRequest) returns (DeleteKnowledgeBaseResponse);
  rpc DeleteAllKnowledgeBases(DeleteAllKnowledgeBasesRequest) returns (DeleteAllKnowledgeBasesResponse);
  rpc AddFilesToKnowledgeBase(AddFilesToKnowledgeBaseRequest) returns (AddFilesToKnowledgeBaseResponse);
  rpc RemoveFilesFromKnowledgeBase(RemoveFilesFromKnowledgeBaseRequest) returns (RemoveFilesFromKnowledgeBaseResponse);

  rpc GetDocument(GetDocumentRequest) returns (GetDocumentResponse);
  rpc ListDocumentHistory(ListDocumentHistoryRequest) returns (ListDocumentHistoryResponse);
  rpc GetDocumentHistoryItem(GetDocumentHistoryItemRequest) returns (GetDocumentHistoryItemResponse);
  rpc CompareDocumentHistoryItems(CompareDocumentHistoryItemsRequest) returns (CompareDocumentHistoryItemsResponse);
}
```

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基线 `5270b46b30a`；
路径相对 `apps/server/src/routers/lambda/knowledgeBase.ts`、`apps/server/src/routers/lambda/document.ts`、
`apps/server/src/services/document/history.ts`、`apps/server/src/services/document/index.ts` 与
`packages/database/src/models/knowledgeBase.ts` / `document.ts`）。

### 2.1 KnowledgeBase RPC 映射（既有 8 个，行为不变）

| Proto RPC | 基线 procedure（router） | 基线模型方法 | 本层实现（handler → store） | 请求 → 响应 |
| --- | --- | --- | --- | --- |
| `CreateKnowledgeBase` | `createKnowledgeBase` | `KnowledgeBaseModel.create` | `CreateKnowledgeBase` → `store.Create` | `CreateKnowledgeBaseRequest{name, avatar?, description?, cover?, visibility?}` → `{id}` |
| `GetKnowledgeBase` | `getKnowledgeBaseById` | `KnowledgeBaseModel.findById` | `GetKnowledgeBase` → `store.FindByID` | `{id}` → `{knowledge_base}`（缺失/不可见/软删 → `NotFound`） |
| `ListKnowledgeBases` | `getKnowledgeBases` | `KnowledgeBaseModel.query` | `ListKnowledgeBases` → `store.Query` | `{visibility?}` → `{knowledge_bases[]}`（`updated_at DESC`，排除 `agent`/`project` 专用库） |
| `UpdateKnowledgeBase` | `updateKnowledgeBase` | `KnowledgeBaseModel.update` | `UpdateKnowledgeBase` → `findById` 校验可见 + `mergeKnowledgeBaseCover` → `store.Update` | `{id, value{avatar?, cover?, description?, name?}}` → `{updated}` |
| `DeleteKnowledgeBase` | `removeKnowledgeBase` | `KnowledgeBaseModel.deleteWithFiles`（DB 侧为 `delete`） | `DeleteKnowledgeBase` → `findById` + dedicated 类型守卫 → `store.Delete` | `{id}` → `{deleted}` |
| `DeleteAllKnowledgeBases` | `removeAllKnowledgeBases` | `query` + 逐个 `deleteWithFiles` | `DeleteAllKnowledgeBases` → `store.Query`（含 `isUserKnowledgeBase`）→ 逐个 `store.Delete` | `{}` → `{deleted}` |
| `AddFilesToKnowledgeBase` | `addFilesToKnowledgeBase` | `KnowledgeBaseModel.addFilesToKnowledgeBase` | `AddFilesToKnowledgeBase` → `findById` 校验可见 → `store.AddFilesToKnowledgeBase` | `{knowledge_base_id, ids[]}` → `{files[]}` |
| `RemoveFilesFromKnowledgeBase` | `removeFilesFromKnowledgeBase` | `KnowledgeBaseModel.removeFilesFromKnowledgeBase` | `RemoveFilesFromKnowledgeBase` → `findById` 校验可见 → `store.RemoveFilesFromKnowledgeBase` | `{knowledge_base_id, ids[]}` → `{removed}` |

### 2.2 Document 读/历史 RPC 映射（新增 4 个）

| Proto RPC | 基线 procedure / service | 基线读取路径 | 本层实现（handler → store） | 请求 → 响应 |
| --- | --- | --- | --- | --- |
| `GetDocument` | `document.getDocumentById` → `getDocumentForViewer` → `DocumentService.getDocumentById` | `DocumentModel.findById`（`select()` 全部列）+ `assertContentsNotInRestrictedKnowledgeBase` + `FileService.getFileAccessUrl`（source 签名，本层未实现） | `GetDocument` → `DocumentStore.FindByIDFull` | `{id}` → `{document}`（缺失/不可见/软删 → `NotFound`） |
| `ListDocumentHistory` | `document.listDocumentHistory` | `DocumentHistoryService.listDocumentHistory` + `historySince = getFreeDocumentHistorySince()` | `ListDocumentHistory` → `DocumentHistoryStore.ListHistory` | `{document_id, limit?, include_current?, before_id?, before_saved_at?}` → `{items[], next_before_id?, next_before_saved_at?}` |
| `GetDocumentHistoryItem` | `document.getDocumentHistoryItem` | `DocumentHistoryService.getDocumentHistoryItem` + `historySince` | `GetDocumentHistoryItem` → `DocumentHistoryStore.GetHistory` | `{document_id, history_id}` → `{item}`（`history_id="head"` 返回当前文档） |
| `CompareDocumentHistoryItems` | `document.compareDocumentHistoryItems` | `DocumentHistoryService.compareDocumentHistoryItems`（两次 scoped 读取）+ `historySince` | `CompareDocumentHistoryItems` → `DocumentHistoryStore.GetHistoryItems` | `{document_id, from_history_id, to_history_id}` → `{from, to}`（不计算 diff，与基线一致） |

#### 2.2.1 `historySince` 默认策略映射

基线 `apps/server/src/routers/lambda/document.ts`：

```ts
const getFreeDocumentHistorySince = () => {
  const now = Date.now();
  return new Date(now - FREE_DOCUMENT_HISTORY_WINDOW_DAYS * 24 * 60 * 60 * 1000);
};
```

`src/const/documentHistory.ts` 中 `FREE_DOCUMENT_HISTORY_WINDOW_DAYS = 30`。本层
`document_handler.go` 定义 `freeDocumentHistoryWindow = 30 * 24 * time.Hour`，每个历史
RPC 调用时用 `now().Add(-freeDocumentHistoryWindow)` 计算 `HistorySince`，并通过
`store.DocumentHistoryAccessOptions{HistorySince: &since}` 传给 `ListHistory` /
`GetHistory` / `GetHistoryItems`。因此：

- 历史列表只返回 `saved_at >= now - 30d` 的行，但合成的 `head` 项不受窗口过滤（与 store
  和基线一致）；
- `GetDocumentHistoryItem` 读取窗口外历史行返回 `NotFound`（`document history not found`）；
- `CompareDocumentHistoryItems` 任一快照在窗口外返回同一 `NotFound`；
- handler 的 `now` 字段仅用于单元测试注入固定时钟（默认 `time.Now`），生产路径无行为差异。

#### 2.2.2 请求/响应字段说明

- **身份绝不入请求**：所有 12 个请求都不带 `user_id` / `workspace_id`；actor 只从
  `kernel.ActorContextFrom(ctx)` 获取。`X-User-Id`、`X-Workspace-Id` 等头对身份与
  作用域无影响（测试覆盖）。
- **`Document`**：映射 `documents` 的全部列（`id`、`knowledge_base_id`、`parent_id`、
  `file_id`、`file_type`、`user_id`、`workspace_id`、`visibility`、`title`、`description`、
  `content`、`filename`、`source`、`source_type`、`client_id`、`slug`、`created_by_agent_id`、
  `metadata`、`editor_data`、`pages`、`total_char_count`、`total_line_count`、
  `is_deleted`、`deleted_at`、`accessed_at`、`created_at`、`updated_at`）。`content` 使用
  `optional string` 保留 SQL NULL（未设置）与空串（已设置）的区别；`metadata` /
  `editor_data` 为 `google.protobuf.Struct`（nil → 未设置，非 nil 空对象 → 空 Struct）；
  `pages` 为 `google.protobuf.ListValue`；`visibility` 为 `DocumentVisibility` 枚举；
  可空文本列在 store 中折叠为 `""` 的，映射为未设置（与 `KnowledgeBase` 约定一致）。
  `GetDocument` 新增的 `DocumentStore.FindByIDFull` 复用 `FindByID` 完全相同的 scope /
  软删 / agentShare provenance 谓词，只改为读取完整列；既有 `FindByID` 仍返回 summary
  投影，既有调用方行为不变。
- **`ListDocumentHistoryRequest`**：对应基线 zod
  `{documentId, limit?: int>=1, includeCurrent?: bool, beforeId?, beforeSavedAt?}`，并保留
  refine `beforeId` 与 `beforeSavedAt` 必须同时提供。`limit` 未设置时 store 默认 50、上限
  100；显式 `<=0` 在 handler 返回 `InvalidArgument`。`beforeSavedAt` 为
  `google.protobuf.Timestamp`，非法时间返回 `InvalidArgument`。`includeCurrent` 未设置
  默认 `true`。
- **`DocumentHistoryListItem`**：对应基线 `DocumentHistoryListItem`，只含列表元数据
  （不含 `editorData`）：`id`、`is_current`、`save_source`、`saved_at`、`user_id`、
  `agent_id?`、`editor_ids[]`。合成 head 项 `id="head"`、`is_current=true`、
  `save_source=SYSTEM`、`saved_at=documents.updated_at`。
- **分页游标**：`next_before_id` 与 `next_before_saved_at` 来自 store `ListHistory` 的
  `NextBeforeID` / `NextBeforeSavedAt`；仅在还有下一页时设置，可与下一次请求的
  `before_id` + `before_saved_at` 原样回传。游标独占（`saved_at < cursor` 或
  `saved_at = cursor AND id < before_id`）。
- **`DocumentHistoryItem`**：对应基线 `GetHistoryItemOutput` / `CompareHistoryItemState`：
  `editor_data`（`Struct`，未设置表示 NULL/无效 editorData）、`id`、`is_current`、
  `save_source`、`saved_at`。`history_id="head"` 返回当前文档的 `editor_data`（仅当
  `core.IsValidEditorData` 通过时，否则未设置）、`save_source=SYSTEM`、
  `is_current=true`、`saved_at=documents.updated_at`。
- **列表空结果**：与基线一致，`ListDocumentHistory` 对缺失、软删或不在调用者作用域内的
  文档返回空 `items`（不报 `NotFound`）；`GetDocumentHistoryItem` /
  `CompareDocumentHistoryItems` 对这类文档返回 `NotFound`（`document not found`）。
- **`DocumentHistorySaveSource`**：枚举值 `autosave` / `manual` / `restore` / `system` /
  `llm_call` 与基线 `documentHistorySaveSourceSchema` 一一对应；未知值映射失败时返回
  通用 `Internal`，不泄露数据库值。

### 2.3 KnowledgeBase 字段说明（既有）

- **`CreateKnowledgeBaseRequest`**：对应基线 zod
  `{avatar?, cover?, description?, name, visibility?}`。`name` 必填且 handler 拒绝空串；
  `cover` 设置时按基线 `cover ? { cover } : undefined` 写入 `settings.cover`（空串不写）；
  `visibility` 未设置使用 schema 默认 `public`，显式 `UNSPECIFIED` 返回 `InvalidArgument`。
  响应 `{id}` 对应基线 `return data?.id`。
- **`ListKnowledgeBasesRequest`**：`optional visibility` 对应基线可选入参
  `{ visibility?: 'private' | 'public' }`；未设置返回全部匹配行。
- **`UpdateKnowledgeBaseValue`**：对应基线 `updatableKnowledgeBaseFields`
  `{avatar, cover, description, name}`；`value` 消息本身必须存在。`cover` 按基线
  `mergeKnowledgeBaseCover` 合并进现有 `settings`（删除旧 `cover` 键，非空则写入新值，
  保留其它 settings 键；空串删除 `cover`）。`updated` 为 store `Update` 返回的 SQL
  受影响行数（命中 1；`findById` 命中后写入 0 也转 `NotFound`）。
- **`DeleteKnowledgeBase`**：先 `FindByID` 校验可见性；`type` 为 `agent` / `project`
  的专用库按基线 `assertNotDedicatedKnowledgeBase` 返回 `PermissionDenied`；`deleted`
  为 store `Delete` 受影响行数。
- **`DeleteAllKnowledgeBases`**：空请求消息；先 `store.Query`（套用基线 `query` 的 ownership 与 `isUserKnowledgeBase` 过滤，排除 `agent` / `project` 专用库）取出可见用户知识库，再按顺序逐个 `store.Delete` 并累加受影响行数作为 `deleted`。
- **`AddFilesToKnowledgeBase`**：`ids` 可包含直接 `file_id` 与 `docs_*` 文档 id；返回
  store `AddFilesToKnowledgeBase` 的 `knowledge_base_files` 行（对应基线 `.returning()`），
  字段 `knowledge_base_id/file_id/user_id/workspace_id?/created_at`。
- **`RemoveFilesFromKnowledgeBase`**：`removed` 为 store 删除的 `knowledge_base_files`
  行数（对应基线 delete 结果 `rowCount`）。
- **`KnowledgeBase`** 映射 store 完整投影（16 列）：`id/name/description/avatar/type/
  user_id/client_id/is_public/settings/workspace_id/visibility/is_deleted/deleted_at/
  accessed_at/created_at/updated_at`。可空文本使用 proto3 `optional`，`is_public` 保留
  SQL NULL（nil → unset）；`settings` 为 `google.protobuf.Struct`（nil map → unset，
  非 nil 空 map → 空 `Struct`）；时间戳为 `google.protobuf.Timestamp`。`visibility`
  使用枚举 `KnowledgeBaseVisibility`（`PRIVATE`/`PUBLIC`）。

## 3. Actor 来源与中间件接线

- `kernel.WithActorContext(ctx, actor)` 注入认证层产出的不可伪造
  `*kernel.ActorContext`；12 个 RPC 每个都先 `resolveActor(ctx)`：
  - context 无 actor、actor 为 `anonymous` / `webhook`（无 UserID）或 principal
    非法/缺 UserID → `CodeUnauthenticated`（不构造 store、不调用 service）；
  - 否则取 `actor.UserID()` 与 `actor.WorkspaceID()`。
- 每个 RPC 都按请求构造新的 scoped store（不跨请求复用）：
  - KnowledgeBase RPC：`store.NewKnowledgeBaseStore(db, KnowledgeBaseStoreOptions{UserID, WorkspaceID})`；
  - `GetDocument`：`store.NewDocumentStore(db, DocumentStoreOptions{UserID, WorkspaceID})`，
    调用 `FindByIDFull`；
  - 3 个历史 RPC：`store.NewDocumentHistoryStore(db, DocumentHistoryStoreOptions{UserID, WorkspaceID})`。
  `actor.WorkspaceID()` 为空时 `WorkspaceID = nil`（personal 模式），非空时传指针拷贝
  （workspace 模式）。
- 当前 edge 路由尚未挂载本服务；后续在边缘按认证结果注入 actor 即可：

```go
mux := http.NewServeMux()
api.NewKnowledgeBaseHandler(db).Mount(mux)

// Future edge middleware (sketch):
next := func(w http.ResponseWriter, r *http.Request) {
    if outcome := authenticate(r); outcome.Authenticated() {
        r = r.WithContext(kernel.WithActorContext(r.Context(), outcome.Actor))
    }
    mux.ServeHTTP(w, r)
}
```

API key scope、RBAC / resource-permission 校验属于 edge/后续任务，handler 当前不读
`APIKeyScopes`，也不调用 `assertKnowledgeBaseBrowsable` / `assertKnowledgeItemsAccessible`
/ `assertContentsNotInRestrictedKnowledgeBase` 等权限助手，也不校验 workspace 成员关系。

## 4. 错误码映射

| 条件 | 来源 | ConnectRPC code | 消息 |
| --- | --- | --- | --- |
| 无 actor / 匿名 / 非法 principal | `resolveActor` | `CodeUnauthenticated` | `authentication required`（4 个 Document RPC 同样前置） |
| nil 请求、缺 `id` / `knowledge_base_id` / `name`、缺 `value`、非法或 `UNSPECIFIED` visibility；Document 缺 `id`/`document_id`/`history_id`/`from_history_id`/`to_history_id`、`limit < 1`、`before_id` 与 `before_saved_at` 不成对、非法 `beforeSavedAt` | handler 校验 | `CodeInvalidArgument` | 固定安全消息（如 `id is required`、`beforeId and beforeSavedAt must be provided together`） |
| KnowledgeBase 资源缺失、软删除、跨 user/workspace、他人 private | `FindByID` 返回 nil | `CodeNotFound` | `knowledge base not found` |
| `GetDocument` 缺失、软删除、跨 user/workspace、他人 private、agentShare provenance | `FindByIDFull` 返回 nil | `CodeNotFound` | `document not found` |
| `GetDocumentHistoryItem` / `CompareDocumentHistoryItems` 文档缺失/不可见 | `DocumentHistoryStore` 返回 `ErrDocumentNotFound` | `CodeNotFound` | `document not found` |
| 历史行缺失、属于其他文档、跨 user/workspace、超出 30 天 `historySince` 窗口 | `DocumentHistoryStore` 返回 `ErrHistoryNotFound` | `CodeNotFound` | `document history not found` |
| `DeleteKnowledgeBase` 命中 `type=agent/project` | handler 守卫 | `CodePermissionDenied` | `knowledge base belongs to an agent or project` |
| `store.ErrInvalidInput`（`WriteErrorInvalidInput` / 历史输入非法） | `mapStoreError` | `CodeInvalidArgument` | 固定安全消息（如 `invalid knowledge base input`） |
| `store.ErrConflict`（`WriteErrorConflict`，如 `23505` 重复 link） | `mapStoreError` | `CodeAlreadyExists` | `knowledge base resource already exists` |
| `store.ErrReferenceViolation`（`WriteErrorReference`，如 `23503` 缺失文件） | `mapStoreError` | `CodeNotFound` | `referenced resource not found` |
| `store.ErrNilDB`、`WriteErrorDatabase`、历史/文档存储未知或驱动错误、响应映射失败（未知枚举/非法 JSON 形状） | `mapStoreError` / handler | `CodeInternal` | 固定 `"internal error"`，不携带 cause/SQL/绑定值 |
| `context.Canceled` / `context.DeadlineExceeded` | `mapStoreError` | `CodeCanceled` / `CodeDeadlineExceeded` | `request canceled` / `request deadline exceeded` |

`connect.NewError` 只包装 `errors.New(message)`，不附加 `WriteError.Cause()` 或 metadata
details；测试断言消息中不含 SQLSTATE、约束名、SQL 片段或绑定值。

## 5. 测试与运行

```bash
export PATH="$PWD/.tools/bin:$PWD/.tools/cargo/bin:$PWD/tools/ts/node_modules/.bin:$PATH"
make gen && make gen-check
go test -p 1 -count=1 ./internal/domain/knowledge/...
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
```

- 单元 / fake 测试不依赖 DB：
  - `knowledge_base_handler_internal_test.go`（包 `api`）与
    `knowledge_base_handler_test.go`（包 `api_test`）：既有 8 个 KnowledgeBase RPC
    的 actor/校验/作用域/错误映射覆盖；
  - `document_handler_internal_test.go`（包 `api`）：4 个 Document RPC 的 actor
    缺失/匿名（不构造 store）、参数校验（含 cursor 成对与非法 Timestamp）、store
    scope 构造（workspace 指针 / personal nil）、完整 `Document` 与历史响应映射、
    固定时钟下 `HistorySince` = `now - 30*24h`、错误码映射与脱敏、非法枚举映射为
    通用 `Internal`。
- 真实 PostgreSQL 17 集成测试（`knowledge_base_pg_test.go` /
  `document_handler_pg_test.go` + `main_test.go`）：不 skip；每次运行创建唯一临时库
  `lobe_native_knowledge_api_<pid>_<token>_main`，经 `internal/platform/postgres/migrate.Up`
  应用全部 Goose 迁移，结束时 `DROP DATABASE ... WITH (FORCE)` 并校验
  `lobe_native_knowledge_api_` 前缀无残留（不触碰既有 `lobechat_test_hl` 等其它库）。
  - 既有 KnowledgeBase 覆盖：8 个 RPC 全生命周期、settings cover 合并/清除、`docs_*`
    镜像文件解析、重复 link `AlreadyExists`、缺失文件引用 `NotFound`、文档
    `knowledge_base_id` 设置与清除、personal/workspace 作用域隔离、workspace 文件
    关联、DeleteAll 作用域与专用库保护；
  - 新增 Document 覆盖：
    - `GetDocument`：真实 PG 读取完整文档列（content/editorData/pages/metadata/
      description/slug/source/counts/timestamps），空 content 保留 presence，缺失 /
      软删除 / agentShare metadata / 跨用户 / 跨 workspace / personal↔workspace 隐藏
      返回 `NotFound`；workspace public 成员共享、自己 private 可见、他人 private 不可见；
    - `ListDocumentHistory`：默认列表 head + 近 30 天历史、超 30 天旧行被排除、
      `includeCurrent=false`、`limit` + `before_id`/`before_saved_at` 多页游标、
      head 占用槽位时的游标位置、末尾空页、cursor/limit 校验、跨用户/跨 workspace/
      缺失文档返回空列表、workspace 成员在 workspace 内可读 public 文档历史；
    - `GetDocumentHistoryItem`：`head` 合成项与真实历史行、`editorData`/saveSource/
      savedAt 映射、窗口外历史行 `NotFound`、缺失历史行、跨用户与跨 workspace
      `NotFound`；
    - `CompareDocumentHistoryItems`：历史↔历史、历史↔head、任一端缺失/窗口外/
      跨 scoped `NotFound`；只返回 from/to 快照，不计算 diff（与基线一致）。
  - `document_full_test.go`（store 包）：`FindByIDFull` 真实 PG 测试，验证完整列读取与
    `FindByID` summary 契约不变、personal/workspace 隔离、软删、agentShare provenance、
    `IncludeTrashed`、nil DB、SQL NULL vs 空串。
  - 若并发测试导致 PostgreSQL `SQLSTATE 53200`（内存不足），使用 `-p 1` 串行复跑。

## 6. 已知缺口 / 不在范围

任务范围仅为既有 8 个 KnowledgeBase RPC + 新增 4 个 Document 读/历史 RPC 与现有 store
能力；以下基线能力未实现，**未用假实现伪装，也不声称与基线安全等价**：

1. **Document `source` 的 S3 / 对象存储签名未实现**：基线 `getDocumentById` 对 file-backed
   文档（`sourceType === 'file'` 或有 `fileId`）调用 `FileService.getFileAccessUrl`，为存储
   key 生成可访问 URL（绝对 http(s) URL 原样返回）。本层 `GetDocument` 直接返回数据库
   `documents.source` 原文，不调用 FileService、不生成 S3 预签名 URL、不校验文件对象是否
   存在；这是功能与安全缺口，调用方不能假设 `source` 可直接下载。
2. **受限知识库内容守卫未实现**：基线 `getDocumentById` / `listDocumentHistory` /
   `getDocumentHistoryItem` / `compareDocumentHistoryItems` 均先调用
   `assertContentsNotInRestrictedKnowledgeBase(ctx, [documentId])`，阻止受限（member
   No-access）知识库文档被读取。本层完全未调用该守卫、未查询 workspace 成员在受限知识库
   上的权限；知识库 → 文档的权限联动缺失。
3. **workspace 成员 / 资源权限校验未实现**：基线 `getDocumentForViewer` 在 workspace 内对
   "存在但无权查看"的成员私有文档通过 `canPerformResourceAction` / `getResourceMeta`
   区分并抛 `FORBIDDEN`；本层仅使用 `DocumentStore` / `DocumentHistoryStore` 的
   user/workspace/visibility scope 谓词，所有不可见（缺失、跨用户、跨 workspace、他人
   private）统一返回 `NotFound`，不校验 workspace 成员关系、不接入 RBAC/resource
   permission、不产生 `PermissionDenied`。`getDocumentById` 无 query 权限校验（基线
   `documentProcedure` 也仅依赖 scope + RBAC 中间件；这里连 RBAC 中间件也未接）。
4. **Document 写入 / 删除 / 列表 query / 文件夹面包屑不在范围**：
   `createDocument`、`createDocuments`、`deleteDocument(s)`、`updateDocument`、
   `saveDocumentHistory`、`snapshotPageVersion`、`getFolderBreadcrumb`、`parseDocument`、
   `parseFileContent`、`queryDocuments`、文档锁（acquire/get/release）以及
   `DocumentStore` 的写方法/CDN/Work 归属等均未暴露 RPC、未接入 handler；Document 的
   `source` 签名（见第 1 条）同样不在此任务。
5. **未暴露的基线 KnowledgeBase procedures**：`setKnowledgeBaseVisibility`、
   `publishKnowledgeBaseToWorkspace`、`transferKnowledgeBase`、
   `copyKnowledgeBaseToWorkspace`、`reorderKnowledgeItems`、`repairKnowledgeTree`、
   `getAgentSpaces`。对应 store 能力（`setVisibility` / `transferTo` /
   `copyToWorkspace` / `reorderItems` / `reRootUnreachableDocuments` / agentSpaces）
   尚未实现，故不在本任务新增 RPC。
6. **KnowledgeBase 权限与资源可见性**：基线 `assertKnowledgeBaseBrowsable`、
   `filterRestrictedKnowledgeBases`、`getUseLevelKnowledgeBaseIds`、
   `getWorkspaceScopedPermissionMatches`、`withScopedPermission`（RBAC
   `knowledge_base:create/update/delete`）、`assertKnowledgeItemsAccessible` 均未在
   handler 实现；列表不返回 `memberRestricted` / `permissionManageable`。当前仅按
   store 的 user/workspace/visibility 作用域隔离。`DeleteKnowledgeBase` 的
   agent/project 专用库守卫已保留，但无 permission resource 过滤。
7. **KnowledgeBase 文件对象存储清理**：基线 `removeKnowledgeBase` /
   `removeAllKnowledgeBases` 使用 `deleteWithFiles` 并调用 `FileService.deleteFiles`
   删除 exclusive 文件；本层 `DeleteAllKnowledgeBases` 逐个调用 `Delete`，只执行数据库
   删除（`knowledge_base_files` 级联、`documents.knowledge_base_id` 置 NULL），不删除
   `files` 行或对象存储文件。
8. **DeleteAll 与基线的剩余差异**：`DeleteAllKnowledgeBases` 先 `store.Query`（与基线
   `query()` 一致，套 `isUserKnowledgeBase()` 排除 `agent` / `project` 专用库）再顺序
   逐个 `store.Delete`。未实现的仅是后续的 `filterRestrictedKnowledgeBases` 与
   `deleteWithFiles` 文件对象清理（见第 6、7 条）；restricted 库暂不会被跳过。
9. **KnowledgeBase Update 无法表达 `null` 清空**：基线 `updatableKnowledgeBaseFields` 中
   `avatar` / `cover` / `description` 为 `nullish()`，`null` 会写 SQL NULL；proto3
   `optional string` 只能区分「未设置」与「设置为某字符串」，无法表达显式 `null`。当前
   未设置 = 不修改；设置空串 = 写入空串（`cover` 空串按基线删除 cover 键）。需要清空为
   SQL NULL 时属于契约缺口。
10. **NULL 与空串读取区分不一致**：KnowledgeBase 与 Document 的 store 读模型都把多数
    SQL NULL 文本列折叠为 `""`，响应映射将 `""` 编码为 proto unset；除 Document.content
    通过 `*string` 保留 NULL/空串区别外，其它可空文本列在数据库中显式 `''` 与 `NULL`
    在响应中不可区分。`Document.metadata` / `editor_data` / `pages` 的 nil map/slice
    与 JSON null 在 store 解码后统一为 nil，因此响应中也无法区分 SQL NULL 与 JSON null。
11. **DocumentHistory 列表丢失部分 NULL/空数组区分**：`DocumentHistoryListItem.editor_ids`
    为 proto `repeated string`，store 中 `editor_ids` 的 SQL NULL 与空数组在 proto 响应中
    都表现为无元素；`agent_id` 用 `optional string` 保留 NULL（未设置）。基线类型允许
    `editorIds?: string[] | null`，本契约无法区分两者。
12. **store 保留的基线宽松语义**：`AddFilesToKnowledgeBase` 不校验直接 file id 的
    user/workspace scope、不去重、不跳过已存在 link（冲突返回 `AlreadyExists`），且
    无跨语句事务；`RemoveFilesFromKnowledgeBase` 的归属由 link 表 scope 约束。两者均
    由 store 既有实现（L3-13）锁定，本层未额外收紧，详见 `../store/README.md` §7。
13. **KnowledgeBase List 投影**：store `Query` 返回完整 16 列投影（基线 router 只 select
    子集），本层把完整记录映射到 `KnowledgeBase`；过滤/排序语义不变。无分页/limit/keyword。
14. **未覆盖的其它 knowledge 能力**：RAG/chunk、文件解析、附件解析、`cmd/lobe-core` /
    edge 服务器装配、前端调用方均不在本任务范围；`KnowledgeService` 其余占位 RPC 尚未
    定义。
15. **集成测试口径**：当前 `KnowledgeBaseHandler` 直接接收 `*sql.DB` 并按请求构造
    `KnowledgeBaseStore` / `DocumentStore` / `DocumentHistoryStore`，尚未接入 edge authn
    中间件；测试通过 httptest 注入 `kernel.ActorContext` 驱动连接器到真实 PostgreSQL。
