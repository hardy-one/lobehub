# knowledge API — `KnowledgeService` KnowledgeBase + Document 读写/删除 ConnectRPC handler

本目录把 `lobehub.v1.knowledge.KnowledgeService` 中 21 个 unary RPC 接到
Layer 3 的 PostgreSQL store `internal/domain/knowledge/store`（`NewKnowledgeBaseStore` /
`NewDocumentStore` / `NewDocumentHistoryStore`）与 `../app` / `../wiring` 写流程：

- 既有 8 个 KnowledgeBase RPC（行为不变）；
- 4 个 Document 读/历史 RPC：`GetDocument`、`ListDocumentHistory`、
  `GetDocumentHistoryItem`、`CompareDocumentHistoryItems`；
- 4 个 Document 查询/面包屑/历史写入 RPC：`QueryDocuments`、`GetFolderBreadcrumb`、
  `SaveDocumentHistory`、`SnapshotPageVersion`；
- 5 个 Document 写/删除 RPC：`CreateDocument`、`CreateDocuments`、`UpdateDocument`、
  `DeleteDocument`、`DeleteDocuments`。

业务规则（作用域谓词、软删除、`knowledge_base_files` 关联、文档 `knowledge_base_id`
同步、workspace visibility 同步、历史游标/保留窗口、写错误分类）在 `../store`；
创建/更新编排与删除流程在 `../app`（`CreateDocumentFromInput`、`CreateDocumentsFromInput`、
`UpdateDocumentFromInput`、`DeleteDocumentFromInput`、`DeleteDocumentsFromInput`）；
生产级 `DocumentWriteContext` 装配在 `../wiring.NewDocumentWriteContext`。本层只做
协议适配：生成接口实现、请求校验与映射、响应映射、错误码翻译、actor 注入消费与按请求
构造 store / write context。

本任务扩展 `proto/lobehub/v1/knowledge/knowledge.proto` 与 `gen/**` 的
`KnowledgeService` 契约，并一并提交 Go（pb/gRPC/Connect）、Rust（prost/tonic）、TS
（protobuf/connect-es）生成物。为支持 `GetDocument` 的完整内容读取，在
`../store/document_store.go` 新增 `FindByIDFull`（不改变既有 `FindByID` 的 summary
投影契约）；为支持文件夹级联删除，在同一文件新增 `DeleteSubtree`。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `knowledge_base_handler.go` | `KnowledgeBaseHandler`：实现生成的 `KnowledgeServiceHandler` 接口（21 个 RPC）、`NewKnowledgeBaseHandler(db)`、`Handler`/`Mount` 挂载辅助、actor 解析、按请求构造 store 工厂、`newWriteContext`、`canEditDocumentPage`、`knowledgeBaseAccess` 与 `documentViewAccess` 工厂 |
| `access_guards.go` | Document 读权限/受限知识库守卫装配：`assertNotRestricted`（`wiring.KnowledgeBaseAccess`）、`checkDocumentViewAccess` / `authorizeDocumentView`（`wiring.DocumentViewAccessResolver`）、`requireWorkspaceMember`、`restrictedKnowledgeBaseIDs`；错误统一经 `mapAppError` / `mapStoreError` 脱敏 |
| `document_handler.go` | 4 个 Document 读/历史 RPC：`GetDocument`、`ListDocumentHistory`、`GetDocumentHistoryItem`、`CompareDocumentHistoryItems`；请求校验、`historySince` 30 天窗口、受限 KB 守卫、workspace 成员/资源 view 权限检查（他人 private/非成员 `PermissionDenied`）、按 actor 构造 `DocumentStore` / `DocumentHistoryStore` |
| `document_query_handler.go` | 2 个 Document 查询/面包屑 RPC：`QueryDocuments`（workspace 成员校验 + 受限 KB id 排除 + 枚举/分页/参数校验 → `DocumentStore.QueryDocuments`）、`GetFolderBreadcrumb`（workspace 成员校验、空链 → `NotFound`）；20 行内映射为 `Document` / `FolderBreadcrumbItem` |
| `document_history_write_handler.go` | 2 个 Document 历史写入/快照 RPC：`SaveDocumentHistory`（受限 KB 守卫 + workspace view 权限 + UTF-16 长度/JSON/saveSource 校验 → `core.NormalizeEditorDataDiffNodes` → `DocumentHistoryStore.CreateHistory`）、`SnapshotPageVersion`（受限 KB 守卫 + scoped 可见性 + `canEditDocumentPage` edit 校验 → `recorded:false`，native 无 live room） |
| `document_write_handler.go` | 5 个 Document 写/删除 RPC：`CreateDocument`、`CreateDocuments`、`UpdateDocument`、`DeleteDocument`、`DeleteDocuments`；请求校验、`DocumentVisibility` / `DocumentHistorySaveSource` 映射、调用 `app.*FromInput` 写流程、创建后按 `FindByIDFull` 回读完整 `Document` |
| `mapping.go` | `KnowledgeBaseVisibility` 枚举 ↔ `private`/`public` 字符串；`store.KnowledgeBaseRecord` → `KnowledgeBase`（optional/Timestamp/Struct 映射）；`KnowledgeBaseFileRecord` → `KnowledgeBaseFile`；基线 `mergeKnowledgeBaseCover` |
| `document_mapping.go` | `Document` / `DocumentHistoryListItem` / `DocumentHistoryItem` 映射；`DocumentVisibility` 与 `DocumentHistorySaveSource` 枚举映射；JSON object/array → `Struct` / `ListValue` |
| `errors.go` | app `*app.Error` 与 store `WriteError`/sentinel → `connect.Code` 映射；`ErrDocumentNotFound` / `ErrHistoryNotFound` → `NotFound`；Internal/未知错误固定通用消息，不携带 cause/SQL/绑定值 |
| `doc.go` | 包注释 |
| `knowledge_base_handler_internal_test.go` | 包内单元/fake store 测试：请求→store input/patch 映射、scope（personal `WorkspaceID=nil` / workspace 指针）、错误码映射与脱敏、NotFound、dedicated library 拒绝 |
| `knowledge_base_handler_test.go` | 无 DB Connect 端到端测试：8 个 RPC actor 缺失/匿名 → `Unauthenticated`；参数校验 → `InvalidArgument`；nil DB 与伪造请求头 → 通用 `Internal` |
| `document_handler_internal_test.go` | 包内单元/fake 测试：4 个 Document RPC 的 actor 缺失/匿名、请求校验、scope 构造、完整 Document/History 映射、30 天 `HistorySince` 默认窗口、错误码映射与脱敏 |
| `document_query_handler_internal_test.go` | 包内单元/fake 测试：4 个新 RPC 的 actor 缺失/匿名（不构造 store）、`QueryDocuments` 枚举/分页/参数校验与 request→store 参数/响应映射、`GetFolderBreadcrumb` 链映射与空链 `NotFound`、`SaveDocumentHistory` 五类 saveSource 映射/JSON 解析/diff 节点归一/长度校验/错误脱敏、`SnapshotPageVersion` scoped 可见性 + edit 授权/拒绝/错误脱敏/personal scope |
| `document_query_handler_test.go` | 无 DB Connect 端到端测试：4 个新 RPC actor 缺失/匿名 → `Unauthenticated`；参数校验 → `InvalidArgument`；nil DB → 通用 `Internal` |
| `document_write_handler_internal_test.go` | 包内单元/fake 测试：5 个写/删除 RPC 的 actor 缺失/匿名、请求校验（内容/editorData 长度、visibility、saveSource、Timestamp、id 空值）、请求→`app` input 映射（含 `parent_id` 三态、metadata presence）、响应映射、创建后 `FindByIDFull` 回读、`mapAppError` 错误码矩阵与脱敏 |
| `document_write_handler_test.go` | 无 DB Connect 端到端测试：5 个写/删除 RPC 的 actor 缺失/匿名 → `Unauthenticated`，以及参数校验 → `InvalidArgument` |
| `knowledge_base_pg_test.go`、`main_test.go` | 真实 PostgreSQL 17 集成测试（唯一临时库 + 全量 Goose 迁移，结束 `DROP DATABASE ... WITH (FORCE)` 且校验无残留）：8 个 KnowledgeBase RPC 生命周期、personal/workspace 作用域隔离、不可见资源 `NotFound`、workspace 文件/文档关联、DeleteAll 作用域与专用库保护 |
| `knowledge_base_ops_handler.go` | LOBE-770：`KnowledgeBaseOpsService` 8 个 RPC（`SetKnowledgeBaseVisibility`、`PublishKnowledgeBaseToWorkspace`、`TransferKnowledgeBase`、`CopyKnowledgeBaseToWorkspace`、`ReorderKnowledgeItems`、`RepairKnowledgeTree`、`GetKnowledgeTreeHealth`、`GetAgentSpaces`）；与 `KnowledgeBaseHandler` 共用 store/权限适配器，经 `OpsHandler`/`MountOps` 挂载 |
| `knowledge_base_ops_handler_test.go`、`knowledge_base_ops_handler_internal_test.go`、`knowledge_base_ops_pg_test.go` | LOBE-770：新 RPC 的 actor/参数/错误脱敏单测、fake store 映射测试与真实 PG 权限/可见性/转移/复制/重排/修复/agentSpaces 集成测试 |
| `proto/lobehub/v1/knowledge/knowledge_base_ops.proto` | `KnowledgeBaseOpsService` 独立契约；`knowledge.proto` 追加 `KnowledgeBase.member_restricted` / `permission_manageable`（17/18）字段 |
| `document_handler_pg_test.go` | 真实 PG 集成测试：`GetDocument` 全字段（content/editorData/pages/metadata）与 scope 隔离；历史列表/head/游标分页/30 天窗口/compare；跨用户与跨 workspace 不可见、空列表、软删与 agentShare provenance 隐藏 |
| `document_query_pg_test.go` | 真实 PG 集成测试（经 ConnectRPC client + 生产 handler）：`QueryDocuments` personal/workspace 成功、fileTypes/sourceTypes/creator/standaloneOnly 过滤、title/createdAt/updatedAt 排序、current/pageSize 分页与 total、空结果与跨 scope 隔离；`GetFolderBreadcrumb` 嵌套链、slug/id 解析、filename/id 回退、不可见父截断、缺失/软删/跨 scope `NotFound`；`SaveDocumentHistory` personal/workspace 写入、diff 节点归一、manual 重复建新版本、autosave 桶合并、五种 source、跨 scope/软删/缺失 `NotFound`；`SnapshotPageVersion` personal owner / workspace owner·member·viewer / general view 拒绝 / collaborator edit 允许 / 私有与跨 scope、不写 history；actor 缺失与参数校验 |
| `document_write_pg_test.go` | 真实 PG 集成测试（经生成的 ConnectRPC client 与生产 handler）：创建/批量创建/更新/删除/批量删除的 personal 与 workspace 成功路径、slug 父解析、非法父/环/非法 editorData 写前零写入、受限知识库/跨 scope/他人 private 拒绝、字符统计（UTF-16 与行数）、history/save_source 字段、批量部分失败语义、权限行清理、actor 缺失与参数错误 |
| `document_authz_pg_test.go` | 真实 PG 集成测试（LOBE-753）：`GetDocument` allowed/forbidden/not-found 矩阵（成员、viewer、非成员、他人 private、跨 workspace、软删、agentShare provenance、personal↔workspace）；受限 KB 守卫覆盖直接 KB、file 关联、open KB + restricted file 三条路径及 `GetDocument` / 历史四 RPC / `SaveDocumentHistory` / `SnapshotPageVersion`；`QueryDocuments` workspace 成员校验与受限 KB 排除（含 total）；历史只读/保存的 workspace 权限拒绝与空列表/NotFound；拒绝路径不写历史行 |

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

  rpc QueryDocuments(QueryDocumentsRequest) returns (QueryDocumentsResponse);
  rpc GetFolderBreadcrumb(GetFolderBreadcrumbRequest) returns (GetFolderBreadcrumbResponse);
  rpc SaveDocumentHistory(SaveDocumentHistoryRequest) returns (SaveDocumentHistoryResponse);
  rpc SnapshotPageVersion(SnapshotPageVersionRequest) returns (SnapshotPageVersionResponse);

  rpc CreateDocument(CreateDocumentRequest) returns (CreateDocumentResponse);
  rpc CreateDocuments(CreateDocumentsRequest) returns (CreateDocumentsResponse);
  rpc UpdateDocument(UpdateDocumentRequest) returns (UpdateDocumentResponse);
  rpc DeleteDocument(DeleteDocumentRequest) returns (DeleteDocumentResponse);
  rpc DeleteDocuments(DeleteDocumentsRequest) returns (DeleteDocumentsResponse);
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
| `GetDocument` | `document.getDocumentById` → `getDocumentForViewer` → `DocumentService.getDocumentById` | `DocumentModel.findById`（`select()` 全部列）+ `assertContentsNotInRestrictedKnowledgeBase` + `getDocumentForViewer` view 权限区分（本层已接受限 KB 守卫与 workspace 成员/资源 view 判定）+ `FileService.getFileAccessUrl`（LOBE-791 已接入 `FileURLAccessor` 解析 file-backed `source`） | `GetDocument` → 受限 KB 守卫 → `DocumentStore.FindByIDFull` → workspace `DocumentViewAccessResolver` → `resolveDocumentSource`（`source_type=file` 或有 `file_id` 且非绝对 http(s) URL） | `{id}` → `{document}`（缺失/软删/跨 workspace/agentShare → `NotFound`；他人 private/非成员同 workspace → `PermissionDenied`） |
| `ListDocumentHistory` | `document.listDocumentHistory` | `assertContentsNotInRestrictedKnowledgeBase` + `DocumentHistoryService.listDocumentHistory` + `historySince = getFreeDocumentHistorySince()` | `ListDocumentHistory` → 受限 KB 守卫 + workspace view 权限 → `DocumentHistoryStore.ListHistory` | `{document_id, limit?, include_current?, before_id?, before_saved_at?}` → `{items[], next_before_id?, next_before_saved_at?}` |
| `GetDocumentHistoryItem` | `document.getDocumentHistoryItem` | `assertContentsNotInRestrictedKnowledgeBase` + `DocumentHistoryService.getDocumentHistoryItem` + `historySince` | `GetDocumentHistoryItem` → 受限 KB 守卫 + workspace view 权限 → `DocumentHistoryStore.GetHistory` | `{document_id, history_id}` → `{item}`（`history_id="head"` 返回当前文档） |
| `CompareDocumentHistoryItems` | `document.compareDocumentHistoryItems` | `assertContentsNotInRestrictedKnowledgeBase` + `DocumentHistoryService.compareDocumentHistoryItems`（两次 scoped 读取）+ `historySince` | `CompareDocumentHistoryItems` → 受限 KB 守卫 + workspace view 权限 → `DocumentHistoryStore.GetHistoryItems` | `{document_id, from_history_id, to_history_id}` → `{from, to}`（不计算 diff，与基线一致） |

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

- **身份绝不入请求**：所有 21 个请求都不带 `user_id` / `workspace_id`；actor 只从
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

### 2.4 Document 写/删除 RPC 映射（新增 5 个）

| Proto RPC | 基线 procedure / service | 基线写入路径 | 本层实现（handler → app / store） | 请求 → 响应 |
| --- | --- | --- | --- | --- |
| `CreateDocument` | `document.createDocument` → `createDocumentFromInput` → `DocumentService.createDocument` | `writeFlow.ts` + `DocumentModel.create` + `ResourcePermissionModel.setAccessLevel` | `CreateDocument` → `app.CreateDocumentFromInput`（生产 `wiring.NewDocumentWriteContext`）→ `FindByIDFull` 回读 | `CreateDocumentRequest{...}` → `{document}`（完整 `Document` 行） |
| `CreateDocuments` | `document.createDocuments` → 批量 `DocumentService.createDocuments` | 逐条 `createDocument`（`Promise.all`，无跨条事务） | `CreateDocuments` → `app.CreateDocumentsFromInput` → 逐条 `FindByIDFull` 回读 | `{documents[]}` → `{documents[]}`（与输入同序） |
| `UpdateDocument` | `document.updateDocument` → `updateDocumentFromInput` → `updateDocumentThroughRoom` → `DocumentService.updateDocument` | `writeFlow.ts` + scoped `DocumentModel` 事务更新 + history/files/mention/work 副作用 | `UpdateDocument` → `app.UpdateDocumentFromInput` → `RoomWriter`（`UpdateDocumentAtomic` 单事务：锁行/并发/锁守卫/额度/history/mention/files/outbox）+ 可选 Work/resource-event hook | `UpdateDocumentRequest{...}` → `{added_mention_user_ids[], history_appended, id, saved_at?, updated_at}` |
| `DeleteDocument` | `document.deleteDocument` → `DocumentService.deleteDocument` + `ResourcePermissionModel.removeAll` | `DocumentModel.delete`（`custom/folder` 递归子节点）+ 权限清理 | `DeleteDocument` → `app.DeleteDocumentFromInput` → `DocumentStore.DeleteSubtree` + `ResourcePermissionRemover` | `{id}` → `{deleted}`（被硬删除的 `documents` 行数，含可见文件夹子树） |
| `DeleteDocuments` | `document.deleteDocuments` → 批量 `DocumentService.deleteDocuments` + `removeAll` | 去重 + `findByIds` 预检 + 逐个递归删除 | `DeleteDocuments` → `app.DeleteDocumentsFromInput` | `{ids[]}` → `{deleted}`（去重后各根节点及可见文件夹子树删除总数） |

#### 2.4.1 请求字段与校验

- **身份绝不入请求**：5 个写/删除请求都不带 `user_id` / `workspace_id`；handler 复用
  `resolveActor(ctx)` 从 `kernel.ActorContext` 取 `UserID` / `WorkspaceID`，并传给
  `wiring.NewDocumentWriteContext(db, app.Actor{...})`。`WorkspaceID == ""` 为 personal，
  否则为 workspace。缺失/匿名/非法 principal → `Unauthenticated`（不构造 write context）。
- **`CreateDocumentRequest`**：`content?`、`editor_data?`、`file_type?`、
  `knowledge_base_id?`、`metadata?`（`google.protobuf.Struct`：未设置 = 不写，空对象 =
  写 `{}`）、`parent_id?`（id 或 slug）、`slug?`、`title`、`visibility?`、
  `operation_id?`。`title` 在基线 zod 中是必填 `z.string()`，但 proto3 标量无法区分
  缺失与空串，因此本契约只承载值、不校验「是否存在」；`visibility` 未设置为 nil（由
  schema 默认 / KB 可见性继承决定），显式 `UNSPECIFIED` 或未知值 → `InvalidArgument`。
  `content` 上限 10,000,000 UTF-16 码元、`editor_data` 上限 50,000,000 UTF-16 码元
  （对应 `DOCUMENT_CONTENT_MAX_LENGTH` / `DOCUMENT_EDITOR_DATA_MAX_LENGTH`），超限由
  handler 在进入 app 前拒绝为 `InvalidArgument`。`operation_id` 非空时交给
  `WorkRegistrar`：仅 owned 且 `running` 的 `agent_operations` 会为创建出的文档登记
  `created` Work 版本；错误 best-effort 吞掉，不影响创建结果。
- **`CreateDocumentInput` / `CreateDocumentsRequest`**：嵌套类型与 `CreateDocumentRequest`
  相同但无 `operation_id`。空 `documents` 列表合法，返回空列表。
- **`UpdateDocumentRequest`**：`id`（必填，空串 → `InvalidArgument`）、
  `break_autosave_window?`、`content?`、`editor_data?`、`expected_updated_at?`、
  `file_type?`、`lock_owner_id?`、`metadata?`、`parent_id?`、`restore_from_history_id?`、
  `save_source?`、`title?`、`operation_id?`。`expected_updated_at` 必须是合法
  `Timestamp`，在更新事务内对锁定行与 `documents.updated_at` 毫秒版本比较，不一致返回
  `CodeAborted`（`Document has been updated by another session`）。`save_source` 仅接受
  `autosave` / `manual` / `restore` / `system` / `llm_call`，显式 `UNSPECIFIED` →
  `InvalidArgument`；未设置时 history 默认 `autosave`。`restore_from_history_id` 仅为
  基线入参兼容透传（服务端不反查历史，恢复 body 由 `content`/`editor_data` 提供，并以
  `save_source=restore` 记录）。`operation_id` 非空且本次带 `content` 或 `title` 时，
  为该 running owned 操作登记 `updated` Work 版本（best-effort）。
- **`parent_id` 三态编码**（proto3 无法同时表达「未设置」与「显式 null」）：
  - `parent_id` 未设置 → 不修改父节点；
  - `parent_id` 已设置但为空串 `""` → 显式解除父节点（写 SQL NULL，对应基线
    `parentId: null`）；
  - `parent_id` 为非空字符串 → 移动到该 id 之下。
- **基线 `UpdateDocumentParams` 的 `history` / `origin` / `writeSource` / `lockOwnerId`
  等字段**：tRPC zod schema 并不把 `history` / `origin` / `writeSource` 暴露给调用方，
  handler 固定 `WriteSource = user`、无 history attribution / origin；`lock_owner_id`
  与 `restore_from_history_id` 接收并透传到 `app.UpdateDocumentInput`。`RoomWriter`
  在协作文档 body 变更时用 `lock_owner_id` 做 edit-lock 守卫（冲突 `CodeAborted`
  `Document is being edited by another user`）；`restore_from_history_id` 不反查历史。
- **`DeleteDocumentRequest { id }`**：空 `id` → `InvalidArgument`。
  **`DeleteDocumentsRequest { ids[] }`**：空列表合法（返回 `deleted: 0`）；任一空串元素 →
  `InvalidArgument`（`document id is required`）。

#### 2.4.2 写前校验顺序与响应字段

- **创建（单条）**：`CreateDocument` 按基线 `createDocumentFromInput` 顺序执行：
  1. `parent_id` 通过 scoped `DocumentLookup.FindBySlug` 解析（查不到则按 id 继续）；
  2. workspace 下 `AssertCanCreateUnderParent`（父必须可见、同 workspace、非他人 private）
     与 `AssertCanCreateInKnowledgeBase`（KB 可浏览）；
  3. 解析 `editor_data` 序列化 JSON 并执行 `core.ResolveDocumentWrite`（HTML 丢弃
     editorData；合法 Lexical 原样保留；Markdown 去掉与 title 重复的首个 H1 并生成
     editorData；folder 不做 Markdown 转换）；
  4. `core.AssertDocumentWriteWithinLimit`（UTF-16 字符数，前值 0，来源 user）；
  5. 进入 `DocumentWriter.CreateDocument`：KB 存在性/可见性继承、父守卫
     `core.AssertValidDocumentParent`、元数据 `agentShare` 剥离、写入 `documents`；
  6. workspace 且创建结果 `visibility != private` 时写入默认 `edit` 权限行。
  任一步失败都不会写入 `documents` 行。响应 `CreateDocumentResponse.document` 通过
  scoped `FindByIDFull` 回读完整行（与基线返回 `DocumentItem` 对齐，而非只返回 app
  层的精简 `CreateDocumentResult`）。
- **批量创建**：`CreateDocumentsFromInput` 先对全部条目做只读预检（slug 解析 +
  editorData 解析/`ResolveDocumentWrite` + 去重后的父与 KB 守卫 +
  `core.AssertValidDocumentParent` + 写额度检查），预检失败零写入；预检通过后按输入顺序
  逐条写入。与基线一致，批量没有跨条事务：写入阶段某条失败时（例如 personal 下第二条
  引用不存在的 KB），之前的行已提交、不回滚；只有全部创建成功后才在 workspace 为
  `visibility != private` 的行回填默认权限。
- **更新**：`UpdateDocumentFromInput` 先执行 restricted-KB 内容守卫，再按需读取当前文档，
  对真实父变更检查旧父、新父与 `core.AssertValidDocumentParent`（self / 存在 / 同库 /
  folder / 环），随后解析 editorData / `ResolveDocumentWrite`。`RoomWriter` 在单事务内
  `FOR UPDATE` 锁定 scoped 文档行（不可见/不存在 → `NotFound "Document not found"`）：
  先在锁定行上校验 `expectedUpdatedAt`（不一致 → `Aborted "Document has been updated by
  another session"`），再按基线顺序执行 HTML editorData 丢弃/清理、accepted-view 比较、
  mention diff、协作文档 edit-lock 守卫（`lock_owner_id`，冲突 → `Aborted "Document is
  being edited by another user"`）、更新路径写额度检查（`previousCharCount` vs
  `nextCharCount`），然后写 `documents`（字段 + `updated_at`）、同事务追加/合并
  `document_histories`（快照为更新前 accepted view；`save_source` 缺省 `autosave`；
  `break_autosave_window`、`history` attribution 透传）、同步 backing `files` 行的
  name/parentId 并写 document/file FTS outbox。无字段且无 history 时不写行、返回当前
  `updated_at`。`UpdateDocumentResponse` 映射：`added_mention_user_ids`（accepted view
  新增 member mention）、`history_appended`（仅 accepted editorData 变化时为 true）、
  `id`、`saved_at?`（仅 `history_appended=true` 时为提交后的 `updated_at`，否则 unset）、
  `updated_at`；历史 id 在 app 结果 `HistoryID` 中供内部/测试使用，不新增 proto 字段。
- **删除（单条）**：`DeleteDocumentFromInput` 顺序：scoped `FindByID`（不可见/不存在 →
  `NotFound "Document not found"`）→ workspace restricted-KB 内容守卫
  （`Only knowledge base managers can view this document/file` → `PermissionDenied`）→
  `DocumentDeleter.DeleteDocument`（`DocumentStore.DeleteSubtree` 硬删除根节点与可见
  文件夹子树）→ workspace 删除该资源的全部 `resource_permissions` 行（workspace 级授权 +
  成员协作授权）。`deleted` 为实际删除的 `documents` 行数（`custom/folder` 级联包含可见
  子节点）。
- **删除（批量）**：先去重（保留首次出现顺序）；空列表返回 0；`FindByIDs` 要求每个 id
  均可见，否则在任何删除前返回 `NotFound "One or more documents were not found or are
  not accessible"`；workspace restricted-KB 守卫对全部去重 id 预检，失败零删除；随后
  逐个删除并累加计数（无跨条事务，写库阶段中途失败可能留下已删行，与基线
  `Promise.all` 一致）；最后由 `ResourcePermissionRemover` 清理请求 id 的权限行。
- **`DeleteSubtree`**：递归 CTE 按调用者 ownership 作用域（personal：`user_id = actor
  AND workspace_id IS NULL`；workspace：同 workspace，且 public / 本人 private）与
  `is_deleted IS NOT TRUE` 收集根节点与可见文件夹后代后一次性删除。与基线
  `DocumentService.deleteDocument` 一致，只有 `custom/folder` 节点会继续向下递归：folder
  的非 folder 子节点只删除自身，其子节点不会被递归删除，而由 `parent_id` 外键
  `ON DELETE SET NULL` 提升为根节点。他人 private 子节点不会被删除（与基线子节点查询的
  `buildWorkspaceWhere` 过滤一致）；软删行不参与。

#### 2.4.3 `DocumentWriteContext` 生产装配用法

`KnowledgeBaseHandler.newWriteContext` 默认调用
`wiring.NewDocumentWriteContext(db, app.Actor{UserID, WorkspaceID})`，按请求构造一份不可变
上下文（不跨请求复用）：

```go
wctx := wiring.NewDocumentWriteContext(db, app.Actor{
    UserID:      actor.UserID(),
    WorkspaceID: actor.WorkspaceID(), // "" = personal
})
created, err := app.CreateDocumentFromInput(ctx, wctx, input)
```

可选注入：`wiring.WithCharLimitChecker`、`wiring.WithSnapshotBuilder`、
`wiring.WithAfterResponse`、`wiring.WithMentionNotifier`、`wiring.WithEditLockChecker`、
`wiring.WithDocumentWorkRegistrar`、`wiring.WithResourceEventPublisher`、
`wiring.WithCallerAgentVisibility`；handler 通过
`api.WithKnowledgeBaseWriteOptions(...)` 追加这些选项（后应用者覆盖默认）。默认值：

- `SnapshotBuilder`：`wiring.NewMarkdownSnapshotBuilder()`，把常见 Markdown 块（标题、
  段落、围栏代码、引用、有序/无序列表）转换为 Lexical 形状的 JSON；它是确定性简化实现，
  不追求基线 Node headless editor 的 CommonMark / 节点 id 完全等价；
- `AfterResponse`：`ImmediateAfterResponse`（同步执行，对应无 `after()` host 时的基线
  回退）；
- `CharLimitChecker`：`core.UnlimitedDocumentCharLimitChecker`（基线默认不限额）；生产
  可注入 plan 限额实现；
- `EditLockChecker`：`wiring.RedisDocumentEditLock`（platform Redis unprefixed
  `editlock:document:<id>`；未配置/出错 fail-open），可注入 fake；
- `WorkRegistrar`：`wiring.NewDocumentWorkRegistrar(db)` 真实 PG `works`/`work_versions`；
- `ResourceEvents`：`wiring.NoopResourceEventPublisher`（真实 realtime transport 未接，见 §6）；
- `MentionNotifier`：默认 nil（mention diff 已计算，注入 notifier 后按权限复核/去重/
  AfterResponse 投递，见 §6）。

删除路径复用同一 `DocumentWriteContext` 的 `DocumentDeleter` 与
`ResourcePermissionRemove` 端口；`wiring` 包另提供 `NewDocumentDeleter` 与
`NewResourcePermissionRemover` 供高级调用方直接装配。

### 2.5 Document 查询 / 面包屑 / 历史写入 RPC 映射（新增 4 个，LOBE-715）

| Proto RPC | 基线 procedure / service | 基线实现 | 本层实现（handler → store） | 请求 → 响应 |
| --- | --- | --- | --- | --- |
| `QueryDocuments` | `document.queryDocuments` → `DocumentService.queryDocuments` → `DocumentModel.query` | scoped query + filters/order/limit/offset/total + workspace 受限 KB `excludeKnowledgeBaseIds` | `QueryDocuments` → workspace 成员校验 + `KnowledgeBaseAccess.RestrictedKnowledgeBaseIDs` → `DocumentStore.QueryDocuments` | `{creator?, current?, file_types[], page_size?, sort_by?, source_types[], standalone_only?}` → `{items[], total}` |
| `GetFolderBreadcrumb` | `document.getFolderBreadcrumb` | `findBySlug(slug) ?? findById(slug)` + 逐级 scoped `findById(parentId)`，`name = title || filename || 'Untitled'`，`slug = slug || id` | `GetFolderBreadcrumb` → `DocumentStore.FolderBreadcrumb` | `{slug}` → `{items[]{id,name,slug}}`（root→目标；缺失/不可见 → `NotFound`，见 §6） |
| `SaveDocumentHistory` | `document.saveDocumentHistory` → `DocumentService.saveDocumentHistory` → `DocumentHistoryService.createHistory` | `assertContentsNotInRestrictedKnowledgeBase` + scoped `findById` + `normalizeEditorDataDiffNodes(JSON.parse(editorData))` + `createHistory`（autosave 10 分钟窗口合并、按 source trim） | `SaveDocumentHistory` → 受限 KB 守卫 + workspace view 权限 → `core.NormalizeEditorDataDiffNodes` → `DocumentHistoryStore.CreateHistory` | `{document_id, editor_data, lock_owner_id?, save_source}` → `{history_id, saved_at}` |
| `SnapshotPageVersion` | `document.snapshotPageVersion` → `resolvePageAccess` + `snapshotPageThroughRoom` | restricted KB 守卫 + `resolvePageAccess === 'edit'`（个人 owner / workspace 资源权限 evaluator）+ `recorded` | `SnapshotPageVersion` → 受限 KB 守卫 → scoped `FindByIDFull` + `wiring.PageAccessResolver.CanEditPage` → `{recorded:false}`（native 无 live room） | `{document_id, save_source(manual)}` → `{recorded}` |

#### 2.5.1 字段与语义说明

- **`QueryDocumentsRequest`**：字段严格对应基线 tRPC zod 入参
  `{creator?, current?, fileTypes?, pageSize?, sortBy?, sourceTypes?, standaloneOnly?}`，不含基线
  `DocumentModel.query` 内部参数（`keyword` / `parentId` / `offset` / `excludeKnowledgeBaseIds`）。
  `creator` 枚举 `self|others`；`sort_by` 枚举 `updatedAt|createdAt|title`。未设置时沿用 store/模型默认；
  显式 `UNSPECIFIED`、未知枚举、负 `current` / 负 `pageSize`、`page_size > 100` 返回
  `InvalidArgument`（基线 zod `max(100)`）。`file_types` / `source_types` 为空时不加对应 IN 过滤；
  `source_types` 为空时与基线一样排除 `agent` / `agent-signal`。`items` 为基线 query 的 summary 投影
  （`content` / `editor_data` / `pages` 未设置），`total` 为分页前总行数。workspace 作用域下先校验
  active 成员，再导出 `RestrictedKnowledgeBaseIDs` 传入 `ExcludeKnowledgeBaseIDs`，使 listing 与
  `total` 均在查询内剔除受限（member No-access）知识库及其文件关联文档（LOBE-753）。
- **`GetFolderBreadcrumbRequest`**：`slug` 先按 slug 再按 id 解析（兼容 folder URL 的 id 与旧 slug），
  返回 root→目标节点链；`name` 应用 `title → filename → "Untitled"`，`slug` 应用 `slug → id`。
  store 对缺失/不可见/软删目标返回空 slice，handler 将空链映射为 `NotFound "document not found"`
  （基线返回空数组，见 §6 差异说明）。不可见父节点会截断其上方链（与基线 `findById` 返回
  undefined 一致）。
- **`SaveDocumentHistoryRequest`**：`editor_data` 是序列化 Lexical JSON 字符串（与基线 zod 入参一致），
  按 UTF-16 码元上限 50,000,000 校验；非法 JSON 或非法/`UNSPECIFIED` `save_source` 返回
  `InvalidArgument`。handler 解析 JSON 后调用 `core.NormalizeEditorDataDiffNodes` 还原 diff 节点
  origin 内容，再交给 `CreateHistory`（autosave 同 10 分钟桶合并、llm_call operation 合并、按
  save_source trim 均由 store 实现）。响应 `{history_id, saved_at}` 对应基线 service 返回。
  `lock_owner_id` 仅为入参对齐接收，协同 edit-lock 守卫未实现（§6）。LOBE-753 起先执行受限 KB
  守卫与 workspace view 权限检查，非授权调用返回 `PermissionDenied` 且不写历史行。
- **`SnapshotPageVersionRequest`**：`save_source` 仅接受 `MANUAL`（基线 `z.enum(['manual'])`），
  其他值含 `UNSPECIFIED` → `InvalidArgument`。先执行受限知识库内容守卫（`PermissionDenied`），再按
  actor scope `FindByIDFull` 确认 owner/workspace 可见性（缺失/不可见/软删/跨 scope → `NotFound`），
  再由 `wiring.PageAccessResolver` 复刻
  `resolvePageAccess`：personal 仅创建者可 edit；workspace 用 identity `PermissionEvaluator`
  （成员角色 RBAC codes + 资源 general access + collaborator grant）判定 edit/view/none，非 edit
  返回 `PermissionDenied "No permission to edit this page"`。通过后因 native 尚无 live collab
  room，返回 `recorded:false`（基线无 live room 时同样返回 false），不写 history 行。
- **作用域**：4 个新 RPC 都从 `kernel.ActorContext` 取 actor，并每请求构造 scoped
  `DocumentStore` / `DocumentHistoryStore`；请求字段从不携带 user/workspace id。

## 3. Actor 来源与中间件接线

- `kernel.WithActorContext(ctx, actor)` 注入认证层产出的不可伪造
  `*kernel.ActorContext`；21 个 RPC 每个都先 `resolveActor(ctx)`：
  - context 无 actor、actor 为 `anonymous` / `webhook`（无 UserID）或 principal
    非法/缺 UserID → `CodeUnauthenticated`（不构造 store、不调用 service）；
  - 否则取 `actor.UserID()` 与 `actor.WorkspaceID()`。
- 每个 RPC 都按请求构造新的 scoped store（不跨请求复用）：
  - KnowledgeBase RPC：`store.NewKnowledgeBaseStore(db, KnowledgeBaseStoreOptions{UserID, WorkspaceID})`；
  - `GetDocument` / `QueryDocuments` / `GetFolderBreadcrumb` / `SnapshotPageVersion` 可见性读取：
    `store.NewDocumentStore(db, DocumentStoreOptions{UserID, WorkspaceID})`，分别调用
    `FindByIDFull` / `QueryDocuments` / `FolderBreadcrumb`；
  - 3 个历史读 RPC 与 `SaveDocumentHistory`：
    `store.NewDocumentHistoryStore(db, DocumentHistoryStoreOptions{UserID, WorkspaceID})`，
    分别调用 `ListHistory` / `GetHistory` / `GetHistoryItems` / `CreateHistory`；
  - `SnapshotPageVersion` 额外调用 `wiring.NewPageAccessResolver(db).CanEditPage`（`wiring/page_access.go`）
    复刻基线 `resolvePageAccess`（personal owner / workspace identity evaluator + general access +
    collaborator grant）；
  - 5 个写/删除 RPC：按 actor 构造 `wiring.NewDocumentWriteContext(db, app.Actor{...})`，
    再调用 `app.CreateDocumentFromInput` / `app.CreateDocumentsFromInput` /
    `app.UpdateDocumentFromInput` / `app.DeleteDocumentFromInput` /
    `app.DeleteDocumentsFromInput`。
  `actor.WorkspaceID()` 为空时 `WorkspaceID = nil`（personal 模式），非空时传指针拷贝
  （workspace 模式）。
- 读/历史 RPC 的权限守卫（LOBE-753）：
  - 受限知识库内容守卫复用 `wiring.KnowledgeBaseAccess.AssertContentsNotInRestrictedKnowledgeBase`，
    覆盖 `GetDocument`、`ListDocumentHistory`、`GetDocumentHistoryItem`、`CompareDocumentHistoryItems`、
    `SaveDocumentHistory`、`SnapshotPageVersion`；`QueryDocuments` 使用
    `wiring.KnowledgeBaseAccess.RestrictedKnowledgeBaseIDs` 生成 `ExcludeKnowledgeBaseIDs`。
  - workspace 成员/资源 view 权限通过 `wiring.DocumentViewAccessResolver.ResolveDocumentViewAccess`
    复刻基线 `getDocumentForViewer` / `canViewDocumentContent`：无作用域读取 live 文档元数据，缺失/
    软删/跨 workspace 返回 `None`（维持 `NotFound`/空列表），同 workspace 但 membership、RBAC
    `document:read:*`、visibility 或资源权限拒绝返回 `Denied`（`PermissionDenied
    "You do not have permission to view this document"`）。`QueryDocuments` / `GetFolderBreadcrumb`
    额外用 `IsActiveWorkspaceMember` 拒绝非成员（`PermissionDenied "You do not have permission to
    view this resource"`）。`SaveDocumentHistory` 复用 view 权限检查，未进入 JSON 解析前先拒绝。
  - personal 作用域仍只按 store 的 `user_id` scope 隔离；`SnapshotPageVersion` 的 edit 判定继续由
    `wiring.PageAccessResolver.CanEditPage` 负责。
- 本服务已由 `internal/edge/assembly/runtime.go` 挂载（knowledge 域 10/10 服务含 FileService/UploadService）；以下为独立挂载示例：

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

API key scope 与 OSS/Cloud 的 `withScopedPermission` RBAC 中间件门（`document:create` /
`document:update` / `document:delete`）属于 edge/后续任务，handler 当前不读
`APIKeyScopes`，也未在 edge 做 scoped-permission 拒绝（OSS 基线本身是 no-op）。读/历史 RPC
已按 LOBE-753 接入受限知识库守卫与 workspace 成员/view 权限判定（见上）；写与删除 RPC
已通过 `DocumentWriteContext` 接入 `ResourceMeta`、`KnowledgeBaseAccess`（KB 可浏览 + 受限内容
守卫）、`WorkspacePermissions` 与 `DocumentContentAccess` 等权限端口。handler 不做 OSS/Cloud scoped-permission 拒绝（OSS 基线本身为 no-op）；edge scope/限流/tracing 中间件已由 `internal/edge/middleware` 与 assembly 统一提供。

## 4. 错误码映射

| 条件 | 来源 | ConnectRPC code | 消息 |
| --- | --- | --- | --- |
| 无 actor / 匿名 / 非法 principal | `resolveActor` | `CodeUnauthenticated` | `authentication required`（21 个 RPC 全部前置） |
| nil 请求、缺 `id` / `knowledge_base_id` / `name`、缺 `value`、非法或 `UNSPECIFIED` visibility；Document 缺 `id`/`document_id`/`history_id`/`from_history_id`/`to_history_id`、`limit < 1`、`before_id` 与 `before_saved_at` 不成对、非法 `beforeSavedAt`；`QueryDocuments` 非法/`UNSPECIFIED` creator 或 sortBy、负 `current`/`page_size`、`page_size > 100`；`GetFolderBreadcrumb` 空 `slug`；`SaveDocumentHistory` 空 `document_id`/非法 JSON/`editor_data` 超 50,000,000 UTF-16 码元/非法或 `UNSPECIFIED` `save_source`；`SnapshotPageVersion` 空 `document_id`/`save_source` 非 `MANUAL` | handler 校验 | `CodeInvalidArgument` | 固定安全消息（如 `id is required`、`beforeId and beforeSavedAt must be provided together`、`pageSize must be at most 100`、`editorData must be valid JSON`、`saveSource must be manual`） |
| 写/删除请求参数错误：`content` > 10,000,000 / `editor_data` > 50,000,000 UTF-16 码元、非法/`UNSPECIFIED` visibility 或 saveSource、非法 `expectedUpdatedAt`、空 `id`、`ids[]` 含空串 | handler 校验 | `CodeInvalidArgument` | 固定安全消息（如 `content is too long`、`visibility must be private or public`、`saveSource is invalid`、`id is required`） |
| KnowledgeBase 资源缺失、软删除、跨 user/workspace、他人 private | `FindByID` 返回 nil | `CodeNotFound` | `knowledge base not found` |
| `GetDocument` 缺失、软删除、跨 user/workspace、agentShare provenance | `FindByIDFull` 返回 nil（workspace 下再经 `DocumentViewAccessResolver` 确认 `None`） | `CodeNotFound` | `document not found` |
| `GetDocument` 同 workspace 但无权 view（他人 private、非成员、缺少 `document:read` 能力等） | `DocumentViewAccessResolver` 返回 `Denied` / view 检查失败 | `CodePermissionDenied` | `You do not have permission to view this document` |
| Document 读/历史/保存/快照命中受限（member No-access）知识库文档（直接 KB、文件关联或 open KB + restricted file） | `KnowledgeBaseAccess.AssertContentsNotInRestrictedKnowledgeBase` 返回 FORBIDDEN | `CodePermissionDenied` | `Only knowledge base managers can view this document` / `...this file` |
| `QueryDocuments` / `GetFolderBreadcrumb` 调用者携带 workspace scope 但非 active 成员 | `DocumentViewAccessResolver.IsActiveWorkspaceMember` 返回 false | `CodePermissionDenied` | `You do not have permission to view this resource` |
| 历史读/保存：同 workspace 文档无权 view（他人 private、非成员）；跨 workspace/缺失保持空列表或 `NotFound` | `DocumentViewAccessResolver` 返回 `Denied`（`None` 继续 store） | `CodePermissionDenied` | `You do not have permission to view this document` |
| `GetDocumentHistoryItem` / `CompareDocumentHistoryItems` 文档缺失/不可见 | `DocumentHistoryStore` 返回 `ErrDocumentNotFound` | `CodeNotFound` | `document not found` |
| 历史行缺失、属于其他文档、跨 user/workspace、超出 30 天 `historySince` 窗口 | `DocumentHistoryStore` 返回 `ErrHistoryNotFound` | `CodeNotFound` | `document history not found` |
| `GetFolderBreadcrumb` 缺失/不可见/软删/跨 scope（空链）；`SaveDocumentHistory` 缺失/不可见/软删/跨 scope（`ErrDocumentNotFound`）；`SnapshotPageVersion` 缺失/不可见/软删/跨 scope（`FindByIDFull` 返回 nil） | handler / `DocumentStore` / `DocumentHistoryStore` | `CodeNotFound` | `document not found` |
| `ListDocumentHistory` 缺失/跨 scope/软删返回空 `items`；`QueryDocuments` 空结果返回空 `items` 与 `total=0` | handler / store | `OK` | 空列表（不泄露存在性） |
| `SnapshotPageVersion` 可见但无 edit 权限（workspace general view / viewer role / 非成员等） | `wiring.PageAccessResolver.CanEditPage` 返回 false | `CodePermissionDenied` | `No permission to edit this page` |
| 写/删除 app 层 `NotFound`：父文档不可见/不存在（workspace `Parent document not found` 或 `DOCUMENT_PARENT_NOT_FOUND`）、KB 不存在（`Knowledge base not found: <id>` / `Resource not found`）、待更新/删除文档不可见或不存在（`Document not found`）、批量删除任一 id 不可见（`One or more documents were not found or are not accessible`） | `mapAppError`（`ErrorKindNotFound`） | `CodeNotFound` | app 层调用方安全消息（含基线错误消息） |
| 写/删除 app 层 `Forbidden`：受限知识库内容（`Only knowledge base managers can view this document/file`）、不可浏览知识库（`You do not have permission to view this resource`） | `mapAppError`（`ErrorKindForbidden`） | `CodePermissionDenied` | app 层消息 |
| 写前非法输入：`Invalid editorData JSON`、父守卫 `DOCUMENT_PARENT_SELF/NOT_FOUND/NOT_FOLDER/OUTSIDE_KNOWLEDGE_BASE/CYCLE`、字符额度超限 | `mapAppError`（`ErrorKindBadRequest`） | `CodeInvalidArgument` | app 层安全消息 / 固定父守卫码 / 额度文案（不含 SQL 或绑定值） |
| 更新乐观并发冲突：`expectedUpdatedAt` 不匹配 | `mapAppError`（`ErrorKindConflict`） | `CodeAborted` | `Document has been updated by another session` |
| 预条件失败（`ErrorKindPreconditionFailed`） | `mapAppError` | `CodeFailedPrecondition` | app 层消息 |
| `DeleteKnowledgeBase` 命中 `type=agent/project` | handler 守卫 | `CodePermissionDenied` | `knowledge base belongs to an agent or project` |
| `store.ErrInvalidInput`（`WriteErrorInvalidInput` / 历史输入非法） | `mapStoreError` | `CodeInvalidArgument` | 固定安全消息（如 `invalid knowledge base input`） |
| `store.ErrConflict`（`WriteErrorConflict`，如 `23505` 重复 link） | `mapStoreError` | `CodeAlreadyExists` | `knowledge base resource already exists` |
| `store.ErrReferenceViolation`（`WriteErrorReference`，如 `23503` 缺失文件） | `mapStoreError` | `CodeNotFound` | `referenced resource not found` |
| app `ErrorKindInternal`（配置缺失、端口/数据库错误等内部失败） | `mapAppError` | `CodeInternal` | 固定 `"internal error"`；app 结构化错误仅暴露安全消息，不暴露 cause |
| `store.ErrNilDB`、`WriteErrorDatabase`、历史/文档存储未知或驱动错误、响应映射失败（未知枚举/非法 JSON 形状） | `mapAppError` fallback → `mapStoreError` / handler | `CodeInternal` | 固定 `"internal error"`，不携带 cause/SQL/绑定值 |
| `context.Canceled` / `context.DeadlineExceeded` | `mapAppError` / `mapStoreError` | `CodeCanceled` / `CodeDeadlineExceeded` | `request canceled` / `request deadline exceeded` |

`connect.NewError` 只包装 `errors.New(message)`，不附加 `WriteError.Cause()`、
`app.Error.Unwrap()` 或 metadata details；测试断言消息中不含 SQLSTATE、约束名、SQL 片段
或绑定值。`mapAppError` 对 `ErrorKindInternal` 一律折叠为 `"internal error"`。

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
  - `document_write_handler_internal_test.go`（包 `api`）：5 个写/删除 RPC 的
    actor 缺失/匿名、参数校验（长度上限、visibility / saveSource 非法值、Timestamp
    非法、空 id / 空 ids 元素）、请求→`app` input 映射（`metadata` presence、
    `parent_id` 三态、`expectedUpdatedAt`）、响应映射、创建后 `FindByIDFull` 回读、
    `mapAppError` 错误码矩阵（含 `Conflict → Aborted`、`Internal` 脱敏）；
    `document_write_handler_test.go`（包 `api_test`）覆盖无 DB 的 `Unauthenticated` /
    `InvalidArgument`。
  - `document_query_handler_internal_test.go`（包 `api`）与
    `document_query_handler_test.go`（包 `api_test`）：4 个新 RPC（`QueryDocuments` /
    `GetFolderBreadcrumb` / `SaveDocumentHistory` / `SnapshotPageVersion`）的 actor 缺失/匿名
    （不构造 store）、参数校验（枚举、负分页、pageSize 上限、空 slug、非法 JSON、长度上限、
    saveSource、空 documentId）、request→store 参数与响应映射、diff 节点归一、scoped store
    构造（personal nil / workspace 指针）、空链 NotFound、edit 授权/拒绝、错误码映射与 SQL 脱敏。
- 真实 PostgreSQL 17 集成测试（`knowledge_base_pg_test.go` /
  `document_handler_pg_test.go` / `document_query_pg_test.go` / `document_write_pg_test.go` /
  `document_write_side_pg_test.go` / `document_authz_pg_test.go` + `main_test.go`）：不 skip；每次运行创建唯一临时库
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
    - Document 写/删除（`document_write_pg_test.go`，全部经生成的 ConnectRPC client
      与生产 `api.NewKnowledgeBaseHandler(testDB)`）：
      - `CreateDocument` personal：slug 父解析（id 父同样覆盖）、Markdown 首标题剥离、
        默认 `custom/document` / `source=document` / `sourceType=api` / 生成 slug、
        UTF-16 `total_char_count` 与 `total_line_count`、metadata 往返与 `agentShare`
        剥离、空串 content 保留 vs 缺省 content 为 SQL NULL、editorData root 生成；
      - `CreateDocument` workspace：KB 可见性继承（public/private KB）、未设 visibility
        默认 public、public 文档回填 `document/edit` 权限行、private 文档不写权限行、
        缺失父 / 他人 private 父 / 不存在 KB / 跨 workspace KB 均写前拒绝且零新增；
      - `UpdateDocument`：content/editorData/title/metadata 更新与 UTF-16 / 行数重算、
        HTML 清空 `editor_data`、合法 editorData 保留、`expectedUpdatedAt` 命中与
        `CodeAborted` 冲突（行不变）、父节点移动 / 空串 detach / self-parent /
        folder cycle / 库内非 folder 父拒绝且行不变、缺失 / 跨用户 / 跨 workspace /
        他人 private `NotFound`、受限 KB 内容 `PermissionDenied`、workspace 成员可更新
        public 文档；
      - `DeleteDocument` / `DeleteDocuments`：personal 与 workspace 成功、去重计数、
        空批量、缺失/跨用户/跨 workspace 预检 `NotFound` 且零删除、受限 KB
        `PermissionDenied` 且零删除、workspace 删除清理 general access 与 collaborator
        `resource_permissions` 行、文件夹级联删除可见文件夹子树（非 folder 子节点的后代
        由 FK 置空 `parent_id`，他人 private 子节点保留并由 FK 置空 `parent_id`）；触发器
        强制数据库错误时返回固定 `Internal`（不泄露驱动 / SQL 文本），且批量中先前已删的
        行保持删除（无跨条回滚）；
      - `CreateDocuments`：输入顺序与完整 Document 返回、slug/id 父解析、预检失败
        （非法 editorData / 缺失父）零写入、personal 缺 KB 的中途失败部分提交（前一条
        保留、无回滚）、workspace 权限回填只覆盖非 private、受限 KB 预检零写入；
      - actor/参数：5 个 RPC 缺失/匿名 actor → `Unauthenticated`，非法 visibility /
        saveSource / 空 id / 空批量元素 → `InvalidArgument`，`operation_id` 走 owned/running
        Work 登记（未知/非 running no-op）；
      - 字符统计与 history 字段：emoji UTF-16 计数、行数、5 种 `save_source` 均可接受；
        content 变化产生 accepted editorData 变化时 `history_appended=true` 且
        `saved_at == updated_at`、写入 history 行；同一 accepted view 重发或 HTML 更新为
        `history_appended=false` 且 `saved_at` unset。
      - `document_write_side_pg_test.go`（LOBE-815）：API 级 history 追加/autosave 合并/
        `break_autosave_window`/restore/manual save_source、mention diff + notifier（权限复核/
        去重/AfterResponse）、KB mirror file 创建与 title/parent 同步、`operation_id` Work
        版本登记、`expectedUpdatedAt` 双请求并发仅一胜及 edit-lock `CodeAborted`。
  - `document_full_test.go`（store 包）：`FindByIDFull` 真实 PG 测试，验证完整列读取与
    `FindByID` summary 契约不变、personal/workspace 隔离、软删、agentShare provenance、
    `IncludeTrashed`、nil DB、SQL NULL vs 空串；`document_delete_test.go` 覆盖
    `DeleteSubtree` 的子树级联、作用域/软删隔离、跨用户零删除与 nil/空输入。
  - `../wiring` 的 `write_context_integration_test.go` 覆盖生产 `NewDocumentWriteContext`
    装配（Markdown 快照默认值、RoomWriter 事务内写额度拒绝、缺失文档 `NotFound`、
    删除与权限清理）。
  - `document_query_pg_test.go`：`QueryDocuments` 的 personal/workspace 成功、过滤/排序/
    分页/空结果与跨 scope 隔离；`GetFolderBreadcrumb` 嵌套链、slug/id 解析、不可见父截断、
    缺失/软删/跨 scope NotFound；`SaveDocumentHistory` personal/workspace 写入、diff 节点归一、
    manual 重复建新版本、autosave 桶合并、五种 saveSource、跨 scope/软删/缺失 NotFound；
    `SnapshotPageVersion` personal owner / workspace owner·member / general view 拒绝 /
    collaborator edit 允许 / viewer 拒绝 / 私有与跨 scope / 不写 history；actor 缺失与参数校验。
  - `document_authz_pg_test.go`（LOBE-753）：allowed/forbidden/not-found 文档读矩阵；受限 KB
    （直接 KB / 文件关联 / open KB + restricted file）在 `GetDocument`、历史四 RPC、
    `SaveDocumentHistory`、`SnapshotPageVersion` 上均 `PermissionDenied` 且不泄露内容/不写历史；
    `QueryDocuments` 成员校验与受限 KB 排除（含 total）；历史读写 workspace 权限拒绝、跨 workspace
    空列表/NotFound、缺失/软删空列表；拒绝路径 history 行数不变。
  - 若并发测试导致 PostgreSQL `SQLSTATE 53200`（内存不足），使用 `-p 1` 串行复跑。

## 6. 已知缺口 / 不在范围

任务范围为既有 8 个 KnowledgeBase RPC + 4 个 Document 读/历史 RPC + 4 个 Document
查询/面包屑/历史写入 RPC + 5 个 Document 写/删除 RPC。以下基线能力未实现或存在明确差异，
**未用假实现伪装，也不声称与基线安全等价**：

1. **Document `source` 的 S3 / 对象存储签名（LOBE-791 已补齐）**：`GetDocument` 按基线
   `getDocumentById` 守卫（`source` 非空、`source_type='file'` 或有 `file_id`、非绝对
   `http(s)` URL）通过注入的 `core.FileURLAccessor` 解析 `source`：非 development 返回
   `/f/{file_id || document_id}` 代理 URL；development 返回公共域名或 SigV4 预签名 URL
   （`X-Amz-Expires` 取 `S3_PREVIEW_URL_EXPIRE_IN`，默认 7200s）。对象存储禁用、缺凭据或缺配置
   在需要签名时返回 `FailedPrecondition`，不静默回退原文；`QueryDocuments` / 历史读取仍返回
   数据库 `source` 原文（基线仅 `getDocumentById` 内联签名）。现有 proto 的 `Document.source`
   与 `FileService.GetFileAccessURL` 已承载该输出，未新增 RPC/字段。
2. **受限知识库内容守卫（LOBE-753 已补齐，剩余无挂载豁免）**：`GetDocument` / 历史四 RPC /
   `SaveDocumentHistory` / `SnapshotPageVersion` 已先调用 `wiring.KnowledgeBaseAccess.
   AssertContentsNotInRestrictedKnowledgeBase`，`QueryDocuments` 通过
   `RestrictedKnowledgeBaseIDs → ExcludeKnowledgeBaseIDs` 在查询内剔除受限库及其文件关联文档；
   命中返回 `PermissionDenied "Only knowledge base managers can view this document"` 且不泄露
   内容/不写历史。仍存在的差异：`wiring.KnowledgeBaseAccess` 没有基线
   `UsableKnowledgeBaseResolver` / `getKnowledgeBaseIdsMountedByBrowsers` 的 agent 挂载豁免，
   直接文档/历史 RPC 也本不应应用该豁免（只用于 agent 工具读取），后续 agent 接线层需自行扩展
   带 resolver 的端口。
3. **Document 读/历史 RPC 的 workspace 成员 / 资源权限（LOBE-753 已补齐，仍无 edge scoped
   permission 中间件）**：`wiring.DocumentViewAccessResolver` 复刻 `getDocumentForViewer` 的
   view 判定（无作用域读取 `documents` 元数据 → workspace 归属 → active 成员 + RBAC
   `document:read:*` + visibility + view 级 general gate）。`GetDocument`、历史读与
   `SaveDocumentHistory` 对同 workspace 的他人 private/非成员/无读取能力返回
   `PermissionDenied "You do not have permission to view this document"`；跨 workspace、缺失、
   软删保持 `NotFound`/空列表；`QueryDocuments` 与 `GetFolderBreadcrumb` 拒绝非成员并返回
   `PermissionDenied "You do not have permission to view this resource"`；personal 作用域仍只靠
   store scope，`SnapshotPageVersion` 继续由 `PageAccessResolver` 做 edit 判定。剩余差异：
   `SaveDocumentHistory` 只做 view 权限检查，handler 未单独调用基线 `withScopedPermission
   ('document:update')`（OSS 基线 no-op；edge API key scope 中间件由 `internal/edge/middleware` 统一执行）；`DocumentViewAccessResolver` 的 general access
   使用基线 `effectiveAccessLevel='view'` 快捷路径（不读取 `resource_permissions` 行，但
   private 与 RBAC/成员仍由 evaluator 拒绝）。
4. **其余 Document 基线能力（LOBE-816 已补齐，见 §20）**：`parseDocument`、`parseFileContent`、
   文档锁（acquire/get/release）、`setDocumentVisibility`、`publishDocumentToWorkspace`、
   `transferDocument` 已通过 `KnowledgeService` 新增 RPC 暴露；文档分享
   （DocumentShareService）已由 §11 LOBE-769 交付；`copyDocumentToWorkspace` 与
   file publish/setVisibility 未在本次范围（见 §20 映射）。Domain 写入自身的差异见第 16–22 条。
5. **KnowledgeBase 高级 procedures（LOBE-770 已补齐，见 §12）**：
   `setKnowledgeBaseVisibility`、`publishKnowledgeBaseToWorkspace`、
   `transferKnowledgeBase`、`copyKnowledgeBaseToWorkspace`、`reorderKnowledgeItems`、
   `repairKnowledgeTree`、`getKnowledgeTreeHealth`、`getAgentSpaces` 已通过独立
   `KnowledgeBaseOpsService` 暴露，store 能力（`SetVisibility` / `TransferTo` /
   `CopyToWorkspace` / `ReorderItems` / `InspectDocumentTree` /
   `ReRootUnreachableDocuments` / `AgentSpaces`）已实现；剩余差异见 §12.5。
6. **KnowledgeBase 权限与资源可见性（LOBE-770 已补齐，见 §12）**：
   `AssertKnowledgeBaseBrowsable`、`filterRestrictedKnowledgeBases`
   （`RestrictedKnowledgeBaseIDs`）、`getUseLevelKnowledgeBaseIds`、
   `getWorkspaceScopedPermissionMatches`、`withScopedPermission`（RBAC
   `knowledge_base:create/update/delete` 的 `:all`/`:owner`）、
   `assertKnowledgeItemsAccessible` 已在 handler 接入；列表返回
   `member_restricted` / `permission_manageable`。剩余差异见 §12.5。
7. **KnowledgeBase 文件对象存储清理（LOBE-799 已补齐）**：基线 `removeKnowledgeBase` /
   `removeAllKnowledgeBases` 使用 `deleteWithFiles` 并调用 `FileService.deleteFiles`
   删除 exclusive 文件；本层 `DeleteKnowledgeBase` / `DeleteAllKnowledgeBases` 通过
   `store.KnowledgeBaseDeleteOptions.ObjectDeleter`（handler 默认装配 S3 adapter，支持
   `WithKnowledgeBaseObjectStorage` 注入 fake）在 KB 删除事务内删除 exclusive `files` 行
   及 released 对象；共享给其他 KB 或外作用域的文件保留。对象删除失败返回
   `Unavailable`/`FailedPrecondition` 并回滚 KB/文件/global 行，可重试。
8. **DeleteAll 与基线的剩余差异（LOBE-799 已补齐文件对象清理）**：
   `DeleteAllKnowledgeBases` 先 `store.Query`（与基线 `query()` 一致，套
   `isUserKnowledgeBase()` 排除 `agent` / `project` 专用库）并按 LOBE-770 的
   `RestrictedKnowledgeBaseIDs` 跳过受限库，再顺序逐个 `store.Delete`（每次事务内级联
   exclusive files + 对象）；共享文件在后一个 KB 删除时重新评估为 exclusive 并清理。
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
14. **其它 knowledge 能力**：RAG/chunk、文件解析、附件解析等已由后续任务交付（见其它服务章节）；knowledge 域 10/10 服务（含 FileService/UploadService）已由 `internal/edge/assembly/runtime.go` 挂载；`KnowledgeService` 其余占位 RPC 尚未定义。
15. **集成测试口径**：当前 `KnowledgeBaseHandler` 直接接收 `*sql.DB` 并按请求构造
    `KnowledgeBaseStore` / `DocumentStore` / `DocumentHistoryStore`，已由 `internal/edge/assembly/runtime.go` 挂载并接入 edge authn 中间件；测试通过 httptest 注入 `kernel.ActorContext` 驱动连接器到真实 PostgreSQL。
16. **Mention 通知需注入 notifier**：`RoomWriter` 已计算 accepted-view mention diff，
    `added_mention_user_ids` 返回本次新增 member id（pending add diff 忽略、去重、已存在
    的不重复）；`notifyMentionBestEffort` 在注入 `DocumentWriteContext.MentionNotifier`、
    端口齐全、workspace scope 且 `savedAt` 存在时执行 actor 排除/去重、workspace 权限
    复核、`DocumentContentAccess` 复核并按 `AfterResponse` 投递。默认 `MentionNotifier`
    仍为 nil（基线 OSS business slot 亦为 no-op）；handler 可通过
    `api.WithKnowledgeBaseWriteOptions(wiring.WithMentionNotifier(...))` 注入。
17. **协同 room 投影仍缺口（LOBE-815 已补齐其余写侧闭环）**：`wiring.RoomWriter` 现通过
    `UpdateDocumentAtomic` 在单事务内完成 `FOR UPDATE` + `expectedUpdatedAt` 并发校验
    （消除 TOCTOU，冲突 `CodeAborted`）、协作文档 edit-lock 守卫（`lock_owner_id`，Redis
    默认 fail-open，冲突 `CodeAborted "Document is being edited by another user"`）、
    `document_history` 追加与 10 分钟 autosave 合并（`break_autosave_window`、`save_source`
    缺省 `autosave`、`history` attribution、按 source trim；history 失败整笔回滚）、
    accepted-view mention diff、backing `files` 行 name/parentId 同步、document/file FTS
    outbox，以及 `operation_id` Work 版本登记与 `doc.updated` resource-event hook
    （best-effort）。`restore_from_history_id` 仍仅为基线入参兼容透传（不反查历史；恢复
    body 由 `content`/`editor_data` 提供并以 `save_source=restore` 记录，写额度仍按
    `writeSource=user` 校验）。**仍未实现**：live collab room 投影/条件写/重试
    （`origin="room-projection"` 仅跳过 edit lock，仍直写行）、文档锁
    acquire/get/release RPC 与 `lock.changed` 事件、`dropPageRooms`、真实 WebSocket/Redis
    Streams resource-event 传输（默认 no-op publisher）、默认 `MentionNotifier`。
18. **Markdown → Lexical 快照为简化实现**：`wiring.MarkdownSnapshotBuilder` 是确定性
    行级转换（标题、段落、围栏代码、引用、有序/无序列表），输出 Lexical 形状
    `editorData`；不复刻基线 Node headless editor 的完整 CommonMark 解析、行内样式、
    节点 id 与往返 markdown 导出。需要完全等价时可通过
    `wiring.WithSnapshotBuilder` 注入真实 builder。
19. **写额度默认不限额**：创建路径在 `app.CreateDocumentFromInput` 写前调用
    `core.AssertDocumentWriteWithinLimit`；更新路径已并入 `wiring.RoomWriter` 的事务内
    prepare，在锁定行上按当前/新内容与 editorData 的 UTF-16 计数检查（旧
    `charLimitRoomWriter` 已移除）。默认 `CharLimitChecker` 为
    `UnlimitedDocumentCharLimitChecker`（基线 OSS 默认），生产需通过
    `wiring.WithCharLimitChecker` 注入 plan 限额。
20. **Document 删除级联（LOBE-799 已补齐 files/对象，page room 仍缺口）**：基线
    `DocumentService.deleteDocument` 会为文件夹内 `files.parent_id` 与文档
    `file_id` 删除 `files` 行并调用存储 `deleteFile`，并在 workspace 调用
    `dropPageRooms`。本层 `DeleteDocument` / `DeleteDocuments` → `DocumentStore.DeleteSubtree`
    已级联删除可见 live ordinary `files` 行（chunks/镜像文档/async task/`global_files`）并在
    注入对象存储时删除 released 对象；`WithKnowledgeBaseObjectStorage` 可注入 fake 或 S3
    adapter，对象删除失败映射 `Unavailable`/`FailedPrecondition` 且整笔事务回滚可重试。
    `restrictToCreator` 与软删/回收站 purge 由 store `DocumentDeleteOptions` / `PurgeSubtree`
    提供（API 保持基线 live-only 删除）；协同 room `dropPageRooms` 仍不在本层范围。文件夹
    级联只覆盖调用者 ownership/visibility 作用域内、未软删且沿 `custom/folder` 链可达的
    后代（非 folder 子节点只删除自身，其子节点及他人 private 子节点保留并由 FK 置空
    `parent_id`），且权限清理只针对请求的根 id（不级联子节点），与基线路由调用
    `removeAll` 的范围一致。
21. **批量无事务 / 部分失败语义**：与基线一致，`CreateDocuments` 与
    `DeleteDocuments` 均无跨条事务。`CreateDocuments` 先完成全部只读预检，因此预检失败
    （非法 editorData、父守卫、KB 可浏览性、写额度等）零写入；进入逐条写入后若某条失败
    （例如 personal 下引用不存在的 KB），之前的行保留且不回滚、也不会回填后续权限。
    `DeleteDocuments` 先完成全部可见性与受限 KB 预检，失败零删除；删除阶段中途失败可能
    留下部分已删行。
22. **契约编码与返回差异**：proto3 无法表达显式 `null`，因此 `UpdateDocument.parent_id`
    约定「未设置 = 不改，present 空串 = detach，非空 = 移动」（基线是 `parentId: null`
    detach）；`CreateDocument.title` 无法区分缺失与空串，不强制字段存在；`operation_id`
    已接入 best-effort Work 版本登记（仅 owned/running `agent_operations`）；基线
    `UpdateDocumentParams` 的 `history` /
    `writeSource` / `origin` 未出现在 tRPC zod 入参中，本契约同样不暴露，handler 固定
    `writeSource=user`；`DeleteDocument` 的基线返回是 Drizzle 执行结果（`deleteDocuments`
    返回 `undefined`），本层统一返回实际删除的 `documents` 行数（含可见文件夹子树）；
    `UpdateDocumentResponse.saved_at` 与基线一致：仅 `history_appended=true` 时设置，
    无 history 时 unset；历史 id 仅在 app 结果 `HistoryID` 内部提供，不进入 RPC；创建响应通过额外
    `FindByIDFull` 回读返回完整 `Document`，比基线多一次 scoped SELECT。

23. **`QueryDocuments` 已应用 workspace 受限知识库排除（LOBE-753）**：workspace 下先校验 active
    成员，再调用 `RestrictedKnowledgeBaseIDs` 传入 `ExcludeKnowledgeBaseIDs`，使 listing 与 total
    都在查询内剔除受限（member No-access）知识库及 `knowledge_base_files` 关联文件文档；personal
    作用域不查该列表。剩余：`QueryDocuments` 只做成员校验，未逐文档做资源 permission 过滤
    （基线 query 也只依赖 scope + 中间件）。
24. **`SaveDocumentHistory` 仍未接协同 edit-lock 守卫（LOBE-753 已接权限守卫；LOBE-815 的
    edit-lock 守卫仅接在 `UpdateDocument` 写路径）**：受限 KB 守卫与
    workspace view 权限已在解析 JSON/写库前执行；但基线对 collaborative workspace document
    （workspace 且 visibility != private）先 `editLockService.canWrite`，其他成员持锁时返回
    `CONFLICT "Document is being edited by another user"`，本层没有 edit lock，`lock_owner_id` 仅
    接收忽略；handler 未单独调用 `withScopedPermission('document:update')`（OSS 基线 no-op；edge API key scope 中间件已挂载）。autosave 同 10 分钟桶合并、
    按 source trim、文档 scope 校验仍由 store 实现。
25. **`SnapshotPageVersion` 恒返回 recorded=false，受限 KB 守卫已接（LOBE-753）**：native 尚无 live
    collaboration room / `snapshotPageThroughRoom` 子系统；通过受限 KB 守卫、scoped 可见性与 edit
    授权校验后返回 `{recorded:false}`，不写 history 行（基线无 live room 时同样返回 false）。
    缺失/不可见文档仍先 scoped `FindByIDFull` 返回 `NotFound "document not found"`，基线
    `resolvePageAccess` 返回 `none` 后抛 `FORBIDDEN "No permission to edit this page"`，属错误码
    差异。workspace edit 权限仍通过 `wiring.PageAccessResolver` 使用 identity evaluator +
    `resource_permissions` 判定（personal owner / workspace owner·member·viewer / general access /
    collaborator grant）；未单独调用 edge 的 `withScopedPermission('document:update')`（OSS 基线 no-op；API key scope 中间件已由 `internal/edge/middleware` 统一执行）。
26. **`GetFolderBreadcrumb` 空链返回 NotFound（基线返回空数组）**：基线
    `findBySlug ?? findById` 未命中返回 `[]`；store `DocumentStore.FolderBreadcrumb` 保持基线
    语义返回非 nil 空 slice，handler 按本任务统一错误语义把空链映射为
    `NotFound "document not found"`。链遍历保持 store 的 512 节点上限与环终止保护（见
    `../store/README.md`）。
27. **`QueryDocuments` / `SaveDocumentHistory` 契约编码差异**：`QueryDocuments` 只暴露基线
    tRPC zod 入参字段（不含 `DocumentModel.query` 内部的 `keyword` / `parentId` / `offset` /
    `excludeKnowledgeBaseIds`），proto 无法表达 zod 的非整数 number（`current` / `page_size` 为
    int32）；响应 `total` 使用 int64。`SaveDocumentHistory` 的 `editor_data` 沿用基线输入形态
    的序列化 JSON 字符串（UTF-16 上限校验），diff 节点归一由
    `core.NormalizeEditorDataDiffNodes` 实现；`lock_owner_id` 仅接收不生效。

## 7. L3 User Memory：`UserMemoryService` ConnectRPC（粗粒度）

本节记录 LOBE-734：独立的 `proto/lobehub/v1/knowledge/user_memory.proto`（不改
`knowledge.proto`）与 `UserMemoryHandler`。基线为
`/home/hardy/Workspace/LobeHub/lobehub`，实现基线提交
`a3f7da6488d6f4853836bf25dbd6989232e1709d`（mainline `a3f7da6488d`，含
LOBE-727/728/729 三个 merge）。

### 7.1 文件

| 文件 | 职责 |
| --- | --- |
| `proto/lobehub/v1/knowledge/user_memory.proto` | 37 个 unary RPC 的 `UserMemoryService` 契约；复用 `lobehub.v1.knowledge` package，消息统一 `UserMemory*` / `MemoryExtraction*` 前缀避免与 `knowledge.proto` 冲突 |
| `gen/go/lobehub/v1/knowledge/user_memory*.go`、`knowledgev1connect/user_memory.connect.go` | Go protobuf / gRPC / Connect 生成物 |
| `gen/rust/lobehub/v1/knowledge/lobehub.v1.knowledge*.rs` | prost + tonic 生成物（同 package 合并进现有文件） |
| `gen/ts/lobehub/v1/knowledge/user_memory_*.ts` | protobuf-es / connect-es 生成物 |
| `api/user_memory_handler.go` | `UserMemoryHandler` 构造、`Handler`/`Mount`、actor 提取、主表 CRUD/查询、`DeleteAll`、提取任务与 workflow 边界 |
| `api/user_memory_child_handler.go` | 身份/上下文/活动/偏好/体验创建、列表、详情、更新、删除与 context story RPC |
| `api/user_memory_persona_handler.go` | persona 读取、版本列表、恢复、删除 |
| `api/user_memory_mapping.go` | proto ↔ store / app 映射、enum 校验、Struct/Timestamp 编解码、关联对象/位置映射 |
| `app/user_memory_service.go` | `UserMemoryRepository` 端口、参数校验、分页/排序/状态校验、persona personal scope、提取任务超时与 `Unimplemented` workflow |
| `store/user_memory_*.go` | 真实 PostgreSQL store（见 `../store/README.md` 第 9 节） |
| `api/user_memory_*_test.go` | 真实 PG 17 ConnectRPC 集成测试 + actor/参数校验测试 |

### 7.2 RPC ↔ 基线映射

| Proto RPC | 基线位置 | 本层路径 | 说明 |
| --- | --- | --- | --- |
| `CreateMemory` / `GetMemory` / `QueryMemories` / `UpdateMemory` / `DeleteMemory` | `apps/server/src/routers/lambda/userMemories/query.ts:115`；`packages/database/src/models/userMemory/model/{create,detail,queryMemories,remove}.ts` | `handler → app → store` | 粗粒度主表 CRUD/分页/过滤/状态；`QueryMemories` 按 layer join 直接子表，默认 layer=`context`，与基线 `queryMemories` 一致 |
| `TrashMemory` / `RestoreMemory` | `packages/database/src/utils/softDelete.ts` + `user_memories` soft-delete 列 | `handler → app → store` | 原子维护 `is_deleted` 与 `deleted_at`；只允许恢复已软删行 |
| `CreateIdentity` | `apps/server/src/routers/lambda/userMemory.ts:100` → `model/identities.ts:50` | `handler → app → store.CreateIdentityMemory` | 单事务写父 memory + identity；关系/类型按基线白名单归一，非法值落 NULL |
| `CreateContextMemory` / `CreateActivityMemory` / `CreatePreferenceMemory` / `CreateExperienceMemory` | `userMemories/toolWrite.ts:60,120,252`；`model/create.ts:39,85,131` | `handler → app → store` | 基线 context/activity/preference 的事务创建路径；experience 为兼容旧表的粗粒度补充 |
| `GetMemoryDetail` | `userMemories/query.ts:22` → `model/detail.ts:20` | `handler → app → store` | 返回父 memory + 对应 child + 可选 `metadata.sourceId` 解析出的 topic source；缺失/越权返回 `NotFound` |
| `GetActivities` / `GetContexts` / `GetPreferences` / `GetIdentities` / `GetExperiences` | `userMemory.ts:167,171,187,260`；`model/search.ts`、`model/identities.ts:274` | `handler → app → store.List*` | 保持基线默认：前三个默认 5 行，identities 默认全量；可选 `limit` 最大 100 |
| `UpdateActivity` / `UpdateContext` / `UpdateIdentity` / `UpdatePreference` | `userMemory.ts:396,411,426,447` | `handler → app → store` | 更新可见 child；missing 返回 `success=false`；identity 关系/类型继续按基线归一 |
| `UpdateExperience` / `DeleteExperience` / `GetExperiences` | `user_memories_experiences`（基线已标 deprecated、无 router） | `handler → app → store` | 仅用于兼容历史表与“核心子表 CRUD”验收 |
| `DeleteActivity` / `DeleteContext` / `DeleteIdentity` / `DeletePreference` | `userMemory.ts:117,148,154,161` | `handler → app → store` | 事务删除 child 关联父 memory（及 FK cascade）；context 删除 union(`user_memory_id`, `user_memory_ids`) |
| `DeleteAll` | `userMemory.ts:133` → `model/remove.ts:70` + persona delete + topic reset | `handler → app → store.DeleteAllMemories` | 删除用户全部 `user_memories`（cascade children）、persona，并把 topics 的 `userMemoryExtractStatus` 重置为 `pending`、run state 清空 |
| `GetContextStories` / `GetContextStory` | `userMemory.ts:176,181` → `model/contextStory.ts:40` | `handler → app → store` | 只读 consolidated context（`synthesized_at`/`last_evidence_at` 非空）+ dossier/evidence；personal/workspace/agent scope 过滤 dossier 的 `workspace_id`/`agent_id` |
| `GetPersona` / `ListPersonaVersions` / `RestorePersonaVersion` / `DeletePersona` | `userMemory.ts:245,256,376,128` → `model/persona.ts` | `handler → app → store` | Restore 在用户锁下以快照生成新版本与 history；snapshot 缺失返回 `FailedPrecondition`，版本缺失返回 `NotFound`；workspace actor 对列表/恢复/删除返回 `PermissionDenied` |
| `GetMemoryExtractionTask` | `userMemory.ts:191` | `handler → app → store async_tasks` | 校验 UUID（传 task_id 时）；按基线 5 分钟/topic 计算预算，超时原子更新为 `error` 并返回 `TaskTimeout`；只读当前任务，不启动后台任务 |
| `RequestMemoryFromChatTopic` | `userMemory.ts:264` | `handler → app` | 仅校验 `fromDate <= toDate`；后台 workflow/River 不在本任务范围，返回 `Unimplemented` |

### 7.3 协议与错误语义

- actor/workspace/agent 只取自 `kernel.ActorContext`；请求消息不接收 caller user/workspace/agent id。Store 按请求构造：`user_id` 始终是 caller；`workspace_id`/`agent_id` 只在确实拥有这些列的表（dossiers/entities）上生效。
- 请求校验失败统一 `InvalidArgument`（空 id、非法 layer/state/sort/order、pageSize>100、非法时间戳、非法 UUID、非法参数组合）；缺失/越权/不可见资源为 `NotFound`；persona personal-only 为 `PermissionDenied`；snapshot 缺失为 `FailedPrecondition`；后台 workflow 为 `Unimplemented`。
- Store 写错误经 `mapWriteError` 分类且不把 SQL/绑定值带到响应；handler 的未知错误固定为 `Internal "internal error"`，不泄露驱动/约束/SQL 细节。
- Proto 文件未修改 `knowledge.proto`；生成物同时提交 Go/Rust/TS。`UserMemoryService` 已由 `internal/edge/assembly/runtime.go` 挂载。

### 7.4 已知差异 / 缺口

1. **不做向量/图/LLM 记忆抽取**：`user_memories*` 的 `*_vector*` 列保持 NULL，不写 embedding；`QueryMemories` 的 `q` 用文本子串匹配（`POSITION(lower(...))`）替代基线 ParadeDB BM25/向量混合搜索。`userMemories` 的 search/reEmbed/retrieve/tool search 未在本服务实现。
2. **不接 workflow / River**：`RequestMemoryFromChatTopic` 返回 `Unimplemented`；`GetMemoryExtractionTask` 只读并执行超时状态转移，不创建/触发异步任务。`DeleteAll` 只重置 topics 元数据，不涉及 personality 表。
3. **persona 写入/人格分析**：公开 RPC 只包含基线 `Get/List/Restore/DeletePersona`；写入原语为内部 `store.UpsertPersona`（供 workflow/tests 使用），未暴露写 RPC；personality 分析流水线及 `user_personality_*` 未实现。
4. **scope 与基线表结构**：`user_memories`、直接子表与 persona 表本身没有 `workspace_id`/`agent_id` 列，因此它们严格按 `user_id` 隔离（与基线 `buildUserMemoryWhere` 注释一致）；仅 dossiers/entities 的 scope 字段生效。当前实现没有写入 dossier/entity/edge/operation 的 API。
5. **历史表/图结构**：`user_memories_experiences` 仅作为 deprecated 兼容表提供 CRUD；`context_projects`、`entity_names`、`edges`、`operations` 不在本任务范围；context 子表通过 `user_memory_id`/legacy `user_memory_ids` 关联父记忆。
6. **detail/delete 细节**：`GetMemoryDetail` 在缺失/越权时返回 `NotFound`（基线 tRPC 返回 `null`）；`GetContextStory` 缺失仍返回未设置 `story`（对齐基线 null）。`DeleteMemory` 可硬删已软删的自有行（便于 purge），child delete 仍只匹配可见父记忆。`UpdateMemory` 允许对 `rejected/superseded` 但未软删的行做状态恢复（基线 generic update 被 `memoryWhere` 隐藏）。
7. **identity `labels`**：proto 保留基线输入字段；本层将其写入 identity metadata（基线 router 实际忽略该字段），便于调用方保留结构化标签；`extracted_labels` 继续映射为 tags。
8. **source 解析**：GetMemoryDetail 与 context story evidence 只在 `metadata.sourceId` 指向当前用户未删除 topic 时返回 source；其它 source 类型/外部系统未接。

## 8. ExpertiseService（LOBE-735，独立 `expertise.proto`）

本任务新增 `proto/lobehub/v1/knowledge/expertise.proto`（不改动 `knowledge.proto`）定义
`lobehub.v1.knowledge.ExpertiseService`，共 28 个 unary RPC，生成物覆盖 Go
（`expertise.pb.go` / `expertise_grpc.pb.go` / `knowledgev1connect/expertise.connect.go`）、
Rust（同一 package 的 `lobehub.v1.knowledge.rs` / `.tonic.rs` 新增内容）与 TS
（`expertise_pb.ts` / `expertise_connect.ts`）。`make gen && make gen-check` 零差异。

新增 `expertise_handler.go`、`expertise_mapping.go` 与 `expertise_handler_pg_test.go`；
`errors.go` 的 `mapStoreError` 新增通用 `store.ErrNotFound -> NotFound` 分支（既有
`ErrDocumentNotFound` / `ErrHistoryNotFound` 分支顺序不变）。

### 1. RPC ↔ 基线映射

| Proto RPC | 基线 procedure / 模型 | 本层实现 |
| --- | --- | --- |
| `ListByAgent` | `expertise.listByAgent`（`routers/lambda/expertise.ts:121`）→ `ExpertiseModel.listDomainsForAgent` + `latestSnapshots` / `seriesForDomains` / `reliabilitySeries` / `listLessonsWithRecent` | `app.ExpertiseService.ListByAgent` → `ExpertiseDomainStore.ListDomainsForAgent` + `ExpertiseMetricsStore.LatestSnapshots/SeriesForDomains/ReliabilitySeries` + `ExpertiseLessonStore.ListLessonsWithRecent` |
| `GetDomain` | `expertise.getDomain`（`:188`）→ `findDomain` / `listSnapshots` / `countRuns` / `runHumanFlags` / `lessonStats` / `layerCounts` / `canonAnchorCounts` + router `toMaturity`（`:71-95`） | `GetDomain` + `core.ProjectExpertiseMaturity`（纯逻辑） |
| `ListLessons` | `expertise.listLessons`（`:230`）→ `ExpertiseModel.listLessons` | `ListLessons` + `core.ExpertiseLessonTier` |
| `GetLesson` | `expertise.getLesson`（`:248`）→ `findLesson` + `listLessonHits` | `GetLesson` |
| `ListRules` | `expertise.listRules`（`:262`）→ `listRules` + `countUndistilledRejectionRounds` | `ListRules` + `CountUndistilledRejectionRounds` |
| `RuleSources` | `expertise.ruleSources`（`:271`）→ `listLessonSources` | `RuleSources`（lineage 展开） |
| `RuleRevisions` | `expertise.ruleRevisions`（`:276`）→ `listLessonRevisions` | `RuleRevisions` |
| `CreateRule` / `UpdateRule` | `createRule`（`:358`）/ `updateRule`（`:375`） | `CreateRule` / `UpdateRule`（`core.ApplyExpertiseRuleUpdate`） |
| `ReorderRule` / `MoveRule` / `MergeRules` | `:402` / `:411` / `:418` | `ReorderRule` / `MoveRule` / `MergeRules` |
| `RestoreLesson` / `RetireLesson` | `:425` / `:545` | `RestoreLesson` / `RetireLesson` |
| `TeachLesson` / `ReviseLesson` | `:513` / `:520` | `TeachLesson` / `ReviseLesson` |
| `SetHitDecision` | `:531` | `SetHitDecision`（`Clear=true` 或 decision enum；互斥校验） |
| `CreateRuleGroup` / `UpdateRuleGroup` | `:430` / `:441` | `CreateRuleGroup` / `UpdateRuleGroup` |
| `CreateDomain` / `DeleteDomain` | `:468` / `:473`（`ExpertiseDomainService.create` → `createDomain`） | `CreateDomain`（agent carrier；不跑 LLM draft）/ `DeleteDomain` |
| `CommitDistilledRules` | `commitDistilledRules`（`:314`）→ `ExpertiseRuleRepository.commitDistilled`（无 LLM 的落库半段） | `CommitDistilledRules`（app 校验 + store 单事务） |
| `ListInsights` / `DismissInsight` | `ExpertiseModel.listInsights` / `dismissInsight`（`:600` 为 dismiss） | `ListInsights` / `DismissInsight` |
| `ListBindings` / `CreateBinding` / `UpdateBinding` / `DeleteBinding` | 原生粗粒度扩展（基线无 router，用于覆盖 `expertise_bindings` CRUD） | `ExpertiseDomainStore` binding 方法 |

### 2. Actor、作用域与错误

- 每个 RPC 先 `resolveActor`：缺失/匿名/非法 principal → `Unauthenticated`；请求体不含
  `user_id` / `workspace_id`，作用域只来自 `kernel.ActorContext`。实测 `X-User-Id` /
  `X-Workspace-Id` 伪造头不影响身份（见 `TestExpertiseServicePGConnectLifecycle`）。
- 每请求按 actor 构造 personal（workspace 空白/nil）或 workspace store；跨用户/跨 workspace
  读写一律 `NotFound` 或空列表，不泄露存在性。
- 错误映射：`app` `BadRequest` → `InvalidArgument`、`NotFound` → `NotFound`；
  store `ErrInvalidInput` → `InvalidArgument`、`ErrConflict` → `AlreadyExists`、
  `ErrReferenceViolation` → `NotFound`、`ErrNotFound` → `NotFound`；`ErrNilDB` / 未知错误 →
  固定 `Internal "internal error"`，不转发 SQL/绑定值；`context.Canceled` / `DeadlineExceeded`
  映射为对应 Connect code。
- 请求校验：单资源 id / 必填文本在 handler 前置校验（`InvalidArgument`）；`RuleSources` /
  `RuleRevisions` 负 `limit` 拒绝，0 使用 store 默认（20 / 10）；`SetHitDecision` 要求
  `clear` 与 `decision` 互斥且至少一个（`UNSPECIFIED` 拒绝）。
- JSONB 列（layers / canon_entries / flow / evidence_spec / anchor_candidates / sections /
  generalized_from_ids / backtest / action_target / evidence / layer_counts）映射为
  `google.protobuf.Value`：SQL NULL → unset，其他值按 JSON 往返；可空列用 proto3 `optional`。

### 3. 真实 PG 测试

`expertise_handler_pg_test.go` 复用 `main_test.go` 临时库
`lobe_native_knowledge_api_<pid>_<token>_main` 与全量 Goose 迁移：

- `TestExpertiseServicePGConnectLifecycle`：ConnectRPC client + httptest h2c 驱动真实 handler：
  `CreateDomain` / `GetDomain`、workspace private 隔离与伪造头无效、`CreateRuleGroup` 重复名 /
  `UpdateRuleGroup`、`CreateRule` / `ListLessons` / `GetLesson` / `UpdateRule` / `RuleRevisions` /
  `TeachLesson` / `ReviseLesson`、bindings 4 RPC、seed 真实 runs/hits/snapshots 后
  `ListByAgent` / `GetDomain` 系列与 maturity、`GetLesson` hits、`SetHitDecision` agree/clear/
  跨用户 NotFound、`RuleSources`、`ReorderRule` / `MoveRule` / `MergeRules` / `RestoreLesson`
  （merged-into NotFound）/ `RetireLesson`、`ListRules` backlog、`CommitDistilledRules`、
  insights 列表与 dismiss、`DeleteDomain` 级联与删除后 `ListByAgent`。
- `TestExpertiseHandlerUnauthenticatedValidationAndNilDB`：全部 28 个 RPC 在缺失 actor /
  anonymous 下返回 `Unauthenticated`；nil DB 的固定 `Internal "internal error"`；请求参数、
  枚举、互斥、负 limit 等 `InvalidArgument`；缺失引用 `NotFound`。

### 4. 差异与缺口

- 不实现模型 / 后台流程：`DraftDomain`、`DraftRule`、`DraftRuleGroup`、`DistillRules`、
  `JudgeRuleDirections`、`CountHistory`、`ListHistoryTopics`、`IngestHistory`、
  `expertise-history` / `expertise-rejection` River workflow 均不在本任务；因此 proto
  未定义这些 RPC（`CommitDistilledRules` 仅提供无 LLM 的持久化半段）。
- `expertise_lessons` 的 `reason_kind` / `enforcement` / `direction` / `sections` 等 JSON
  形状在 proto 中以 `Value` + optional string 表达，不逐字段建模为强类型消息。
- `ListByAgent` 的 series 点额外携带 `learned_total` / `compiled_count`（基线该查询仅回传
  activeCount/runIndex）；`had_human_in_loop` 在 L0 series 恒为 false（基线该列表不含该字段）。
- 基线 `listLessonRevisions` 默认 limit=10、`listLessonHits`=20、`listLessonSources`=20，
  本层一致；未接 tRPC 的 workspace `wsCompatProcedure` / RBAC `withScopedPermission` 中间件，
  角色校验仍由 edge authn 注入的 actor + identity 域承担（store 只做 scope）。
- `SetHitDecision` 的 proto 形态为 `decision enum / clear bool`，与基线 `decision: enum|null`
  等价但请求形状不同；`UpdateRule.sections` 里空字符串清空 section（proto3 optional 区分未提供）。
- `Store` 层 `GetDomain` 的 layer/canon counts 与 `ListByAgent` 依赖 DB 实时查询；未接缓存。

## 9. FileService（LOBE-754，独立 `file.proto`）

本任务新增 `proto/lobehub/v1/knowledge/file.proto`（`package lobehub.v1.knowledge`，不改动
`knowledge.proto`）定义 `FileService` 7 个 unary RPC，生成物覆盖 Go
（`file.pb.go` / `file_grpc.pb.go` / `knowledgev1connect/file.connect.go`）、
TS（`file_pb.ts` / `file_connect.ts`）与 Rust（同 package 的
`lobehub.v1.knowledge.rs` / `.tonic.rs` 新增内容）。`make gen-check` 零差异。

文件：

| 文件 | 职责 |
| --- | --- |
| `../store/file_hard_delete.go` | `FileWriteStore.HardDeleteFile` / `HardDeleteFiles`：基线物理删除与级联、`knowledge_base_files` FK 级联、`global_files` 引用回收、`Released` 结果 |
| `../wiring/file_url_accessor.go` | `S3FileURLAccessor` 实现 `core.FileURLAccessor`；env / KeyVaults 凭据、`/f/{id}` key 解析、公共域名 / SigV4 预签名、错误脱敏 |
| `internal/platform/storage/{presign.go,storage.go}` | 可注入 `Clock` / `HTTPClient` 的 S3 客户端与确定性 SigV4 Query presigner；固定向量测试 |
| `file_handler.go` | `FileServiceHandler` 实现 `knowledgev1connect.FileServiceHandler`、`NewFileServiceHandler(db, opts...)`、`Mount`、actor 解析、按请求构造 `FileStore` / `FileWriteStore`、URL accessor 注入 |
| `file_mapping.go` | `store.FileRecord` ↔ `File`、`FileVisibility`、`FileDeleteMode`、`ReleasedFileObject` 映射 |
| `file_service_handler_test.go` | 无 DB 校验：全部 7 RPC actor 缺失 / 匿名 → `Unauthenticated`；缺参 / 负 size / 零 limit / 非法 mode → `InvalidArgument`；空批量返回 0 |
| `file_service_pg_test.go` | 真实 PG 17 临时库 + ConnectRPC client：完整 CRUD / 过滤排序分页 / KB link / 约束 / scope 隔离 / 软删与硬删 / 访问 URL（代理、签名成功、无凭据、禁用、internal URL） |

### 9.1 RPC ↔ 基线映射

| Proto RPC | 基线路由器 / 模型（冻结基线 `5270b46b30a`） | 本层实现 |
| --- | --- | --- |
| `CreateFile` | `file/upload.ts:96-370` `createFile` → `FileModel.create` + `knowledgeBaseFiles` insert | `FileWriteStore.CreateFile`；`knowledge_base_id` 非空同事务写 `knowledge_base_files`；不支持 multipart，只接受已存对象 key/URL |
| `GetFile` | `file/queries.ts:16-49` `findById` → `FileModel.findById` | `FileStore.FindByID`；缺失 / 软删 / 跨 scope / `agentShare` → `NotFound`；访问 URL 由独立 RPC 获取（与基线把 signed url 内联返回不同，见差异） |
| `ListFiles` | `file/queries.ts:99-130` `getFiles` → `FileModel.query` + `QueryFileListSchema` 默认 limit 50 / max 100 | `FileWriteStore.QueryFiles`；默认 limit 50、最大 100、offset 默认 0；`parent_id` 未设置 / 空串 root / 非空子节点；其余过滤 / 分类 / 排序 / 分页一致 |
| `UpdateFile` | `file/update.ts:16-70` `updateFile` → `FileModel.update` + `DocumentModel.syncFromFile` | `FileWriteStore.UpdateFile`；空串可空字段清为 SQL NULL，空 patch 也推进 `updated_at`；`name` / `parent_id` 同事务同步 mirror document（`syncDocumentsFromFileTx`，agent import copy 排除，写 FTS outbox）；handler 增加 `file:update` scoped 权限、受限 KB 文件/父文档守卫、parent slug/id 解析与 `DOCUMENT_PARENT_SELF`/`DOCUMENT_PARENT_CYCLE` 校验（LOBE-816） |
| `DeleteFile` | `file/remove.ts:57-78` `removeFile` → `FileModel.delete`（默认硬删；本 API 可显式 `SOFT`） | `FileWriteStore.HardDeleteFile`（默认）或 `DeleteFile`（软删）；`Deleted` / `GlobalFilesDeleted` / `ReleasedObjects`；对象存储已配置时通过 `wiring.FileObjectDeleter` 在硬删事务提交前删除 released 对象（失败回滚并返回 `Unavailable` / `FailedPrecondition`，可重试）；未配置/禁用时仅 DB 删除并返回 `ReleasedObjects` |
| `DeleteFiles` | `file/remove.ts:120-145` `removeFiles` → `findByIds` 预检 + `FileModel.deleteMany` | 先去重并校验空 id；`FindByIDs` 预检要求全部可见（否则 `NotFound`）；`HardDeleteFiles`（默认，支持 `restrict_to_creator` / `remove_global_file`，同事务边界删除 released 对象）或 `DeleteFiles` 软删 |
| `GetFileAccessURL` | `services/file/index.ts:216-223` `getFileAccessUrl` + `S3StaticFileImpl.getFullFileUrl`（`:189-220`） | `FileStore.FindByID` → 注入的 `core.FileURLAccessor`；非 development 且 file id 存在返回 `/f/{id}` 代理 URL；development 或直接 `GetFullFileURL` 走公共域名 / SigV4 预签名（过期时间由 `S3_PREVIEW_URL_EXPIRE_IN` 控制） |

### 9.2 请求 / 响应与错误约定

- 身份只来自 `kernel.ActorContext`；请求无 `user_id` / `workspace_id`。缺失 / 匿名 / 非法
  principal → `Unauthenticated`。personal `workspace_id` 为空，workspace 按 actor workspace 构造
  per-request store。
- `CreateFile` 要求非空 `file_type` / `name` / `url`，拒绝负 `size`；`id` 为空生成 `file_<12>`；
  `visibility` 缺省 `public`；`metadata` 未设置写 SQL NULL，空 `Struct` 写 `{}`；`file_hash` /
  `knowledge_base_id` 等引用错误经 `WriteErrorReference` → `NotFound`（KB link 写入失败整体回滚）。
- `File` 映射 `files` 20 列；可空字符串以 proto3 `optional` 表示（空串 / NULL 未设置），
  `metadata` 为 `Struct`（仅非 nil map 设置），`visibility` 为枚举，`is_deleted` / `deleted_at` 保留。
- `UpdateFile` 的 `UpdateFileValue` 未设置字段不修改；`file_hash` / `source` / `parent_id` /
  `client_id` / `chunk_task_id` / `embedding_task_id` 显式空串清为 NULL；`metadata` 无法显式清空
  （proto `Struct` 无 null，需后续协议扩展）；`value` 必填但允许空 patch 刷新 `updated_at`。
- `DeleteFile` / `DeleteFiles` 的 `mode` 未指定默认 `HARD`；`SOFT` 写 `is_deleted=true` +
  `deleted_at=Clock` 并保留 KB link；`HARD` 在事务内物理删除并级联，`remove_global_file` 未指定
  默认 true。传入对象存储时，`Released` 行的对象在事务提交前删除（失败整体回滚，不留下坏元数据），
  成功响应仍返回 `released_objects` 以保留基线响应形状；对象存储禁用/未配置时仅删除 DB 行并返回
  `released_objects` 供调用方清理。`DeleteFiles` 空列表返回 `deleted=0`，任一空 id
  → `InvalidArgument`，任一不可见 / 缺失 id → `NotFound` 且不删除任何行。
- 错误码：store `ErrInvalidInput` → `InvalidArgument`，`ErrConflict` → `AlreadyExists`，
  `ErrReferenceViolation` / `ErrFileNotFound` / `ErrNotFound` → `NotFound`，`ErrNilDB` / 未知 →
  `Internal "internal error"`；URL 适配器 `ErrObjectStorageDisabled` /
  `ErrObjectStorageCredentialsMissing` → `FailedPrecondition`，`ErrFileStorageKeyNotFound` →
  `NotFound`；硬删对象清理失败经 `store.ObjectCleanupError` 映射为 `Unavailable`
  （禁用/缺凭据为 `FailedPrecondition`）；所有错误不转发 SQL / 绑定值 / 凭据 / 存储内部错误。
- 真实 PG 测试覆盖：创建 / 读取 / 全字段映射 / 元数据与 NULL、列表分类 / keyword / fileType /
  visibility / parent / 排序 / limit / offset / invalid pagination、更新 + 时钟推进、软删隐藏但
  保留行与 KB link、恢复后硬删级联 KB link / global file、批量预检与硬删、重复 id / client_id 唯一、
  缺失 hash / KB 引用与回滚、workspace public/private / 跨 workspace / personal 隔离、
  `RestrictToCreator`、签名 URL / 代理 URL / SQL `/f/{id}` key 解析 / 无凭据 / 禁用 / internal URL。

### 9.3 已知差异与缺口

1. **`CreateFile` 不含 multipart / `file_uploads` 会话**：`CreateFile` 只落元数据，要求调用方先提供对象
   key；`file_uploads` 状态机、预签名与 multipart 控制面由 LOBE-762 §10 的独立
   `UploadService` 交付，病毒扫描仍不在范围。
2. **对象删除边界（LOBE-791）**：`DeleteFile` / `DeleteFiles` 硬删通过注入的 `ObjectStorage`
   在事务提交前删除 `Released` 行对应对象；失败回滚并返回 `Unavailable` / `FailedPrecondition`，
   可重试；对象存储禁用/未配置时退化为仅 DB 删除并返回 `released_objects`。S3 删除成功但 DB commit
   失败时，重试会按幂等删除（缺失对象视为成功）并完成落库。`FileWriteStore.CreateFile` 仍不实现
   `global_files` 去重（`insertToGlobalFiles`）。
3. **权限 B 部分补齐（LOBE-816）**：`UpdateFile` 已接 restricted knowledge-base 文件/父文档守卫、
   `file:update` scoped 权限、parent slug/id 解析、自引用/环校验与 mirror document 同事务同步；
   `CreateFile` / `DeleteFile(s)` 的 scoped 权限与受限 KB 守卫仍由后续权限任务补齐（基础 scope、
   personal / workspace visibility 与 ordinary `agentShare` provenance 已实现）。
4. **与基线 router 的响应形状**：基线 `findById` / `getFiles` 内联返回 `url`（签名/代理）；
   本服务让 `File.url` 保留存储 key/URL，并新增独立 `GetFileAccessURL` RPC；`source` 原样存储
   不做 `toFileSource` 丢弃未知值；`UpdateFile` 返回完整 `File` 而非 `{success:true}`。
5. **`DeleteFile` 默认物理删除、`SOFT` 为显式扩展**：基线只走硬删；软删由 L3-30 契约保留并
   通过 `FileDeleteMode` 暴露。已软删行不会出现在 get/list/delete 可见集合（回收站 restore /
   purge 仍未实现）。
6. **装配状态**：`cmd/lobe-core` / edge 已通过 `internal/edge/assembly/runtime.go` 挂载 `FileService`（LOBE-763 装配完成，UploadService 亦已挂载）；`make gen-check` 验证生成物一致。

## 10. UploadService（LOBE-762，独立 `upload.proto`）

新增 `proto/lobehub/v1/knowledge/upload.proto`（`package lobehub.v1.knowledge`，不改
`file.proto` 的 FileService RPC），定义 6 个 unary RPC 并复用 `File` / `FileVisibility`：
`InitiateUpload`、`GetUpload`、`UpdateUploadPart`、`CompleteUpload`、`AbortUpload`、
`ListUploads`。生成物覆盖 Go（`upload.pb.go` / `upload_grpc.pb.go` /
`knowledgev1connect/upload.connect.go`）、TS（`upload_pb.ts` / `upload_connect.ts`）与 Rust
（`lobehub.v1.knowledge*.rs` 新增）。`make gen-check` 为零差异。

文件：

| 文件 | 职责 |
| --- | --- |
| `../store/file_upload_store.go` | `FileUploadStore`：`file_uploads` 状态机、scope、幂等/冲突/过期与 Complete 原子 File 元数据 |
| `../wiring/object_storage.go` | `ObjectStorage` 可注入端口与 `S3ObjectStorage` 默认适配（env / KeyVaults 凭据、平台 S3 + SigV4 presigner） |
| `../wiring/object_storage_memory.go` | `InMemoryObjectStorage` fake（测试用，无网络 I/O） |
| `../wiring/upload_object_store.go` | 对象写入/删除 helper、`FileObjectDeleter`（`store.FileObjectDeleter` 适配，含 URL→key 解析）、`SweepExpiredUploads`（过期上传清理） |
| `../wiring/upload_cleanup_runner.go` | LOBE-799 过期上传清理 worker/tick：`UploadCleanupRunner`（`Tick`/`RunOnce`、注入时钟、跨 scope 发现、失败回调/日志） |
| `upload_handler.go` | `UploadServiceHandler` 实现 `knowledgev1connect.UploadServiceHandler`、`NewUploadServiceHandler(db, opts...)`、`Handler`/`Mount`、actor 解析、按请求 store 工厂、对象存储/URL accessor 注入 |
| `upload_mapping.go` | `UploadStatus` / `Upload` / `UploadedPart` 映射、预签名 header 映射 |
| `upload_handler_test.go` | 无 DB 校验：6 个 RPC actor 缺失 / 匿名 → `Unauthenticated`；缺参 / 负 size / 非法 multipart / limit / offset / status → `InvalidArgument`；nil DB → 通用 `Internal` |
| `upload_service_pg_test.go` | 真实 PG 17 + ConnectRPC：single/multipart 生命周期、FileService 衔接、幂等 Complete、缺片/预完成 fallback、Abort 清理、冲突/过期/回滚/作用域隔离/清理失败重试 |
| `storage_closure_pg_test.go` | 真实 PG 17 + fake object store：`CompleteUpload` 服务端 content 写入/重放/失败重试/大小与 multipart 校验/空内容/无存储；硬删单条与批量对象清理/失败回滚重试/部分失败重试/`RemoveGlobalFile=false`/internal URL/禁用存储；`GetDocument` source 代理、SigV4 签名与过期参数、禁用/缺凭据/缺配置/无 accessor |

### 10.1 RPC 与对象存储约定

- `InitiateUpload`：按 `pathname` / `size` 预留；`multipart=true` 时计算
  `max(32 MiB, ceil(size/10000))` 或使用显式 `part_size`，创建 S3 multipart 并绑定
  `multipart_upload_id`；single 时返回 pre-signed PUT URL + headers。已有 active 同 scope/size/partSize
  幂等续期；对象已存在或 pathname 被其他 scope/状态占用返回 `Aborted`；过期返回 `FailedPrecondition`。
- `UpdateUploadPart`：校验 active/未过期、multipart id 与 part 序号，返回该 part 的 pre-signed PUT
  URL、`content_length`（最后一片按余数）、`part_size` / `part_count`；不改变 schema 中已存的
  `multipart_upload_id` / `multipart_part_size`，逐片 ETag/Size 由对象存储持有。
- `CompleteUpload`：single 走 `HeadObject` 校验大小；multipart 先 `ListParts` 校验连续 part 数量、
  序号、每片大小（末片余数）与可选客户端 ETag，再 `CompleteMultipartUpload` 并 `HeadObject` 复核；
  若 S3 已预完成（`NoSuchUpload`）但 Head 大小一致则允许幂等 settle。随后 `FileUploadStore.Complete`
  在单个事务内写 `files` + FTS outbox + 可选 KB link 并置 `settled`，通过注入的
  `core.FileURLAccessor` 返回 `access_url`（在 `FileService.GetFileAccessURL` 中一致）。
  single 上传可传 `content` + `content_type`：服务端先校验长度等于预留 `size`（不匹配
  `InvalidArgument`、不写对象/元数据），再通过 `wiring.WriteUploadObject`（`ObjectStorage.PutObject`）
  写入并用 `HeadObject` 复核；写入失败返回 `Unavailable`/`FailedPrecondition` 且预留保持 `active`、
  不落 `files` 行，重试幂等；已 settled 重放不重复写对象或元数据；multipart 不接受 `content`。
- `AbortUpload`：将 active/cleaning 预留推进至清理；对 multipart 调 `AbortMultipartUpload`，再
  `DeleteObject`（缺失对象/上传按幂等忽略），TTL 已过时终态为 `expired`，否则 `released`；对象清理
  失败保留 `cleaning` 供重试；已 settled 拒绝（`FailedPrecondition`）。
- `GetUpload` / `ListUploads`：只读 scope 内记录；List 支持 statuses、pathname 前缀、默认 50 / 最大 100
  分页；`List` 的 `Total` 为分页前总数。
- 错误码：上传 store 的 `ErrUploadNotFound` → `NotFound`，`ErrUploadExpired` /
  `ErrUploadInvalidTransition` → `FailedPrecondition`，`ErrUploadConflict` → `Aborted`，
  `ErrInvalidInput` → `InvalidArgument`，`ErrReferenceViolation` → `NotFound`；对象存储
  `ErrObjectStorageDisabled` / `ErrObjectStorageCredentialsMissing` → `FailedPrecondition`，
  `ErrObjectNotFound` / `ErrMultipartUploadNotFound` → `FailedPrecondition`，
  `ErrOperationFailed` → `Unavailable`；所有错误不转发 SQL、凭据或 provider 详情。

### 10.2 已知差异与缺口

1. **不提供 edge HTTP multipart 流式路由**：本服务只交付控制面与对象存储端口；
   客户端直接向 pre-signed S3 URL 上传字节。
2. **不接真实 S3 网络或集群**：默认 `S3ObjectStorage` 复用平台 S3 HTTP 客户端与 SigV4
   presigner，测试使用 httptest S3 / in-memory fake；凭据从 env（含 `S3_SESSION_TOKEN`）或
   KeyVaults 解析，错误与日志不含凭据。
3. **不实现周期调度 / 配额 / 病毒扫描 / RAG**：LOBE-791 新增
   `wiring.SweepExpiredUploads`（`ClaimExpired` → 删除 multipart/object → `MarkExpired` →
   `DeleteTerminal`，失败保留 `cleaning` 可重试），LOBE-799 补充可调用 worker/tick
   `UploadCleanupRunner`（见 §19）；`UploadService` 已由 `internal/edge/assembly/runtime.go` 挂载，周期任务调度（River/cron 守护）仍由后续任务
   完成；上传配额与 `global_files` 去重不在本任务。上传 Complete → Document → parse-to-chunks
   的同步入库接线已由 LOBE-777 补齐（见 §13），但后台 River 调度/重试队列与 embedding 仍在范围外。
4. **逐分片元数据不入 PG**：按 schema 只持久化 `multipart_upload_id` / `multipart_part_size`，
   分片列表由对象存储 `ListParts` 校验；`CompleteUpload` 支持可选客户端 parts 但以服务端列表为准。

## 11. Document social services（LOBE-769，独立 `document_social.proto`）

新增 `proto/lobehub/v1/knowledge/document_social.proto`（`package lobehub.v1.knowledge`，不改
`knowledge.proto` / `file.proto` / `upload.proto` 行为），定义：
`DocumentCommentService`（8 RPC：`Create` / `Get` / `Update` / `Delete` / `ListAnchors` / `ListReplies` /
`ListThreads` / `Summary`）、`DocumentLikeService`（3 RPC：`Like` / `Unlike` / `Summary`）、
`DocumentShareService`（`CreateDocumentShare` / `GetDocumentShare` / `UpdateDocumentShare` /
`DeleteDocumentShare` / `GetSharedDocument`）与 `FileShareService`（`CreateFileShare` / `GetShareSettings` /
`UpdateShareSettings` / `DeleteFileShare` / `GetSharedFile`）。生成物覆盖 Go/TS/Rust 并提交。

文件：

| 文件 | 职责 |
| --- | --- |
| `document_comment_handler.go` | 8 个 Comment RPC、请求校验、workspace/comment 权限 + 文档 view 守卫、分页/游标参数、映射 |
| `document_like_handler.go` | 3 个 Like RPC、文档 view 守卫、幂等 created/removed、summary 映射 |
| `document_share_handler.go` | 5 个 DocumentShare RPC、管理/公共端点分流、TTL 配置、`ShareTTL` 透传 |
| `file_share_handler.go` | 5 个 FileShare RPC、owner 设置/config+metadata patch、公共端点无 token/config 映射 |
| `social_mapping.go` | proto enum/记录/Value/Struct/Timestamp 映射；公共共享响应不含 token/owner id/URL |
| `social_support.go` | `SocialOption`（`WithSocialClock` / `WithSocialShareTTL`）、social 错误映射、文档 view 守卫、comment 权限码匹配、公共访问可选 actor |
| `social_support_test.go` | 启动 mux + 4 个 Connect 客户端、PG fixture helpers、proto value/struct helpers |
| `social_auth_validation_test.go` | 无 DB：全部有认证 RPC 缺 actor/匿名 → `Unauthenticated`；公共 share RPC 不需认证；各类非法参数 → `InvalidArgument`（在 DB 之前） |
| `document_comment_handler_pg_test.go` | 真实 PG：评论 CRUD/幂等/回复/mention 过滤与 diff/anchors/threads/replies 分页/summary/tombstone 与 parent 清理/权限矩阵/私有/跨 scope/agentShare/trash/override delete |
| `document_like_handler_pg_test.go` | 真实 PG：幂等 like/unlike/计数/likers 资料/owner-only 私有/跨 workspace/缺失/agentShare/trash/viewer 可 like/非成员拒绝 |
| `document_share_handler_pg_test.go` | 真实 PG：创建/重复/更新/删除/个人↔workspace/跨 workspace/权限/可见性/过期/owner 无 share/公共页计数/级联 |
| `file_share_handler_pg_test.go` | 真实 PG：22 字符 token/创建重复/冲突/config+metadata/个人↔workspace/公共视图不泄露 token/config/metadata/URL/owner id/过期/删除重建/可见性/级联 |

核心规则在 `../core/document_social.go`（comment id/content/editorData 128KiB/anchor/attachment/mention 提取、
share visibility/permission/expiry 纯函数）；app 编排在 `../app/document_{comment,like,share}_service.go` 与
`../app/file_share_service.go`（输入校验、mention 过滤端口、分页上限与 share 默认值）；store 详见
`../store/README.md` §13。

### 11.1 RPC ↔ 基线映射与字段约定

| RPC | 基线 procedure / 入口 | 语义 |
| --- | --- | --- |
| `DocumentCommentService.Create` | `documentComment.create` | 根/回复幂等创建、回复继承 thread anchor 且拒绝自带 anchor、mention active member 过滤（排除 actor/非成员）、返回 comment + is_duplicate + added_mention_user_ids |
| `.Get` | `documentComment.get` | 工作空间内查询，含 tombstone 占位（content `''`、无 editor_data/mentions、deleted_at 设置） |
| `.Update` | `documentComment.update` | 仅 live 作者可改；content/editor_data 至少一项并校验 body/attachments；editor_data 存在时替换 mention 集合并返回 added_mention_user_ids |
| `.Delete` | `documentComment.delete` | 有回复根 soft tombstone、叶 hard、清空 tombstone parent；`DOCUMENT_COMMENT_DELETE:all` 权限启用 overrideAuthorScope；无可删行（非作者/已 tombstone）→ `PermissionDenied "Cannot delete comment"` |
| `.ListAnchors` | `documentComment.listAnchors` | 文档所有 anchored root（含保留 reply 的 tombstone），按创建升序 |
| `.ListReplies` | `documentComment.listReplies` | root 分页回复（默认 50、max 50），首屏 `total` 为 live 回复数，游标不透明 |
| `.ListThreads` | `documentComment.listThreads` | root 线程分页（默认 20、max 50），`anchored` 三态过滤，`reply_count` 为 live 回复数 |
| `.Summary` | `documentComment.summary` | live 评论总数 |
| `DocumentLikeService.Like/Unlike/Summary` | `documentLike.{like,unlike,summary}` | 幂等 like/unlike，返回 `DocumentLikeSummary{total, liked, likers}`；likers 最多 200 且仅安全资料字段 |
| `DocumentShareService.CreateDocumentShare/GetDocumentShare/UpdateDocumentShare/DeleteDocumentShare` | 基线 `DocumentShareModel`（`pageShare`/`documentShare` 管理面） | 创建/读取/更新（visibility/permission）/撤销；owner 设置行含 `expires_at`/`expired` |
| `DocumentShareService.GetSharedDocument` | 基线 `DocumentShareModel.findByDocumentIdWithAccessCheck` | 公共解析：owner（doc 创建者）始终可读；非 owner 需 live link 且未过期；非 owner 成功查看递增 page_view_count；返回 `SharedDocument` 不含 share id/workspace id/owner id |
| `FileShareService.CreateFileShare/GetShareSettings/UpdateShareSettings/DeleteFileShare` | 基线 `FileShareModel` 与 `lambda.fileShare` 3 procedures（补齐创建/撤销生命周期） | CSPRNG 22 字符 share token 仅 owner 设置可见；config/metadata 全量 patch；workspace 成员共享管理 |
| `FileShareService.GetSharedFile` | `lambda.fileShare.getSharedFile` | 公共解析：owner 可读非过期私有 share；其他调用者需 live link 且未过期；`SharedFile` 仅含 file id/name/type/size、visibility、is_owner、owner meta、page_view_count、expires_at，不返回 token/owner id/存储 URL/config/metadata |

请求消息不携带 user/workspace id；actor/workspace 只来自 `kernel.ActorContext`。Comment/Like 必须携带 workspace，
且区分 `DocumentViewAccessResolver` 的 Denied（`PermissionDenied`）与 None/缺失/软删/跨 workspace/agentShare
（`NotFound`）；并通过 store ordinary 文档读再次排除 `agentShare` provenance。Comment 权限码按
`document_comment:{read,create,update,delete}:{all,owner}` 匹配；delete 时 `:all` 传入 override。
Share 管理面允许 personal/workspace 任一认证 actor，所有权与目标资源可见性由 store 作用域判定；公共
`GetSharedDocument` / `GetSharedFile` 不要求认证，匿名/缺失 actor 按 `accessUserID=""` 处理。

### 11.2 错误映射

social 错误在 `errors.go` 扩展：评论/父评论/share 缺失 → `NotFound`（固定文案）；跨 scope/不可见资源按
文档/文件 `NotFound`；share 私有 → `PermissionDenied "document/file share is private"`；share 冲突 →
`AlreadyExists`；过期 → `FailedPrecondition "share has expired"`；comment 禁止操作 → `PermissionDenied`；
参数/权限/输入错误均固定安全文案，不转发 SQL、绑定值、share token 或配置内容。`mapSocialStoreError` 将
`ErrInvalidInput` → `InvalidArgument "invalid input"`、`ErrConflict` → `AlreadyExists`。

### 11.3 真实 PG 测试与已知差异/缺口

- 真实 PG17 临时库 `lobe_native_knowledge_api_*`（`-p 1`，`DROP DATABASE ... WITH (FORCE)`，不删除
  `lobechat_test_hl`）覆盖上述 4 个 handler 文件与 auth/validation 矩阵；store 级真实 PG 见 §13.4。
- TTL 过期是 handler/store 策略（`WithSocialShareTTL`），schema 没有 per-share expiry 列；管理面仍能读取
  expired 记录，公共解析拒绝。
- 公共 `SharedDocument` / `SharedFile` 有意不返回 share token、owner id、存储 URL/config/metadata；
  `GetShareSettings`（owner）返回 share id/config/metadata，符合基线 owner 视图。
- 未装配到 `cmd/lobe-core` / edge 路由（后续装配任务），不实现通知投递、实时协作/编辑锁、评论审核恢复、
  share token 轮换/自定义 slug、文件预览/下载 URL 签名或 S3 对象访问、评论 markdown mention fallback。
- 文件 share 公共视图不返回 `ShareID`（调用方已持有 token）；文档 share 公共视图无 share id 字段。
- 创建 share 目标已存在但不在 caller ownership 时返回冲突（基线 model 可能返回 null）；个人/workspace
  作用域隔离比基线 model 的宽松 workspace 读取更严格地要求资源 live 且排除 `agentShare` provenance。
## 12. KnowledgeBaseOpsService（LOBE-770，独立 `knowledge_base_ops.proto`）

本任务补齐 knowledge 域的 KnowledgeBase 高级生命周期操作与 scoped 权限缺口。
新增独立 `proto/lobehub/v1/knowledge/knowledge_base_ops.proto`（`package
lobehub.v1.knowledge`，服务 `KnowledgeBaseOpsService`，8 个 unary RPC），并在既有
`knowledge.proto` 的 `KnowledgeBase` 消息追加两个可选字段
`member_restricted = 17` / `permission_manageable = 18`（追加字段，不改既有语义）。
生成物覆盖 Go（`knowledge_base_ops*.go` / `knowledgev1connect/knowledge_base_ops.connect.go`）、
Rust（同一 package 的 `lobehub.v1.knowledge.rs` / `.tonic.rs`）与 TS
（`knowledge_base_ops_pb.ts` / `knowledge_base_ops_connect.ts`）。
`make gen && make gen-check` 零差异。

### 12.1 文件与职责

| 文件 | 职责 |
| --- | --- |
| `proto/lobehub/v1/knowledge/knowledge_base_ops.proto` | `KnowledgeBaseOpsService` 8 RPC + 请求/响应/枚举（`ReorderPosition`、`KnowledgeItemSorter`、`SortDirection`） |
| `proto/lobehub/v1/knowledge/knowledge.proto` | `KnowledgeBase` 追加 `member_restricted` / `permission_manageable`（17/18） |
| `../store/knowledge_base_ops.go` | `KnowledgeBaseStore.SetVisibility` / `TransferTo` / `CopyToWorkspace`：事务内转移/复制图、名称去重、linked files/documents 同步与 FTS outbox；`TransferTo`/`CopyToWorkspace` 对非空目标 workspace 先校验存在性（`ErrTargetWorkspaceNotFound`），`CopyToWorkspace` 显式保留基线不筛 `is_deleted` 的文档选择语义 |
| `../store/knowledge_items_reorder.go` | `KnowledgeBaseStore.ReorderItems`：文件/文档 UNION 同级查询、natural sort、folder/file 分组与边界移动、`sortOrder` 批量回写 |
| `../store/knowledge_tree_health.go` | `InspectDocumentTree` / `ReRootUnreachableDocuments`：递归 CTE（512 深度上限）、环/孤儿识别、mirror file parent 清理 |
| `../store/agent_spaces.go` | `AgentSpaces`：`agents_knowledge_bases` + `knowledge_bases(type='agent')` + `settings.owner.id` join，按 `agents.updated_at DESC` |
| `../wiring/knowledge_base_access.go` | 新增 `AssertWorkspaceScopedPermission`、`WorkspaceScopedPermissionMatches`、`HasWorkspaceScopedPermission`、`IsWorkspaceOwner`、`WorkspaceExists`、`UseLevelKnowledgeBaseIDs`；复用既有 `AssertKnowledgeBaseBrowsable` / `RestrictedKnowledgeBaseIDs` / `AssertContentsNotInRestrictedKnowledgeBase` |
| `../app/ports.go` | LOBE-832：`FileTransferStorageCheckParams` / `FileTransferStorageChecker` 配额端口与 `ErrStorageQuotaExceeded`（默认 nil 不检查）；复用既有 `ResourceEventPublisher` 资源事件端口 |
| `access_guards.go` | handler 侧权限门：`assertKnowledgeBaseBrowsable`、`assertScopedPermission`、`workspaceScopedPermissionMatches`、`useLevelKnowledgeBaseIDSet`、`isWorkspaceOwner`、`assertWorkspaceRowManageable`、`hasWorkspaceScopedPermission`、`assertKnowledgeItemsAccessible` |
| `knowledge_base_handler.go` | 既有 8 个 KnowledgeBase RPC 接入 scoped RBAC、browsable 守卫、受限库过滤与列表权限字段；新增 `OpsHandler` / `MountOps` |
| `knowledge_base_ops_handler.go` | `KnowledgeBaseOpsService` 实现（与 `KnowledgeBaseHandler` 共用 db/store/权限适配器）；LOBE-832：目标 workspace 存在性预检、写前配额检查、`GetKnowledgeTreeHealth` 基线错误语义、`GetAgentSpaces` 开关、可见性事件发布 |
| `knowledge_base_contract.go` | LOBE-832 辅助：`requireTargetWorkspaceExists`、`checkFileTransferStorageQuota`、`publishKnowledgeBaseVisibilityEvent`（复用 `app.ResourceEventPublisher`，默认 `NoopResourceEventPublisher`） |
| `knowledge_base_ops_handler_test.go` | 无 DB：8 个新 RPC 缺失/匿名 actor → `Unauthenticated`；参数校验 → `InvalidArgument`；nil DB → 固定 `Internal "internal error"` |
| `knowledge_base_ops_handler_internal_test.go`、`kb_contract_handler_internal_test.go` | 包内 fake store：可见性/发布、转移/复制、重排枚举/分页参数、树健康/孤儿 parent、agentSpaces 字段映射与 creator/dedicated 拒绝；LOBE-832 配额端口成功/拒绝/错误映射、AgentSpaces 开关、可见性事件 hook、目标 workspace 错误与 personal 树健康不查 FindByID |
| `knowledge_base_ops_pg_test.go`、`kb_contract_pg_test.go` | 真实 PG 17：列表权限字段/受限库过滤、Get/Update/Add/Remove 的 scoped RBAC、SetVisibility/Publish、Transfer/Copy、Reorder、Tree Health/Repair、AgentSpaces、DeleteAll 跳过受限库；LOBE-832 树健康错误矩阵（personal 空树/同 workspace 他人 private Forbidden/缺失与跨 workspace NotFound）、Copy 软删文档基线语义、目标 workspace 不存在 NotFound、配额拒绝与放行、AgentSpaces 开关、可见性事件 hook |

### 12.2 RPC ↔ 基线映射

| Proto RPC | 基线 procedure / 模型 / repo | 本层实现 | 请求 → 响应 |
| --- | --- | --- | --- |
| `SetKnowledgeBaseVisibility` | `setKnowledgeBaseVisibility` → `KnowledgeBaseModel.setVisibility` | `handler`（workspace + creator + scoped `knowledge_base:update`）→ `KnowledgeBaseStore.SetVisibility` | `{id, visibility}` → `{success}`；personal 拒绝为 `InvalidArgument`；非 creator 为 `PermissionDenied` |
| `PublishKnowledgeBaseToWorkspace` | `publishKnowledgeBaseToWorkspace` → `publishToWorkspace` → `setVisibility(id, 'public')` | `handler`（workspace + creator + scoped `knowledge_base:update`）→ `KnowledgeBaseStore.SetVisibility(id, "public")` | `{id}` → `{success}` |
| `TransferKnowledgeBase` | `transferKnowledgeBase` → `KnowledgeBaseModel.transferTo` + `ResourcePermissionModel.removeAll` / `setAccessLevel` | `handler`（同 workspace 拒绝、dedicated 拒绝、row 可管理、非 owner 外链检查、目标 workspace 存在性预检、目标 workspace `knowledge_base:create`、配额检查、事件 hook）→ `KnowledgeBaseStore.TransferTo` → `wiring.ResourcePermissionRemover/Writer` | `{id, target_workspace_id?, target_visibility?}` → `{id}` |
| `CopyKnowledgeBaseToWorkspace` | `copyKnowledgeBaseToWorkspace` → `KnowledgeBaseModel.copyToWorkspace` | `handler`（row 可管理、目标 workspace 存在性预检、目标 workspace `knowledge_base:create`、配额检查、事件 hook）→ `KnowledgeBaseStore.CopyToWorkspace`（含软删源文档的基线复制语义） | `{id, target_workspace_id?, target_visibility?}` → `{id}`（新 KB id） |
| `ReorderKnowledgeItems` | `reorderKnowledgeItems` → `KnowledgeRepo.reorderItems` | `handler`（scoped `knowledge_base:update`、browsable、`assertKnowledgeItemsAccessible`）→ `KnowledgeBaseStore.ReorderItems` | `{knowledge_base_id, drag_ids[], target_id, position, parent_id?, sorter?, sort_type?}` → `{success}` |
| `RepairKnowledgeTree` | `repairKnowledgeTree` → `KnowledgeRepo.reRootUnreachableDocuments` | `handler`（scoped `knowledge_base:update`、browsable）→ `KnowledgeBaseStore.ReRootUnreachableDocuments` | `{knowledge_base_id}` → `{repaired}` |
| `GetKnowledgeTreeHealth` | `knowledge.getKnowledgeTreeHealth` → `assertKnowledgeBaseBrowsable` + `KnowledgeRepo.inspectDocumentTree` | `handler`（仅 `assertKnowledgeBaseBrowsable`；personal 不查 KB 行、workspace 缺失/跨 workspace → `NotFound "Resource not found"`，他人 private/受限/非成员 → `PermissionDenied "You do not have permission to view this resource"`）→ `KnowledgeBaseStore.InspectDocumentTree` | `{knowledge_base_id}` → `{cycle[], orphan[], unreachable}` |
| `GetAgentSpaces` | `getAgentSpaces` → `getServerFeatureFlagsStateFromRuntimeConfig` + `AgentSpaceRepository.list` + `filterRestrictedKnowledgeBases` | `handler`（feature flag 关闭时直接返回空列表；开启时 workspace 成员校验 + 受限库过滤）→ `KnowledgeBaseStore.AgentSpaces` | `{}` → `{spaces[]{id, agent_id, title?, avatar?, description?, background_color?}}` |

### 12.3 既有 8 个 KnowledgeBase RPC 的权限变更

| RPC | scoped RBAC | 资源可见性 / 过滤 | 响应变化 |
| --- | --- | --- | --- |
| `CreateKnowledgeBase` | `knowledge_base:create`（workspace） | 沿用 store scope | 无 |
| `GetKnowledgeBase` | — | store scope + `assertKnowledgeBaseBrowsable`（受限库/非成员 → `PermissionDenied`，缺失/跨 scope → `NotFound`） | 无 |
| `ListKnowledgeBases` | — | workspace 要求 active 成员；`RestrictedKnowledgeBaseIDs` 过滤受限库 | workspace：`member_restricted`（`UseLevelKnowledgeBaseIDs` 命中）、`permission_manageable`（caller 为 creator 或持有 `knowledge_base:update:all`）；personal 不设置 |
| `UpdateKnowledgeBase` | `knowledge_base:update` | store scope + `assertKnowledgeBaseBrowsable` | 无 |
| `DeleteKnowledgeBase` | `knowledge_base:delete` | dedicated（agent/project）拒绝 + `assertKnowledgeBaseBrowsable` | 无 |
| `DeleteAllKnowledgeBases` | `knowledge_base:delete` | 过滤 `RestrictedKnowledgeBaseIDs` 后再删除 | 无 |
| `AddFilesToKnowledgeBase` | `knowledge_base:update` | `assertKnowledgeBaseBrowsable` + `assertKnowledgeItemsAccessible`（scope + 受限库内容守卫） | 无 |
| `RemoveFilesFromKnowledgeBase` | `knowledge_base:update` | `assertKnowledgeBaseBrowsable` + `assertKnowledgeItemsAccessible` | 无 |

权限语义与基线一致：

- `withScopedPermission(action)`：workspace 下要求 active member 且持有
  `action:all` 或 `action:owner`（内置角色矩阵 + active/未过期全局 RBAC grant）；personal
  作用域为 no-op。失败返回 `PermissionDenied "You do not have permission to perform this
  action"`。
- `assertKnowledgeBaseBrowsable`：复用 753 的 identity evaluator；workspace 下要求
  active 成员、`knowledge_base:read:*`、非 private（或 creator）、general access /
  collaborator `edit`（KB 的 browse 需要 `edit`），失败消息为
  `"You do not have permission to view this resource"`；缺失/跨 workspace 返回
  `NotFound "Resource not found"`（经 `mapAppError` 映射）。
- 受限知识库（workspace-wide `use` 行且 KB `public`）在列表中对普通成员隐藏；creator、
  `knowledge_base:update:all` 管理员与 `edit` collaborator 可见；`memberRestricted`
  仅由 `UseLevelKnowledgeBaseIDs` 决定，`permissionManageable` 由 creator 或
  `knowledge_base:update:all` 决定。
- `assertKnowledgeItemsAccessible` 先去重并分别用 scoped `DocumentStore.FindByIDs` /
  `FileStore.FindByIDs` 校验每个 `docs_*` / file id 可访问，再执行受限 KB 内容守卫
  （文件消息 `"Only knowledge base managers can view this file"`，文档消息
  `"Only knowledge base managers can view this document"`）。
- 转移/复制的行级管理：workspace owner 可管理任意行，其他成员只能管理自己创建的行；
  非 owner 成员不能转移含有他人 linked rows 的 KB；目标 workspace 必须具备
  `knowledge_base:create`。

### 12.4 真实 PG 测试矩阵

`knowledge_base_ops_pg_test.go` 复用 API harness 的临时库
`lobe_native_knowledge_api_<pid>_<token>_main`（全量 Goose 迁移、结束 `DROP ... WITH
  (FORCE)` 并校验无残留）：

- **列表字段与受限库过滤**：owner 看到受限库（`memberRestricted=true`,
  `permissionManageable=true`）、普通成员看不到受限库、collaborator `edit` 可见但
  `permissionManageable=false`、viewer 全部 `permissionManageable=false`；
  `GetKnowledgeBase` 的 creator/collaborator/member/viewer/跨 workspace 矩阵；
  `UpdateKnowledgeBase` 的 scoped RBAC 与 browse 拒绝；`Add/RemoveFiles` 的 scope、
  缺失资源与受限库内容拒绝；`SetVisibility/Publish` 的 workspace/creator/scoped 校验与
  creator linked files/documents 同步。
- **Transfer / Copy**：workspace→workspace（重名 ` (1)`、visibility 覆盖、关联
  files/documents/links 迁移、源 workspace 权限清理、目标 workspace 默认 `edit`
  权限行）、同 workspace 拒绝、viewer 拒绝、非 owner 成员拒绝、非 owner 含他人文件拒绝、
  目标 workspace 无写权限拒绝、dedicated agent KB 拒绝、跨 workspace `NotFound`、
  copy 到 personal / target workspace（复制图、`duplicatedFrom`、file/parent 重映射、
  权限拒绝）。
- **Reorder**：`custom` 同级排序 + `sortOrder = (index+1)*1000` 回写；folder/file
  分组与边界移动；未知 target 静默成功；restricted KB 内容 `PermissionDenied`；
  viewer 无 scoped 权限；跨 workspace `NotFound`；参数校验；`updated_at` 不因重排变化。
- **Tree Health / Repair**：环（自环 + 两节点环）、孤儿（parent 在另一个库）、
  子节点计数、修复后 `repaired`/健康归零、孤儿 mirror file parent 清理、trashed/他人
  文档不受影响、browsable/scoped/跨 workspace 拒绝。
- **AgentSpaces**：public/private agent 与 space 的 workspace 可见性、trashed agent
  排除、受限 space 对普通成员过滤（creator/管理员保留）、跨 workspace 空列表。
- **DeleteAll**：workspace-wide `use` 受限库被跳过、其余可见库删除。
- **LOBE-832 契约细节**（`kb_contract_pg_test.go`）：`GetKnowledgeTreeHealth` 的
  personal 空树、workspace 缺失/软删/跨 workspace `NotFound "Resource not found"`、
  同 workspace 他人 private/受限/非成员 `PermissionDenied`、普通成员 public 可浏览；
  `CopyKnowledgeBaseToWorkspace` 复制软删（`is_deleted=true`）源文档为活跃副本并保留
  `duplicatedFrom`；`TransferKnowledgeBase`/`CopyKnowledgeBaseToWorkspace` 目标
  workspace 不存在 `NotFound "target workspace not found"` 且零写入；配额端口拒绝
  `ResourceExhausted` 与放行（参数/调用序）；AgentSpaces 开关关闭空列表且不查库/不验成员；
  可见性事件 hook 在 SetVisibility/Publish/Transfer/Copy 上的事件负载与资源 id。

`internal/domain/knowledge/store/knowledge_base_ops_test.go` 额外覆盖 store 级成功/越权/
跨 scope 矩阵及故障触发器下的事务回滚：`SetVisibility`（creator 内容同步、幂等重建、
FTS outbox、非 creator/跨 workspace 不生效）、`TransferTo`（名称去重、ownership 全图、
personal 保留 visibility、文档/文件/链接/outbox 回滚）、`CopyToWorkspace`（父/文件/父
文档重映射、`duplicatedFrom`、个人目标默认 visibility、全图回滚）、`ReorderItems`
（custom + name + 边界、跨 workspace、回滚、`updated_at` 不变）、`InspectDocumentTree`
/ `ReRootUnreachableDocuments`（环/孤儿/`filed_elsewhere`/trashed/他人隔离）、
`AgentSpaces`（排序、scope、trashed）；LOBE-832 新增
`kb_contract_ops_test.go`：`TestKnowledgeBaseStoreTargetWorkspaceNotFound`（TransferTo/Copy
缺失目标 workspace 返回 `ErrTargetWorkspaceNotFound`=wraps `ErrNotFound` 且零写入）与
`TestKnowledgeBaseStoreCopyAndTransferSoftDeletedDocuments`（Copy 复制软删源文档为活跃副本、
Transfer 搬运软删行）。
`internal/domain/knowledge/wiring/knowledge_base_permission_integration_test.go` 覆盖
`WorkspaceScopedPermissionMatches` / `AssertWorkspaceScopedPermission`（owner/admin/
member/viewer/removed/non-member/personal + 全局 RBAC grant 生效/过期）、
`HasWorkspaceScopedPermission`（目标 workspace 成员/非成员/viewer）、`IsWorkspaceOwner`
与 `UseLevelKnowledgeBaseIDs`（public/private/workspace-wide vs collaborator/other ws）。

### 12.5 已知差异 / 缺口

1. **`acceptKnowledgeBase` 不在冻结基线中**：基线 `/home/hardy/Workspace/LobeHub/lobehub`
   不存在该 procedure/方法；本任务按基线实际存在的 `assertKnowledgeBaseBrowsable`、
   `filterRestrictedKnowledgeBases`、`getUseLevelKnowledgeBaseIds`、
   `getWorkspaceScopedPermissionMatches`、`withScopedPermission`、
   `assertKnowledgeItemsAccessible` 补齐 scoped 守卫与过滤。
2. **`enableAgentKnowledgeSpace` 特性开关（LOBE-832 已补 handler option）**：native 仍无
   runtime-config feature flag 服务；默认等价开关开启分支（查询并按受限库过滤），
   `WithKnowledgeBaseAgentSpacesEnabled(false)` 可关闭并在成员校验/store 前直接返回空列表。
3. **存储配额检查（LOBE-832 已补可注入端口）**：基线 `transferKnowledgeBase` /
   `copyKnowledgeBaseToWorkspace` 在写入前调用 `businessFileTransferStorageCheck`；native
   定义 `app.FileTransferStorageChecker`（默认 nil 不检查），handler 通过
   `WithKnowledgeBaseStorageQuota` 启用，在 Transfer/Copy 写前用 `CountFileUsage` 作为
   `AdditionalSize` 调用；`ErrStorageQuotaExceeded` 映射 `ResourceExhausted`，`*app.Error`
   保留原拒绝语义，其他错误固定 `Internal`；未实现真实 billing/配额子系统。
4. **`deleteWithFiles` 文件对象清理已补齐（LOBE-799）**：`DeleteKnowledgeBase` /
   `DeleteAllKnowledgeBases` 不再只做数据库删除，事务内级联 exclusive `files` 行与
   released 对象（共享/软删/外作用域保留）；对象失败显式报错并回滚可重试。仍不实现
   周期调度/真实 S3 集群，详见 §19。
5. **`GetKnowledgeTreeHealth` 缺失/不可见错误语义已对齐基线（LOBE-832）**：实现仅调用
   `assertKnowledgeBaseBrowsable` 后 `InspectDocumentTree`；personal 模式不查 KB 行
   （缺失/他人库返回空树），workspace 缺失/软删/跨 workspace → `NotFound "Resource not found"`，
   同 workspace 他人 private/受限/非成员 → `PermissionDenied "You do not have permission to
   view this resource"`；已在真实 PG 覆盖矩阵。
6. **`ListKnowledgeBases` / `GetAgentSpaces` 增加 active membership 校验**：workspace 下
   handler 调用 `requireWorkspaceMember`；基线依赖 `wsCompatProcedure` / cloud workspace
   auth 中间件在 procedure 前完成同等校验。`GetAgentSpaces` 在开关关闭时按基线提前返回空列表。
7. **`CopyToWorkspace` 软删文档语义（LOBE-832 已核对并明确）**：与基线 `copyToWorkspace`
   一致，按 `knowledge_base_id`/`file_id` 选出全部 `documents` 行（不筛 `is_deleted`），
   复制行插入时不带软删列（副本为活跃行），并保留 `metadata.duplicatedFrom`；`TransferTo`
   同样搬运匹配到的全部行（含软删行）。真实 PG 测试固定该行为；如未来改为过滤软删行属
   行为收紧，需同步更新基线对照。
8. **重排同级查询的实现方式**：`ReorderItems` 在 Go 侧完成 natural name key 排序（与基线
   `naturalNameKey` 同编码：数字 run 去前导零、20 位补零、超长 fallback、`\x01` 后缀、
   `COLLATE "C"` 字节序），排序键读取与 `KnowledgeRepo.query` 的 file/document UNION
   一致；不计算 chunk/embedding 状态（重排不需要）。`KnowledgeItemSorter` 与
   `SortDirection` 在 proto 中用 optional 枚举表达，未设置时等价于基线 `custom` / `asc`。
9. **`TransferTo` / `CopyToWorkspace` 目标 workspace 存在性（LOBE-832 已修正）**：非空目标
   workspace 先经 handler `knowledgeBaseAccess.WorkspaceExists` 预检，store 事务内
   `ensureTargetWorkspaceExistsTx` 再校验；不存在时返回 `store.ErrTargetWorkspaceNotFound`
   （wraps `ErrNotFound`），API 映射 `NotFound "target workspace not found"`，不再落到
   FK 失败/固定 `Internal`，且拒绝路径零写入；目标存在但调用者无写权限仍为
   `PermissionDenied "No write access to target workspace"`。
10. **知识库可见性审计/事件 hook（LOBE-832 已接入）**：复用既有 `app.ResourceEventPublisher`
    端口（`WithKnowledgeBaseResourceEventPublisher`，默认 `NoopResourceEventPublisher`），
    在 `SetKnowledgeBaseVisibility`、`PublishKnowledgeBaseToWorkspace`、带目标可见性的
    `TransferKnowledgeBase` 以及 workspace/目标 workspace 的 `CopyKnowledgeBaseToWorkspace`
    成功后 best-effort 发布 `knowledgeBase.visibilityChanged`（`ActorID`、`ResourceType=
    knowledgeBase`、`ResourceID`、`Data{action,previousVisibility,visibility,targetWorkspaceId?}`）。
    基线 router 不发布 resource event，也不写 `workspace_audit_logs`；如需持久审计，可由注入的
    publisher 同时落库/转发，默认 no-op 不改变既有行为。

## 13. LOBE-777 上传完成入库接线（CompleteUpload → Document → chunks）

`UploadServiceHandler` 在 `CompleteUpload` 成功 settle `files` 后调用
`wiring.KnowledgeIngestService.IngestUploadedFile`（默认由 `NewUploadServiceHandler`
构造；可用 `WithUploadServiceIngest` 替换或置 nil 关闭），把可解析文件接到 file-backed
Document 与既有 `ChunkService` / `ContentChunk` / `ChunkContentWorker`（`ChunkDocument`）
解析分块链路，并通过真实 `ChunkStore.ReplaceByDocumentID` 持久化 `chunks` 与
`document_chunks`。

### 13.1 接线与顺序

1. `uploads.Complete` 在单事务内写 `files`（+ 可选 `knowledge_base_files`）并将 upload
   置 `settled`；重复 Complete 返回既有 file。
2. Complete 随后调用 ingest：
   - `core.ChunkingLoaderType(file.Name) == ""`（如 `.bin`）→ `Skipped`，不建 Document/task；
   - 否则 `DocumentStore.FindOrCreateByFileID`（advisory lock + 事务内复查）创建或复用
     Document：`file_type='custom/document'`、`file_id`、`source=file.url`、
     `source_type='file'`、`title/filename` 取 metadata title 或去扩展名文件名（fallback
     `Untitled`）、`parent_id=file.parentId`、`user_id/workspace_id` 来自 actor、metadata
     剥离 `agentShare`；
   - 未配置 worker 时到此为止；配置 worker 时经 `app.ChunkService.AsyncParseFileToChunks`
     建 `chunk` async task（初始 `processing` / 超大 `FileTooLargeToParse`、`error`）、写
     `files.chunk_task_id` 并同步触发 `TriggerParseFileToChunks`。
3. 解析执行器读文件字节（`FileContentReader` 端口）、可选调用 `ParseDocument` 更新
   Document 内容/pages/metadata/计数、经 `ContentChunk` + `ContentChunkWorker` 取
   worker chunks、空结果记 `NoChunkError`，然后在一个事务内用
   `ChunkStore.ReplaceByDocumentID` 替换 `chunks` + `document_chunks` 桥接并更新 task
   `success`。worker/解析失败写 `async_tasks.error`（`{name, body:{detail}}`），不写
   chunks。

### 13.2 状态机、幂等、重试与取消

- **状态字段**：沿用基线 schema 语义——`documents` 无 parse 状态列，解析状态由
  `files.chunk_task_id` → `async_tasks.status`（`processing` / `success` / `error`）与
  `async_tasks.error` 表示；执行期间为 `processing`，失败态可见。
- **重复 Complete**：`IngestUploadedFile` 默认 `Retry=false`（`skipExist=true`），已有
  `chunk_task_id` 时跳过新任务；Document 查找返回既有行；`FileUploadStore.Complete`
  重放忽略 settle 后 ingest 写入、但请求未显式提供的 task id。重复 Complete 不新增
  Document/chunks/task。
- **重试**：`KnowledgeIngestService.RetryParseFileToChunks` 强制建新 task 并替换 chunks，
  Document 复用，不产生重复 chunks。
- **取消/失败**：预取消 context 在任何写库前返回 `ctx.Err()`；执行中取消回滚未提交的
  chunk 事务，利用 detached 超时上下文把 task 记为 `TaskCancelled`/`Timeout`，并向客户端
  映射 `Canceled`/`DeadlineExceeded`，不静默吞错。
- **错误映射**：`CompleteUpload` 保留既有 `mapUploadError`；新增
  `store.ErrFileNotFound` → `NotFound`。worker/parse 失败记录在 task error 中，Complete
  返回已 settle 的上传结果（异步 procedure 已接受语义）。

### 13.3 测试与范围外

`api/upload_ingest_pg_test.go`（临时库 `lobe_native_knowledge_api_*`，全量 Goose 迁移，
结束 DROP 并校验无残留；`-p 1`）用 loopback fake `WorkerService` gRPC server + 真实
`ContentChunkWorker` / `DocumentParseWorker` 驱动 HTTP `UploadService`：

- `TestUploadCompleteIngestsDocumentAndChunksWithRealPG`：Complete → Document 创建/解析
  内容更新 → chunks 与 `document_chunks` 落库（text/index/type/metadata/page_index）；
  worker 执行中观测 `async_tasks.status=processing` 且 Document 已存在；重复 Complete
  不新增任何行；`RetryParseFileToChunks` 替换 chunks 不重复。
- `TestUploadCompleteIngestWorkerFailureAndNoChunks`：worker gRPC 错误落
  `ServerError`、`chunks`/`document_chunks` 为 0；空 chunks 落 `NoChunkError`。
- `TestUploadCompleteIngestCancellationAndUnsupportedFile`：worker 阻塞时取消返回
  `Canceled`、task 落 `TaskCancelled`、无 chunks；预取消不建任务；`.bin` 不建
  Document/task。

范围外（不作为缺口）：真实 Rust worker/外网、真实 S3 对象读写（`FileContentReader`
由装配注入）、embedding 生成/自动触发、向量索引/检索、后台 River 调度与重试队列、
文档评论/分享已由 LOBE-769 交付；knowledge 域 10/10 服务已由 `internal/edge/assembly/runtime.go` 挂载；`file_chunks` 仍不由本链路写入（统一以 `document_chunks`
桥接文档块）。


## 19. LOBE-799：Document / KnowledgeBase 删除级联对象与过期上传清理

- **Object storage 注入**：`KnowledgeBaseHandler` 新增 `objectStorage`（默认
  `wiring.NewS3ObjectStorageFromEnv()`，`WithKnowledgeBaseObjectStorage` 可注入内存 fake /
  fault fake / disabled adapter）。`requestStore` 将其包装为
  `wiring.NewFileObjectDeleter` 传给 `KnowledgeBaseStoreOptions.DeleteOptions.ObjectDeleter`；
  `newWriteContext` 通过 `wiring.WithDocumentObjectStorage` 传给 `DocumentDeleter`。
- **Document 删除**：`DeleteDocument` / `DeleteDocuments` 复用 `app.DeleteDocumentFromInput` /
  `DeleteDocumentsFromInput` 与 `app.DocumentDeleter` 端口；`wiring.DocumentDeleter` 调用
  `store.DocumentStore.DeleteSubtree(ctx, id, DocumentDeleteOptions{ObjectDeleter})`，语义映射见
  `../store/README.md` §17：删除文档 `file_id` 与文件夹 `files.parent_id` 的文件行/对象、
  chunks/镜像文档/async task/global_files 级联；跨用户/跨 workspace、软删文件与外部 URL 不触碰。
  普通删除仅 live 文档/文件；`DocumentStore.PurgeSubtree` 提供软删/回收站 purge 路径（尚未接
  knowledge TrashService RPC）。
- **KnowledgeBase 删除**：`DeleteKnowledgeBase` / `DeleteAllKnowledgeBases` 复用
  `KnowledgeBaseStore.Delete` / `DeleteAll`（内部 `deleteWithFiles` 语义）：只删除
  caller scope `knowledge_base_files` 中全部 link 都指向目标 KB 的 exclusive files，保留共享/
  软删/他作用域文件；同事务删除 files 行/对象后再删 KB 与既有 FTS outbox。`Purge` 提供软删 KB
  purge 钩子。
- **错误与失败语义**：对象 deleter 失败由 store 回滚整笔 DB 事务并返回 `*store.ObjectCleanupError`；
  API `mapStoreError` / `mapAppError` 将其映射为 `Unavailable`（禁存储/缺凭据
  `FailedPrecondition`，取消/超时 `Canceled`/`DeadlineExceeded`），不泄露凭据/SQL/provider 内部消息。
  已成功删除但 commit 失败的对象在重试时按缺失幂等跳过；部分对象失败时 DB 行完整回滚可重试，不静默
  丢弃对象。响应仍为 `deleted` 计数，不新增 proto 字段/RPC，`make gen-check` 保持零生成差异。
- **过期上传 runner**：新增 `wiring.UploadCleanupRunner`（`NewUploadCleanupRunner(db, objectStorage,
  opts...)`、`Tick(ctx)` / `RunOnce(ctx)`、`WithUploadCleanupClock/BatchSize/SessionTTL/Lease/
  TerminalRetention/MaxScopes/Logger/FailureHandler`）。每 tick 以同一注入时钟查询
  `store.ListFileUploadCleanupScopes` 发现含过期/待清理/超保留 terminal 行的全部
  `(user_id, workspace_id)` scope，逐 scope 执行既有 `SweepExpiredUploads`（`ClaimExpired` →
  `DeleteUploadObject` → `MarkExpired` → `DeleteTerminal`）；单行失败计入 `Failed`、通知
  failure handler/logger 并保留 `cleaning`，lease 过期后下轮重试；无对象存储 fail closed；重复
  tick 幂等。周期调度（River/cron 守护）留给后续装配任务。
- **测试**：`api/cleanup_closure_pg_test.go`（真实 PG + in-memory/fault object storage）覆盖
  Document 多文件文件夹级联、对象删除、软删文件保留、共享/他人对象保留、对象失败
  `Unavailable` 回滚重试、重复/跨用户 NotFound、批量去重、KB exclusive/共享/软删/他人、DeleteAll、
  workspace KB；`store/cleanup_cascade_test.go` 覆盖 store 边界与 `PurgeSubtree`/`Purge`；
  `wiring/upload_cleanup_runner_test.go` 覆盖多 scope tick、幂等重放、部分失败保留 cleaning 与
  lease 后重试、failure handler/日志注入、取消/无存储/nil DB。仍不实现真实 S3 集群、周期调度
  守护进程、病毒扫描或对象存储 GC。

## 20. LOBE-816：Document 解析 / 锁 / 可见性 / transfer RPC 与 UpdateFile 镜像同步

本任务在 `knowledge.proto` 的 `KnowledgeService` 末尾追加 8 个 unary RPC（仅追加字段与新消息，
不改既有字段/编号）：`ParseDocument`、`ParseFileContent`、`AcquireDocumentLock`、`GetDocumentLock`、
`ReleaseDocumentLock`、`SetDocumentVisibility`、`PublishDocumentToWorkspace`、`TransferDocument`。
`AcquireDocumentLock` 与 `GetDocumentLock` 分别使用独立响应类型 `AcquireDocumentLockResponse` /
`GetDocumentLockResponse`（各自持有 `DocumentLock lock = 1`），满足 `buf lint` 的 RPC 响应命名规则
且保持字段编号兼容。生成物覆盖 Go / Rust / TS（`make gen && make gen-check` 零差异）。

文件：

| 文件 | 职责 |
| --- | --- |
| `document_parse_handler.go` | ParseDocument / ParseFileContent handler、参数校验、解析错误映射（worker/core parse error → Connect code，固定安全文案） |
| `document_lock_handler.go` | 文档锁 acquire/get/release handler：个人/私有文档恒 unlocked、协作文档走 `DocumentEditLockStore`、Redis 错误 fail-open、ownerId 语义与 `lockedByOther` 计算 |
| `document_visibility_handler.go` | SetDocumentVisibility / PublishDocumentToWorkspace、`DocumentResourceAccess` 动作判定、general access 读写/清理、`DocumentPermissionState` 映射 |
| `document_transfer_handler.go` | TransferDocument：transfer 动作/同 workspace/目标写权限/非 owner 外链检查/源权限清理/目标 public 权限种子 |
| `file_update_guards.go` | UpdateFile 的 `file:update` scoped 权限、受限 KB、parent slug/id 解析与自引用/环守卫 |
| `../store/document_visibility.go` | `DocumentStore.SetVisibility`：文档 + 配对 files + works 可见性镜像、FTS outbox |
| `../store/document_transfer.go` | `DocumentStore.TransferTo`：子树锁/外链检查、slug 冲突 `-1..-99`/时间戳 fallback、docs/comments/mentions/likes/files/histories 迁移与 personal 清理、FTS outbox |
| `../store/document_sync_from_file.go` | `syncDocumentsFromFileTx`：与 `DocumentStore.SyncFromFile` 同谓词的文档标题/文件名/parent 同步，供 `FileWriteStore.UpdateFile` 与文件更新同事务调用 |
| `../wiring/document_parse_service.go` | `DocumentParseService`：FileContentReader + DocumentContentParser 编排；`NewDefaultDocumentParseService`（S3_* 与 LOBE_WORKER_*）；`ParseDocument` 每次新建并 strip `<page>`/cap；`ParseFileContent` 幂等 + advisory lock |
| `../wiring/document_resource_access.go` | `DocumentResourceAccess`：`getResourceMeta` + `canPerformResourceAction` 等价判定（含 primary owner transfer） |
| `../wiring/edit_lock_store.go` + `internal/platform/redis/editlock/store.go` | `EditLockStore` / Redis adapter：`editlock:<type>:<id>`、30s TTL、SET NX、同用户 takeover/heartbeat、ownerId+userId 绑定 compare-and-delete、legacy 裸 userId 兼容、disabled/错误 fail-open |
| `../app/document_lock.go` | `DocumentEditLockStore` 端口与锁结果类型 |
| `../wiring/resource_permission_writer_read.go` | `ResourcePermissionWriter.GetAccessLevel`（显式 general access 行读取） |

### 20.1 基线能力 → 实现 / 延后映射

| 基线能力（router / service / model） | 本层实现 | 备注 |
| --- | --- | --- |
| `document.parseDocument` → `DocumentService.parseDocument` | `ParseDocument` + `DocumentParseService.ParseDocument` | 文件字节走 `FileContentReader`，解析走 `DocumentContentParser`（默认 `DocumentParseWorker` 调 WorkerService.ParseDocument，可注入 fake worker）；每次新建 custom/document，strip `<page>` + cap，落 FTS outbox；缺文件/空内容/超大/worker 错误映射 |
| `document.parseFileContent` → `DocumentService.parseFile` | `ParseFileContent` + `DocumentParseService.ParseFileContent` | 幂等：先 `FindByFileID`，未命中解析后走 `FindOrCreateByFileID`（advisory lock + 复查）；`skip_exist` 仅协议对齐（始终幂等）；pages 保留 |
| `document.acquireDocumentLock` / `getDocumentLock` / `releaseDocumentLock` | 三个锁 RPC + `EditLockStore` | workspace 协作文档（public/NULL）走 Redis lease；personal/private 恒 unlocked；personal/未配置 Redis/错误 fail-open；restricted KB 与 `document:update` 守卫一致；get 的 ownerId 语义与基线一致 |
| `document.setDocumentVisibility` | `SetDocumentVisibility` + `DocumentStore.SetVisibility` | workspace-only；creator-only（evaluator ActionChangeVisibility）；镜像 documents/files/works + 权限行 staged 保留/private 清理/同可见性更新；`DocumentPermissionState` 含 generalAccess/documentIds |
| `document.publishDocumentToWorkspace` | `PublishDocumentToWorkspace` | workspace creator-only changeVisibility；staged 行保留；personal 允许翻转 visibility（不写权限行）；返回 documentIds |
| `document.transferDocument` | `TransferDocument` + `DocumentStore.TransferTo` | transfer 动作判定（creator / primary owner）；同 workspace BadRequest；目标 `document:create`；非 owner 子树含 foreign docs/comments（含已删作者）/likes/files 拒绝；owner override；slug 冲突；评论/点赞个人清空；histories/files 迁移；源权限清理；目标 public 权限种子（view/edit） |
| 文档分享（`DocumentShareModel` / share RPC） | 已由 §11 LOBE-769 `DocumentShareService` / `FileShareService` 交付 | 本任务复核覆盖并保留，不重复实现 |
| `DocumentModel.syncFromFile`（`file.updateFile` 调用） | `FileWriteStore.UpdateFile` 同事务调用 `syncDocumentsFromFileTx` | 仅 `name`/`parent_id` patch 触发；`title`/`filename`/`parent_id` + updated_at 单调；排除同 created_at 的 agent_documents 导入副本；docs/files FTS outbox；失败整体回滚 |
| `file.updateFile` 前置守卫 | `FileServiceHandler.UpdateFile` `guardUpdateFile` | scoped `file:update`；受限 KB 文件/父文档；parent slug/id 解析；`DOCUMENT_PARENT_SELF`/`DOCUMENT_PARENT_CYCLE`；缺失文件 NotFound `file not found` |
| `document.copyDocumentToWorkspace` | **延后** | 未在本次任务列出的实现范围（transfer/visibility 已覆盖）；且基线依赖 transfer storage quota；后续可复用 `TransferTo` 的子树/权限模式实现 |
| `file.publishFileToWorkspace` / `setFileVisibility` | **延后** | `file.proto` 未定义对应 RPC（不在本次追加范围）；现有 `UpdateFile.visibility` 仅修补元数据，后续如需补齐可在 FileService 增加 RPC |
| `businessFileTransferStorageCheck` | **延后** | native 无 billing/存储配额子系统（与 §12.5 KB transfer 一致）；其余顺序与拒绝语义保持一致 |
| 资源事件 / 协同 room / WebSocket / mention 通知 | 不在范围 | lock.changed/doc.updated 事件无事件总线；`dropPageRooms` 无 room 子系统；不实现真实外部解析服务/对象存储上传/前端 |

### 20.2 请求 / 响应 / 错误约定

- 所有 RPC 身份来自 `kernel.ActorContext`；缺失/匿名 → `Unauthenticated`。personal/workspace
  scope 由 actor 决定；id 空串 → `InvalidArgument`。
- 写类 RPC（Parse / Lock / Visibility / Publish / Transfer）在 workspace 下校验
  `document:update:all|owner`（`You do not have permission to perform this action`），
  并对受限知识库内容/文件返回 `PermissionDenied` 基线文案（`...this document` /
  `...this file`）。
- 解析错误：缺失文件/对象缺失 → `InvalidArgument "File not found"`；空内容 →
  `InvalidArgument "File content is empty"`；超过 `MAX_FILE_PARSE_SIZE` / `INPUT_TOO_LARGE` /
  budget / worker ResourceExhausted → `ResourceExhausted` 固定安全文案；worker
  `Unavailable`/`Closed` → `Unavailable "file parse service unavailable"`；`InvalidArgument` →
  `InvalidArgument "invalid file parse input"`；`Unimplemented` → `Unimplemented`；
  Cancel/Deadline 原样映射；其余内部错误固定 `Internal "internal error"`，不泄露 worker/provider 细节。
- 锁响应：`DocumentLock{expires_at?, holder_id?, owner_id?, locked_by_other}`；unlocked 时所有
  optional 字段 unset、`locked_by_other=false`。get 判定与基线一致：`holder.ownerId` 非空时
  `lockedByOther = ownerId(请求未传或不同)`；legacy ownerId 为空时按 `holder.userId != caller`。
  Redis 不可用/命令失败 fail-open 返回 unlocked；release 只 compare-and-delete，重复/错 owner 释放为 no-op。
- 可见性/转移错误：缺失/跨 scope → `NotFound "Document not found"`；role 无能力被
  `assertScopedPermission` 拦截；动作拒绝 → `PermissionDenied "You do not have permission to
  {changeVisibility|transfer} this resource"`；transfer foreign rows → 固定文案
  `"Only workspace owners can transfer a document tree containing others' content"`；
  同 workspace / 同 personal → `InvalidArgument "Cannot transfer document to the same workspace"`；
  目标无写权限 → `PermissionDenied "No write access to target workspace"`。
- `DocumentVisibility` 为 required（UNSPECIFIED → `InvalidArgument "visibility must be private or public"`）；
  `DocumentAccessLevel` 未设置 = 不覆盖，显式 UNSPECIFIED → `InvalidArgument "accessLevel must be view or edit"`；
  `target_workspace_id` 未设置/空串 = personal scope。

### 20.3 真实 PG / API 测试

- `document_parse_lock_pg_test.go`：全部 8 个新 RPC 缺失/匿名 actor → `Unauthenticated`；
  fake gRPC worker（`WorkerService.ParseDocument`）+ 真实 PG：ParseDocument 新建两行/标题/内容/计数/
  metadata/父与文件字段、ParseFileContent 幂等（`skip_exist` 复用不重解析）、受限 KB 与 viewer 拒绝、
  缺失/空/大文件/对象缺失/worker Unavailable/InvalidArgument/Internal 错误映射、personal scope；
  page wrapper strip 与 pages 保留；内存锁 store：个人/私有 unlocked、acquire/refresh/冲突、
  get ownerId 语义、foreign/wrong-owner release、幂等 release、restricted KB/viewer/non-member 守卫、
  Redis 错误 fail-open。
- `document_visibility_pg_test.go`：SetDocumentVisibility 校验/权限/creator-only、private↔public
  镜像 documents/files/works、默认 edit 行、同可见性显式 view 更新且不重复、private 清空权限、
  staged 行保留；PublishDocumentToWorkspace 默认/staged/explicit、personal、已 public 幂等、
  权限与缺失/非法错误。
- `document_transfer_pg_test.go`：workspace→workspace 全图迁移（子树、slug 冲突、comment/mention/
  like/history/file、源权限清理、目标 view 权限种子）、目标 private 不种子、workspace→personal
  清评论/点赞并迁移 history/file/清理权限、personal→workspace、同 scope/no write access/
  非 creator/viewer/跨 scope/缺失错误、非 owner foreign docs/comments 拒绝、owner override、
  目标 workspace 作用域调用方可再次转移。
- `file_update_sync_pg_test.go`：UpdateFile rename 同步多个 mirror doc 的 title/filename+updated_at
  与 FTS outbox、parent slug/id 解析与 detach、metadata-only 不动 mirror、missing parent /
  `DOCUMENT_PARENT_SELF` / `DOCUMENT_PARENT_CYCLE`、FK 失败回滚 mirror 同步、缺失文件、
  workspace 他人 public mirror 同步、受限 KB 文件/父文档与 viewer 守卫。
- `internal/platform/redis/editlock/store_test.go`：真实 Redis（redistest 隔离前缀）验证 key/JSON/TTL、
  冲突读取、同用户 refresh/takeover、owner+user compare-and-delete、legacy 裸 userId 兼容、
  缺失/disabled fail-open；独立运行 `go test ./internal/platform/redis/editlock`。

### 20.4 已知差异 / 缺口

1. `ParseDocument` / `ParseFileContent` 使用 native `WorkerService.ParseDocument`（block 拼接为
   空行分隔文本），不传递基线 worker 的 `mode: document|file` 参数；`document` 模式的 `<page>`
   strip 与 cap 在 Go 侧执行，`file` 模式保留 pages；Rust worker 无法返回 pages，pages 仅在注入
   自定义 parser 时出现。
2. 解析失败时基线 `downloadFileToLocal` 在对象 NoSuchKey 时删除 `files` 行并抛 BAD_REQUEST；
   native 仅映射 `InvalidArgument "File not found"`，不删除文件元数据行；真实 S3 字节读取由
   `NewS3FileContentReaderFromEnv` 提供默认实现，未接真实对象存储集群测试。
3. 文档锁是 Redis 端口（`platform/redis/editlock`），无冻结 PG 表；真实部署需配置 `REDIS_URL`，
   否则按基线降级 unlocked；未接 edge/cmd 的共享 Redis 生命周期管理（默认 handler 构造独立 Manager，
   disabled/缺失时 fail-open），未发布 `lock.changed` 事件；`UploadService` 已由 edge 装配挂载。
4. transfer 未接 `businessFileTransferStorageCheck` 配额；未接 source `dropPageRooms`（无 room）；
4. KB 的 `TransferTo`/`CopyToWorkspace` 已预检目标 workspace 并映射 `NotFound`（§12.5 #9），
   文档 transfer 未做目标 workspace 预检、仍依赖 DB 错误映射；KB 配额检查为可注入端口（默认关闭，§12.5 #3）；
   均未接 source `dropPageRooms`（无 room）；未接 `copyDocumentToWorkspace`、
   file publish/setFileVisibility（见映射表）。
5. workspace scoped 权限中间件以 handler 内 `AssertWorkspaceScopedPermission` 实现（personal no-op），
   已由 edge API key scope 中间件统一执行（`internal/edge/middleware`）；文档分享能力沿用 §11 既有实现与已知差异。
6. `UpdateFile` 的 parent 解析与受限 KB 守卫按基线顺序执行（先存在性/权限，再父解析/子校验），
   但 `UpdateFile` 仍返回完整 `File`（基线 `{success:true}`）并允许空 patch 刷新 `updated_at`（既有差异）。

