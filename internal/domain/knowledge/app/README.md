# knowledge/app — 文档写入与分块编排（L3-11 knowledge app A + L3-14 knowledge app chunk）

本目录把基线 `apps/server/src/services/document/writeFlow.ts` 的文档创建 / 更新编排移植为 Go app 层。所有 DB、权限、知识库访问、协同 room、mention 通知依赖都通过本包端口注入，app 层自身不访问数据库、HTTP、Redis 或 store 实现。

基线事实来自只读基线 `/home/hardy/Workspace/LobeHub/lobehub`（`next`，LOBE-608 冻结 commit `5270b46b30a`），下文行号均对应基线该 commit。

## 1. 导出 API、类型与端口

### 1.1 编排函数（`write_flow.go`）

| 导出函数 | 对应基线 | 职责 |
| --- | --- | --- |
| `AssertCanCreateUnderParent(ctx, wctx, parentID) error` | `writeFlow.ts:44-57` | personal 或空 parent 直接通过；workspace 下校验父文档存在、属于当前 workspace、且不是他人的 private 文档（否则 `NOT_FOUND "Parent document not found"`），再拒绝受限知识库内容 |
| `AssertCanCreateInKnowledgeBase(ctx, wctx, knowledgeBaseID) error` | `writeFlow.ts:65-72` | personal 或 trim 后为空跳过；workspace 调用知识库可浏览检查，端口错误原样/映射传播 |
| `CreateDocumentFromInput(ctx, wctx, input) (CreateDocumentResult, error)` | `writeFlow.ts:150-184` | slug→id 父解析、父/知识库校验、`resolveDocumentWrite`、字符额度、写库、workspace 默认权限行回填 |
| `UpdateDocumentFromInput(ctx, wctx, input) (UpdateDocumentResult, error)` | `writeFlow.ts:192-266` | 受限知识库检查、按需读当前文档、仅 parent 变化时移动守卫（含 core 父守卫）、`resolveDocumentWrite`、room 更新、best-effort mention 扇出 |

所有函数把 `context.Context` 作为第一个参数，每调用传入；无包级可变状态，可并发调用（前提是注入端口自身并发安全、`DocumentWriteContext` 在调用期间不被修改）。`ctx` 为 `nil` 时视为 `context.Background()`。已取消/超时的 context 在执行端口调用前或关键步骤之间返回原始 `ctx.Err()`（`errors.Is(err, context.Canceled/DeadlineExceeded)` 为真，不包成 `*app.Error`）。

### 1.2 输入 / 输出类型（`types.go`）

- `Actor{UserID, WorkspaceID}`：调用者身份与租户范围。**身份只来自 `DocumentWriteContext.Actor`**（由入口从已验证认证上下文构造），输入类型不携带 user/workspace 字段。`WorkspaceID == ""` 表示 personal 模式（对应基线 `workspaceId` 为 `undefined/null`）。
- `DocumentWriteContext`：依赖集合 + Actor，等价基线 `DocumentWriteContext`（`writeFlow.ts:30-36`）。
- `CreateDocumentInput`：对齐基线 `writeFlow.ts:136-148`：`Content *string`、`EditorData *string`（序列化 JSON）、`FileType *string`、`KnowledgeBaseID string`、`Metadata map[string]any`、`ParentID string`、`Slug *string`、`Title string`、`Visibility *string`。
  - 未包含字段：`operationId`（基线 writeFlow 接口也没有，由 tRPC 路由层剥离后做 Work 登记）；`writeSource`（基线 `CreateDocumentInput` 没有，创建额度检查按 `user` 源执行）；`rawData`（`DocumentService.createDocument` 内部参数，不在 writeFlow 输入中）。
  - 可选字符串用指针区分“缺失”与空串；id 类字段用空串表示缺失（基线 `if (input.parentId)` / trim 后为空语义）。
- `CreateDocumentParams` / `CreateDocumentResult`：`DocumentWriter` 端口入参与返回。`CreateDocumentParams` 是父 slug 已解析、`resolveDocumentWrite` 后的结果；`CreateDocumentResult` 只投影写流/调用方用到的文档字段（完整 `DocumentItem` 由后续写入实现扩展）。
- `UpdateDocumentInput`：对齐基线 `writeFlow.ts:186-190` 与 `services/document/types.ts:65-99`。`ParentID OptionalString` 表达三态：
  - `Set == false`：字段缺失（不触碰 parent，不额外查当前文档）；
  - `Set == true, Value == nil`：显式 `null`（detach）；
  - `Set == true, Value != nil`：字符串 parent id。
- `OptionalString` 提供 `AbsentString()` / `NullString()` / `StringValue(s)` / `String()` / `IsNull()`。
- `UpdateDocumentParams`：传给 `RoomWriter` 的解析后参数（`Content`/`EditorData` 已由 core 解析，其余字段原样透传）。
- `UpdateDocumentResult`：对齐 `types.ts:100-113`（`ID`、`UpdatedAt`、`HistoryAppended`、`SavedAt *time.Time`、`AddedMentionUserIDs`）。
- `DocumentRecord`：`DocumentLookup` 读取的文档投影（`ID/ParentID/FileID/KnowledgeBaseID/FileType/Title/Visibility`，以及可选 `Content/EditorData`）；SQL NULL 的 `ParentID`/`FileID`/`KnowledgeBaseID` 用 `""` 表示。
- `ResourceMeta` / `ResourceType` / `SetAccessLevelParams` / `WorkspaceUsersPermissionsParams` / `CanViewDocumentContentParams` / `DocumentMentionParams`：端口参数类型。
- `DefaultDocumentAccessLevel = "edit"`：对应 `DEFAULT_RESOURCE_ACCESS_LEVELS.document`。

### 1.3 端口接口（`ports.go`）

| 端口 | 替代基线依赖 | 说明 |
| --- | --- | --- |
| `DocumentLookup` | `DocumentModel.findBySlug/findById/isAncestorOf` | `FindByID`、`FindBySlug` 未找到返回 `(nil, nil)`；`IsAncestorOf(ancestorID, nodeID)` 含自身、深度上限由实现保证（core/store 现有 `MaxParentWalkDepth=512`） |
| `DocumentWriter` | `DocumentService.createDocument` | 实现负责基线 service 内剩余职责：知识库存在性与 visibility 继承、KB mirror file、metadata 清洗、create 路径的 `assertValidDocumentParent`（见 §4）、落库 |
| `RoomWriter` | `updateDocumentThroughRoom` + `DocumentService.updateDocument` | 实现负责 edit lock、live room 投影/条件写、history、HTML 丢弃 editorData、update 字符额度、行更新 |
| `KnowledgeBaseAccess` | `assertKnowledgeBaseBrowsable` / `assertContentsNotInRestrictedKnowledgeBase` | `AssertKnowledgeBaseBrowsable`、`AssertContentsNotInRestrictedKnowledgeBase`；仅在 workspace + 非空 id 时调用 |
| `ResourceMetaReader` | `getResourceMeta` | 读取资源 creator/visibility/workspace；不存在返回 `(nil, nil)` |
| `ResourcePermissionWriter` | `ResourcePermissionModel.setAccessLevel` | 写入 workspace 级默认访问级别 |
| `WorkspacePermissionsReader` | `RbacModel.getWorkspaceUsersPermissions` | `RequireMembership=true` 的成员权限码 map；缺失成员键即无权限 |
| `DocumentContentAccessChecker` | `canViewDocumentContent` | mention 收件人可见性复核 |
| `DocumentMentionNotifier` | `notifyDocumentMention` | 单个收件人的 mention 通知写入 |
| `AfterResponseScheduler` | `scheduleAfterResponse.ts` 的 `after()` | 可选；提供时把 mention 工作延后到响应之后，`nil` 时立即执行（对应基线无 host 时的 fallback） |
| `core.MarkdownSnapshotBuilder` | `createMarkdownEditorSnapshot` | Markdown → Lexical snapshot；仅 Markdown 写入需要 |
| `core.DocumentCharLimitChecker` | `checkDocumentCharLimit` | 创建字符额度检查；`nil` 等价基线默认 `UnlimitedDocumentCharLimitChecker` |

### 1.4 错误类型（`errors.go`）

`*app.Error{kind, message, cause, data}`，`ErrorKind` 对齐基线 tRPC code：`BAD_REQUEST`、`NOT_FOUND`、`FORBIDDEN`、`UNAUTHORIZED`、`CONFLICT`、`PRECONDITION_FAILED`、`INTERNAL`。提供 `NewError` / `NewBadRequestError` / `NewNotFoundError` / `NewForbiddenError` / `NewUnauthenticatedError` / `NewConflictError` / `NewPreconditionFailedError` / `NewInternalError` 供端口实现返回基线语义错误；`Error.Unwrap()` 保留 cause，`Error.Data()` 返回结构化载荷（当前用于 `DocumentCharLimitErrorData`）。辅助函数：`AsError`、`ErrorKindOf`、`IsBadRequest/IsNotFound/IsForbidden/IsConflict/IsInternal`。

缺失必需端口的哨兵错误（均包在 `INTERNAL` app error 中，可用 `errors.Is` 检测）：`ErrDocumentWriteContextRequired`、`ErrDocumentLookupRequired`、`ErrDocumentWriterRequired`、`ErrRoomWriterRequired`、`ErrKnowledgeBaseAccessRequired`、`ErrResourceMetaReaderRequired`、`ErrResourcePermissionRequired`。

## 2. 基线 file:line 对照

| 本仓库 | 基线位置 | 语义 |
| --- | --- | --- |
| `types.go` `DocumentWriteContext` / `Actor` | `apps/server/src/services/document/writeFlow.ts:30-36` | 依赖集合 + userId/workspaceId |
| `write_flow.go` `AssertCanCreateUnderParent` | `writeFlow.ts:44-57` | workspace 父可见性（NOT_FOUND `Parent document not found`）+ 受限知识库检查 |
| `write_flow.go` `AssertCanCreateInKnowledgeBase` | `writeFlow.ts:65-72` | trim 知识库 id，workspace 可浏览检查 |
| `write_flow.go` `notifyMentionBestEffort` | `writeFlow.ts:80-135` | 收件人去重/排除 actor、meta/RBAC/canView 复核、通知、错误吞掉 |
| `types.go` `CreateDocumentInput` | `writeFlow.ts:136-148` | 创建输入字段 |
| `write_flow.go` `CreateDocumentFromInput` | `writeFlow.ts:150-184` | slug→id、校验、resolve、创建、默认权限回填 |
| `write_flow.go` 默认权限回填 | `writeFlow.ts:175-182`；`packages/database/src/schemas/resourcePermission.ts:64-72`；`packages/database/src/models/resourcePermission.ts:66-97` | workspace 且 visibility ≠ `private` 时写 `(document, id, edit, actor)` |
| `types.go` `UpdateDocumentInput` | `writeFlow.ts:186-190`；`apps/server/src/services/document/types.ts:65-99` | 更新输入（editorData 为序列化 JSON 字符串） |
| `write_flow.go` `UpdateDocumentFromInput` | `writeFlow.ts:192-266` | 更新编排 |
| `write_flow.go` `needsStoredDocument` | `writeFlow.ts:199-210` | content-only 写且缺少 fileType/title 时读取当前文档 |
| `write_flow.go` 移动守卫块 | `writeFlow.ts:212-239` | 仅 parent 真正变化时检查旧/新父并跑 `assertValidDocumentParent` |
| `write_flow.go` resolve 调用 | `writeFlow.ts:241-246`；`apps/server/src/services/document/editorData.ts:77-90` | `resolveDocumentWrite` 参数与回退 |
| `write_flow.go` room 更新 | `writeFlow.ts:246-253`；`apps/server/src/services/pageCollab/bodyWriter.ts:254-300` | `updateDocumentThroughRoom` |
| `write_flow.go` mention 触发 | `writeFlow.ts:255-264` | `workspaceId && addedMentionUserIds && savedAt` 条件与参数 |
| `write_flow.go` core 父守卫 | `apps/server/src/services/document/parentGuard.ts:57-79`；本仓库 `core/parent_guard.go` | `AssertValidDocumentParent` 自环/存在/同库/folder/祖先环 |
| `write_flow.go` 创建字符额度 | `apps/server/src/services/document/index.ts:208-215`；`apps/server/src/services/document/writeLimit.ts:41-64`；本仓库 `core/write_limit.go` | `AssertDocumentWriteWithinLimit`（source user，previous 0） |
| `write_flow.go` mention meta / permissions / view | `apps/server/src/services/resourcePermission/index.ts:93-116`；`packages/database/src/models/rbac.ts:131-159`；`apps/server/src/services/documentAccess/index.ts:14-31` | `getResourceMeta` / `getWorkspaceUsersPermissions` / `canViewDocumentContent` |
| `write_flow.go` KB access 语义 | `apps/server/src/services/knowledgeBaseAccess/index.ts:37-53,298-358` | 浏览权限与受限知识库拒绝（`Only knowledge base managers can view this document/this file`） |
| `write_flow.go` `after` 语义 | `apps/server/src/utils/scheduleAfterResponse.ts` | 可选 scheduler；未注入时立即执行 fallback |

## 3. 校验顺序、短路与错误映射

### 3.1 `CreateDocumentFromInput`

顺序（与基线一致；任一失败均不调用 `DocumentWriter`）：

1. context 已取消 → `ctx.Err()`；`wctx == nil` → `ErrDocumentWriteContextRequired`；`DocumentWriter == nil` → `ErrDocumentWriterRequired`；workspace 且 `ResourcePermissions == nil` → `ErrResourcePermissionRequired`（前置校验，避免已写库后无法回填权限行）。
2. `input.ParentID != ""` → `DocumentLookup.FindBySlug(parentID)`（需要 `Documents`，否则 `ErrDocumentLookupRequired`）；命中则 `resolvedParentID = doc.ID`，未命中保留原值作 id。
3. `AssertCanCreateUnderParent(resolvedParentID)`：
   - personal 或 parent 为空 → 直接通过；
   - workspace：`GetResourceMeta("document", parentID)`；`meta == nil` 或 `meta.WorkspaceID != actor.WorkspaceID` 或（`visibility == "private"` 且 `meta.UserID != actor.UserID`）→ `NOT_FOUND "Parent document not found"`；
   - 再调用 `KnowledgeBaseAccess.AssertContentsNotInRestrictedKnowledgeBase(actor, [parentID])`。
4. `AssertCanCreateInKnowledgeBase(input.KnowledgeBaseID)`：personal 或 trim 后为空跳过；workspace 调用 `AssertKnowledgeBaseBrowsable(trimmed)`，错误原样传播（端口返回 `*app.Error` 保留 kind/message；未类型化错误包成 `INTERNAL` 并保留 cause）。
5. 解析 `EditorData`（仅当指针非 nil 且非空串；空串等同缺失，匹配 JS truthy）；非法 JSON → `BAD_REQUEST "Invalid editorData JSON"`。
6. `core.ResolveDocumentWrite`（HTML 丢弃 editorData；合法 editorData 原样保留；无 content 或 folder 不生成；否则剥离与 title 重复的 H1 后调用 `SnapshotBuilder`）。
7. `core.AssertDocumentWriteWithinLimit`：`source=user`、`previousCharCount=0`、`charCount=MeasureDocumentCharCount(resolved.Content, resolved.EditorData)`；拒绝 → `BAD_REQUEST` + 基线格式化消息，`Data()` 为 `core.DocumentCharLimitErrorData`，`errors.As(err, *core.DocumentCharLimitError)` 可解。
8. 再检查 context 取消；调用 `DocumentWriter.CreateDocument`。
9. workspace 且 `created.Visibility != "private"`（空/null 也视为非 private）→ `ResourcePermissions.SetAccessLevel({workspace, document, created.ID, "edit", actor.UserID})`。
10. 返回 created 结果。

未在 app 层做的创建路径细节（归 `DocumentWriter`）：知识库存在性查询、visibility 继承、`assertValidDocumentParent`（created row 的 library/folder 规则）、KB mirror file、metadata 清理、写入前字符额度重复检查。`TestCreateDelegatesLibraryParentGuardToWriter` 用 fake writer 委托 core `AssertValidDocumentParent` 验证 `index.createParent.test.ts` 关键场景的错误传播与 `NOT_FOUND`/`OUTSIDE_KNOWLEDGE_BASE`/`NOT_FOLDER` 消息。

### 3.2 `UpdateDocumentFromInput`

顺序（与基线一致）：

1. context 取消检查；`wctx == nil`；`RoomWriter == nil` → `ErrRoomWriterRequired`（先于任何端口调用）。
2. `needsStoredDocument = input.Content != nil && editorDataString 为空/false && (input.FileType == nil || input.Title == nil)`（与 `writeFlow.ts:203-207` 完全一致）。
3. 受限知识库检查：`assertContentsNotInRestrictedKnowledgeBase([input.ID])`。personal 直接通过；workspace 需要 `KnowledgeBaseAccess`，否则 `ErrKnowledgeBaseAccessRequired`。
4. 若 `ParentID.Set` 或 `needsStoredDocument` → `Documents.FindByID(input.ID)`（需要 `Documents`，否则 `ErrDocumentLookupRequired`；未找到得到 `nil`）。
5. 若 `ParentID.Set` 且 parent 实际变化（当前 `""`/SQL NULL 与显式 `null` 相等；与任意字符串含 `""` 不等）：
   - 旧 parent 非空 → `AssertCanCreateUnderParent(old)`；
   - 新 parent 非空（字符串且非空）→ `AssertCanCreateUnderParent(new)`，随后 `core.AssertValidDocumentParent`：
     - `DocumentID = input.ID`
     - `FileBacked = current != nil && current.FileID != ""`
     - `KnowledgeBaseID = current.KnowledgeBaseID`（NULL 为 `""`）
     - `ParentID = new`
   - `core.DocumentParentError` 映射为 `BAD_REQUEST`，message 为拒绝码（`DOCUMENT_PARENT_SELF` / `NOT_FOUND` / `OUTSIDE_KNOWLEDGE_BASE` / `NOT_FOLDER` / `CYCLE`）。
   - 未变化的 parent **不查当前 parent 的 meta、不调用 core 父守卫**（仅为了读取当前文档调一次 `FindByID(input.ID)`）。
6. 解析 `EditorData`（同 create）；非法 JSON → `BAD_REQUEST "Invalid editorData JSON"`。
7. `core.ResolveDocumentWrite`：`fileType = input.FileType ?? current.FileType`、`title = input.Title ?? current.Title`（空字符串指针视为已提供，不回落）。
8. context 取消检查；调用 `RoomWriter.UpdateDocumentThroughRoom(input.ID, resolvedParams, actor)`；`Content`/`EditorData` 为 resolve 结果，其余字段原样透传（`ParentID` 保持三态）。
9. 若 `actor.WorkspaceID != ""`、`len(result.AddedMentionUserIDs) > 0`、`result.SavedAt != nil` → best-effort mention（见 3.3）。任何 mention 失败/端口缺失/panic 都不改变已成功的更新结果。

### 3.3 mention best-effort

1. 收件人 = 对 `AddedMentionUserIDs` 保序去重后排除 `actor.UserID`；为空直接返回。
2. 若 `ResourceMeta` / `WorkspacePermissions` / `DocumentContentAccess` / `MentionNotifier` 任一为 nil，安全跳过（不报错）。
3. 工作体（使用 `context.WithoutCancel(ctx)`，请求取消不打断通知）：
   - `GetResourceMeta("document", documentID)`，错误或 nil → 结束；
   - `GetWorkspaceUsersPermissions({RequireMembership:true, UserIDs: recipients, WorkspaceID})`，错误 → 结束；
   - 按收件人顺序：权限 map 无该用户 → 跳过；`CanViewDocumentContent` 为 false → 跳过；为 error → 结束本次扇出（错误吞掉）；为 true → 调用 `NotifyDocumentMention`，错误忽略并继续下一位。
4. `AfterResponseScheduler != nil` → `ScheduleAfterResponse(work)`（调用本身 panic 也会被吞掉）；否则立即执行 `work`。
5. 整个工作体 `recover()`，与基线 `after` 的 try/catch 异常隔离一致；结果始终返回。

### 3.4 错误映射表

| 来源 | app 结果 | 说明 |
| --- | --- | --- |
| context 取消/超时 | 原始 `ctx.Err()` | 不包 app.Error，可用 `errors.Is` |
| 端口返回 `*app.Error` | 原样返回 | 端口实现用构造器表达基线 FORBIDDEN/NOT_FOUND/CONFLICT/PRECONDITION_FAILED 等 |
| 端口返回 `*core.DocumentParentError` | `BAD_REQUEST`，message=拒绝码，cause 保留 | 兼容 writer/guard 直接返回 core 错误 |
| 端口返回 `*core.DocumentCharLimitError` | `BAD_REQUEST`，message=格式化消息，`Data`=结构化数据 | cause 保留，`errors.As` 可取到 core 错误 |
| 其它未类型化端口/解析错误 | `INTERNAL`，`Error()=="internal error"`，cause 保留 | 通过 `Unwrap` / `errors.Is/As` 获取根因 |
| `AssertCanCreateUnderParent` meta 不匹配 | `NOT_FOUND "Parent document not found"` | 对齐基线 `writeFlow.ts:50-54` |
| 非法 editorData JSON | `BAD_REQUEST "Invalid editorData JSON"` | 基线抛出 `SyntaxError` 未处理（会被 tRPC 归为内部错误）；Go 显式映射为参数错误 |
| 缺少必需端口 | `INTERNAL` 包装对应哨兵错误 | `errors.Is` 可判定 |
| 缺少可选 mention 端口 | 跳过，无错误 | best-effort 语义 |

### 3.5 短路 / 不写库保证

- 创建：parent 不可见、parent 受限、KB 不可浏览、editorData 非法、resolve 失败、额度拒绝、context 取消均在 `DocumentWriter.CreateDocument` 之前返回；workspace 缺少 `ResourcePermissions` 在入口即失败。
- 更新：受限文档、移动自环/祖先环/跨库/非 folder、非法 editorData、resolve 失败、context 取消均在 `RoomWriter.UpdateDocumentThroughRoom` 之前返回；parent 未变化不触发父级 meta/父守卫。
- mention：任何失败都不影响返回结果，且延迟模式下更新先返回。

## 4. 与 core / 未来 store 写入的关系

- 直接复用 `core.ResolveDocumentWrite`、`core.MeasureDocumentCharCount`、`core.AssertDocumentWriteWithinLimit`、`core.AssertValidDocumentParent`、`core.DocumentParentError`、`core.DocumentCharLimitError`，不复制规则。
- `core.DocumentLookup` 由本包内部适配到 app 的 `DocumentLookup`（`coreDocumentLookup`），字段映射 `ID/FileType/KnowledgeBaseID`，`IsAncestorOf` 透传。
- 后续 `store` 写入（LOBE-687 knowledge store C）实现 `DocumentWriter` / `RoomWriter` / `DocumentLookup`：
  - `DocumentWriter` 内部应实现 create 路径的 `assertValidDocumentParent`、KB visibility 继承、KB mirror file、metadata 清洗与行插入（基线 `DocumentService.createDocument`，`index.createParent.test.ts` 场景）；
  - `RoomWriter` 内部实现 `updateDocumentThroughRoom` 的 room 路由 / 行写、edit lock、history、HTML editorData 清理、update 字符额度（`index.ts:818-828`）；
  - 权限/知识库/mention 端口由 identity store 与知识库/通知适配实现。
- 真实 PG / RBAC / collab room / S3 / mention 服务 / API 路由 / DB 写入实现均不在本任务范围（见 §6）。

## 5. 测试矩阵与门禁

全部测试离线、无 `t.Skip`、无 sleep/网络，使用线程安全 fake 端口记录调用顺序与参数。

| 文件 | 覆盖 |
| --- | --- |
| `create_test.go` | `writeFlow.test.ts` 创建 3 场景（slug 父、id 父、workspace 不可见父写前拒绝）；workspace 父可见性矩阵（缺失/他租户/自有 private/public/null）；受限知识库父拒绝；KB 可浏览失败/成功/trim/personal 跳过/空 id 跳过；断言先于 editorData 解析的顺序；非法 JSON、空串、合法 JSON 解码、HTML 丢弃 editorData、folder 跳过 snapshot；字符额度拒绝（消息/结构化 Data/cause、workspace id 透传、allowed、checker 错误、nil checker、空内容跳过）；缺失端口/ nil context 防护；context 预取消与流程中取消；端口错误映射与身份只来自 Actor；`createParent.test.ts` 四场景（folder 成功、缺失父、跨库父、page 作 library 父）经 writer 委托 core 守卫 |
| `update_test.go` | `writeFlow.test.ts` 移动 4 场景（自环拒绝、后代环拒绝含 `IsAncestorOf` 参数、上传文件 page 移入 library folder、unchanged parent 只查一次）；workspace unchanged parent 不查父 meta；显式 null detach（personal/workspace）；parent 缺失不查当前文档；workspace A→B 移动完整顺序（旧父、新父、core 守卫）；null→null unchanged；content+fileType+title 不查当前文档；content-only 回退当前 fileType/title；editorData 字符串跳过当前文档查询；HTML fileType 丢弃 editorData；editorData-only 不查当前文档；content+editorData 共存；非法 JSON 与受限检查顺序；snapshot 失败；`UpdateDocumentParams` 全字段透传；room 错误（typed CONFLICT/PRECONDITION/FORBIDDEN 保留、generic INTERNAL、context、core parent error→BAD_REQUEST）；nil 端口/输入防护；context 预取消/三处流程中取消；受限与身份来自 Actor；结果原样返回；旧 parent 可见性检查 |
| `mention_test.go` | 完整扇出（去重、排除 actor、权限 map、canView、通知参数与顺序）；仅 actor/缺 savedAt/空 mentions/个人模式跳过；任一 mention 端口 nil 安全跳过；meta 错误/缺失、permissions 错误、canView 错误/拒绝、权限 map 缺人、notifier 错误忽略且继续；`AfterResponseScheduler` 延迟且取消原请求 ctx 后仍执行；scheduler panic 不影响结果；nil meta 安全 |
| `assert_test.go` | 两个导出 Assert 函数直接单测：nil wctx、personal/空 id 短路、context 取消、NOT_FOUND 消息、受限错误传播、trim、nil 端口、generic 端口错误 |
| `concurrency_test.go` | 双 goroutine 各自独立上下文循环创建/更新验证结果、actor、params 不串扰；共享 `DocumentWriteContext` 多 goroutine 调用不修改上下文；输入对象不被修改 |
| `fakes_test.go` | 线程安全 fake 端口、调用记录器、测试环境构造、core lookup 适配 |

门禁命令：

```bash
gofmt -l internal/domain/knowledge/app
go test -timeout 300s -count=1 ./internal/domain/knowledge/... ./internal/kernel/...
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 9. L3 User Memory app service（`user_memory_service.go`）

- `UserMemoryRepository` 是 store port；`UserMemoryService` 按请求绑定 `Actor`，统一做 layer/state 归一、分页 1..100、sort/order 白名单、非空 ID、persona personal scope 校验。
- `GetMemoryExtractionTask` 在 app 层归一化 metadata（`progress.completedTopics/totalTopics`、`range`、`source`、`control`），按 5 分钟/topic 预算判断超时并调用 `UpdateMemoryExtractionTask` 写 `TaskTimeout`；UUID 校验在 app 层完成。
- `RequestMemoryFromChatTopic` 校验日期区间后返回 `ErrorKindUnimplemented`（API 映射 `CodeUnimplemented`）；workflow/River 不在当前范围。
- `RestorePersonaVersion` 把 `ErrPersonaVersionNotFound` 映射为 `NotFound`（message 对齐基线 “Persona version was not found”），`ErrPersonaSnapshotMissing` 映射为 `PreconditionFailed`（“Persona version snapshot is unavailable”）。
- 真实 PG 行为由 `api/user_memory_*_test.go` 端到端覆盖；纯规则由 `core/user_memory_test.go` 覆盖。

## 6. 限制与已知差距

- **不包含真实 I/O 实现**：DB/Postgres 写入、真实权限/RBAC/`getResourceMeta`/`setAccessLevel`/`canViewDocumentContent`、知识库受限查询、协同 room（`updateDocumentThroughRoom`）、S3/KB mirror file、mention 通知服务、API/ConnectRPC 路由、proto/生成代码均未包含；本包只定义端口与编排。
- **update 字符额度与 HTML editorData 清理**：基线在 `DocumentService.updateDocument`（`index.ts:818-828`、HTML 判断）中执行；本包更新编排不重复计算/查询，交由 `RoomWriter` 实现，`core.AssertDocumentWriteWithinLimit` 与 `core.MeasureDocumentCharCount` 可直接复用。因此 `DocumentRecord.Content/EditorData` 当前仅供未来扩展/测试，更新流程不读取。
- **create 父守卫归属**：基线 `createDocumentFromInput` 不调用 `assertValidDocumentParent`，由 `DocumentService.createDocument` 在 `DocumentWriter` 端口之后执行；`createParent.test.ts` 场景在本包通过 fake writer 委托 core 守卫测试错误传播与写前拒绝，真实 store 实现需在 `DocumentWriter` 中接入 core。
- **create 字符额度**：本包在 resolve 后、writer 前执行，`source` 固定 `user`（基线 `CreateDocumentInput` 无 `writeSource` 字段）；`DocumentWriter` 若再次检查应为幂等或跳过。
- **after 语义**：`AfterResponseScheduler` 注入时延迟执行，未注入时立即执行（对应基线无 host fallback，非请求范围内排队）；延迟工作使用 `context.WithoutCancel(ctx)`，不继承请求取消。无法在纯 app 层复刻 Node `after()` 的进程 drain/`waitUntil` 存活保证，由宿主 scheduler 实现负责。
- **mention 扇出并发**：基线 `pMap(..., {concurrency:5})` 并发发送；Go 实现按收件人顺序串行，单收件人 notifier 错误忽略后继续，而基线 pMap 任一 rejection 会结束该批 `await`（外层 catch 记录日志）。权限/可见性复核顺序、收件人过滤与错误吞掉语义一致；真实通知服务与日志不在本包。
- **JSON 解析错误映射**：基线 `JSON.parse` 抛 `SyntaxError`（tRPC 未捕获通常表现为内部错误）；Go 显式返回 `BAD_REQUEST "Invalid editorData JSON"` 并保留 cause，见 §3.4。
- **字符串 trim**：`AssertCanCreateInKnowledgeBase` 使用 Go `strings.TrimSpace`，与 JS `String.prototype.trim` 的 Unicode 空白集合存在极少数码点差异（如 BOM U+FEFF）。
- **`CreateDocumentResult` 字段子集**：未包含完整 `DocumentItem`（如 createdAt/updatedAt 之外的时间戳由 writer 填充；结果类型已有 `CreatedAt/UpdatedAt` 字段但允许零值）。
- **顶层 `knowledge/ports.go`**：本任务只改 `internal/domain/knowledge/app/**`，未在顶层做跨域 re-export；后续需要跨域调用时再统一导出。


## 7. L3-14 knowledge app chunk（ContentChunk 规则与 ChunkService 编排）

本任务在不修改 `write_flow.go` 行为的前提下，把基线 `apps/server/src/modules/ContentChunk` 与 `apps/server/src/services/chunk/index.ts` 移植为纯逻辑 + 可注入端口编排。

### 7.1 文件与导出 API

| 本仓库文件 | 导出 API | 职责 |
| --- | --- | --- |
| `core/chunking.go` | `ChunkingService`（`unstructured` / `doc2x` / `default`）、`ChunkingRules`、`ParseChunkingRules`、`ResolveChunkingServices` | `FILE_TYPE_CHUNKING_RULES` 解析与 MIME→扩展名路由（纯逻辑） |
| `core/chunking.go` | `ChunkingLoaderType`、`IsChunkingSupported`、`IsChunkingUnsupported`、`ChunkingLoaderType*` 常量 | `getChunkingLoaderType` 的格式判断（扩展名注册表）与 MIME 兜底 |
| `core/chunking.go` | `MaxFileParseSize`、`FileParseSizeLimitErrorMessage`、`DocumentChunk`、`NewChunkItem`、`UnstructuredChunkItem`、`ChunkResult`、`ChunkItemTypeDocumentChunk`、`MapDocumentChunks` | 基线常量、worker 分块映射 `{id,index,metadata,text,type:'DocumentChunk'}` |
| `core/chunking.go` | `FileParseErrorCode` + 常量、`FileParseError`、`FileParseBudgetReason` + 常量、`FileParseBudgetError`、`IsSharedLimitFailure` | 解析错误类型与 `isSharedLimitFailure`（cause 深度 5、共享限制判定） |
| `app/chunk_content.go` | `ContentChunk`、`NewContentChunk(rulesStr, worker)`、`(*ContentChunk).ChunkContent` | 规则解析、doc2x 占位、default/unstructured 路由、共享限制短路、最后服务比较、fallback default |
| `app/chunk_service.go` | `ChunkService`、`NewChunkService(config)`、`(*ChunkService).ChunkContent`、`AsyncEmbeddingFileChunks`、`AsyncParseFileToChunks` | 文件/异步任务读写编排 + 触发语义 |
| `app/chunk_types.go` | `AsyncTaskStatus` / `AsyncTaskType` / `AsyncTaskErrorType` 枚举、`AsyncTaskError`、`NewAsyncTaskError`、`AsyncTaskRecord`、`AsyncTaskCreateParams`、`AsyncTaskUpdateParams`、`ChunkFileRecord`、`ChunkFileUpdate`、`ChunkContentParams`、触发参数、`ChunkServiceConfig`、`TaskTriggerErrorMessage`、`ChunkResult`/`NewChunkItem` 别名 | 与基线 asyncTask / file / chunk 类型对齐的导出类型 |
| `app/chunk_ports.go` | `ChunkFileStore`、`AsyncTaskStore`、`AsyncTaskTrigger`、`ContentChunkWorker`（+ Func）、`ContentChunker`（+ Func） | 全部 I/O 端口 |
| `app/chunk_errors.go` | `ErrChunkFileStoreRequired`、`ErrAsyncTaskStoreRequired`、`ErrAsyncTaskTriggerRequired`、`ErrContentChunkerRequired`、`ErrContentChunkWorkerRequired` | 缺依赖哨兵错误（包在 INTERNAL `*app.Error` 中，`errors.Is` 可检测） |

`NewChunkService` 接收 `ChunkServiceConfig{UserID, WorkspaceID, Files, AsyncTasks, Chunker, Trigger}`；`NewContentChunk` 接收 `FILE_TYPE_CHUNKING_RULES` 字符串（等价基线构造时读取 `knowledgeEnv.FILE_TYPE_CHUNKING_RULES || ''`）和 worker 端口。调用方需在配置构造实现时按基线 `FileModel/AsyncTaskModel(serverDB, userId, workspaceId)` 的 scope 绑定端口；`UserID` / `WorkspaceID` 同时原样进入触发参数（对应 `createAsyncCaller({ userId })` 与 `{ fileId, taskId, workspaceId }`）。

### 7.2 基线 file:line 对照

| 本仓库 | 基线位置 | 语义 |
| --- | --- | --- |
| `core/chunking.go` `ParseChunkingRules` | `apps/server/src/modules/ContentChunk/rules.ts:3-23` | `;` 分规则、`=` 取前两段、跳过空 fileType/services、fileType 小写、service trim+小写+白名单过滤、保留重复与空结果 |
| `core/chunking.go` `ResolveChunkingServices` | `apps/server/src/modules/ContentChunk/index.ts:28-31` | 取 MIME 最后一个 `/` 段小写查表；未知 key fallback `['default']`；命中空列表返回空（JS 空数组为 truthy） |
| `core/chunking.go` `ChunkingLoaderType` | `src/libs/document-loaders/loaderType.ts:12-44` | 取 `/` 或 `\` 最后段；`lastIndexOf('.') <= 0` 无 loader；switch 映射 + `SUPPORTED_LANGUAGES` → `code` + `SUPPORT_TEXT_LIST` → `text` |
| `core/chunking.go` `IsChunkingSupported` / `IsChunkingUnsupported` | `src/libs/document-loaders/loaderType.ts:50-60`；`packages/utils/src/isChunkingUnsupported.ts:1-6` | 有非空文件名时只看扩展名注册表，否则按 `image`/`video`/`audio` MIME 前缀 |
| `core/chunking.go` `MapDocumentChunks` | `apps/server/src/modules/ContentChunk/index.ts:67-81` | worker 输出映射为 `{id,index,metadata,text,type:'DocumentChunk'}`，顺序保序、index 为位置 |
| `core/chunking.go` `IsSharedLimitFailure` / 错误类型 | `apps/server/src/services/fileParse/failure.ts:8-14,48-67`；`errors.ts`；`packages/file-loaders/src/fileParseBudget.ts` | 沿 cause 最多 5 层找首个 parse 错误；budget `sheet-xml/zip-entries/zip-expansion/zip-input` 与 `INPUT_TOO_LARGE` 为共享限制；`sheet-cells` 及其他 code 不是 |
| `core/chunking.go` 常量 | `packages/const/src/file.ts:26-28` | `MAX_FILE_PARSE_SIZE = 64*1024*1024`；错误消息逐字一致 |
| `app/chunk_content.go` `ContentChunk.ChunkContent` | `apps/server/src/modules/ContentChunk/index.ts:33-61` | 按服务列表顺序：`doc2x` 占位继续；其余走 default；共享限制立即抛出；`service === services.at(-1)`（按值比较）抛错；否则下一服务；循环结束 fallback default |
| `app/chunk_service.go` `ChunkContent` | `apps/server/src/services/chunk/index.ts:33-35` | 委托 ContentChunk 端口，错误原样透传 |
| `app/chunk_service.go` `AsyncEmbeddingFileChunks` | `apps/server/src/services/chunk/index.ts:37-83` | 文件缺失返回无任务；创建 `Pending/embedding` task → 更新 `embeddingTaskId` → 触发 `file.embeddingChunks`；触发失败先查 task，`status===error` 保留原错误，否则更新为 `TaskTriggerError` + 基线提示；返回 task id |
| `app/chunk_service.go` `AsyncParseFileToChunks` | `apps/server/src/services/chunk/index.ts:88-144` | 文件缺失返回无任务；`skipExist && chunkTaskId` 跳过；无 chunking loader 不建任务；创建 `Error/Processing + chunk` task → 更新 `chunkTaskId`；`size > MAX` 更新 `FileTooLargeToParse` + 消息并返回；否则触发 `file.parseFileToChunks`，触发失败更新 `TaskTriggerError` + 基线提示；返回 task id |
| `app/chunk_types.go` 枚举/错误结构 | `packages/types/src/asyncTask.ts`；`packages/database/src/schemas/asyncTask.ts`；`packages/database/src/models/file.ts:556-570,718-722` | `AsyncTaskError{name, body:{detail}}`、状态/类型枚举、`ChunkFileRecord` 投影（chunkTaskId/embeddingTaskId 的 NULL 用 `""`） |

### 7.3 端口语义

| 端口 | 替代基线依赖 | 语义 |
| --- | --- | --- |
| `ChunkFileStore.FindByID` | `FileModel.findById(fileId)` | 返回调用方 scope 内的文件；不存在/不可见返回 `(nil, nil)`（基线 `undefined`）；错误原样传播 |
| `ChunkFileStore.Update` | `FileModel.update(fileId, value)` | 非 nil 指针字段写入：`EmbeddingTaskID` 或 `ChunkTaskID`；实现负责 updatedAt 与 scope |
| `AsyncTaskStore.Create` | `AsyncTaskModel.create({type,status,...})` | 返回新 task id；实现按 userId/workspaceId 写入并生成 uuid；本服务只传 `Status/Type`，其余字段为零值 |
| `AsyncTaskStore.FindByID` | `AsyncTaskModel.findById(taskId)` | 仅 embedding 触发失败分支调用；不存在返回 `(nil, nil)` |
| `AsyncTaskStore.Update` | `AsyncTaskModel.update(taskId, partial)` | 非 nil 的 `Status`/`Error`/`Metadata` 写入；`Error` 序列化为 `{name, body:{detail}}`，`Metadata` 替换 jsonb 对象（LOBE-777 用于记录非致命 document parse warning） |
| `AsyncTaskTrigger.TriggerEmbeddingChunks` / `TriggerParseFileToChunks` | 动态 `createAsyncCaller({userId})` + `file.embeddingChunks` / `file.parseFileToChunks` | 返回 nil 表示 procedure 接受；返回 error 表示基线被 catch 的 rejection（含异步 procedure 内业务中间件已把 task 标为 Error 后 reject 的情况）。实现绑定调用者 user scope，参数携带 `FileID/TaskID/WorkspaceID/UserID` |
| `ContentChunkWorker.ChunkContentInWorker` | `chunkContentInWorker(filename, content)` | 返回 worker 分块结果；错误可为 `core.FileParseError` / `core.FileParseBudgetError`（或包装它们）触发共享限制短路 |
| `ContentChunker.ChunkContent` | `ContentChunk.chunkContent(params)` | `*app.ContentChunk` 已实现；测试或上层可直接注入 fake；`ChunkService.ChunkContent` 原样委托并保留错误身份 |

### 7.4 执行顺序、短路与错误语义

- `AsyncEmbeddingFileChunks`: `FindByID` → (`nil` 直接返回 `(nil,nil)`) → `AsyncTaskStore.Create(Pending, embedding)` → `Files.Update(embeddingTaskId)` → `TriggerEmbeddingChunks` → 成功返回 task id；失败 → `AsyncTasks.FindByID`（若返回 nil 或 status 非 error 则 `Update(status=error, error=TaskTriggerError + TaskTriggerErrorMessage)`；若 status=error 则保留错误并直接返回 task id），全程端口错误原样返回。
- `AsyncParseFileToChunks`: `FindByID` → (`nil` 返回 `(nil,nil)`) → `skipExist && ChunkTaskID!=""` 返回 `(nil,nil)` → `core.ChunkingLoaderType(Name)==""` 返回 `(nil,nil)` → `Create(size>limit ? Error : Processing, chunk)` → `Files.Update(chunkTaskId)` → 若 `size > MaxFileParseSize`：`Update(Error, FileTooLargeToParse + FileParseSizeLimitErrorMessage)` 并返回 task id（不触发）→ 否则 `TriggerParseFileToChunks`，失败则 `Update(Error, TaskTriggerError + TaskTriggerErrorMessage)`（不查 task、即使已是 Error 也覆盖，基线 catch 语义）→ 返回 task id。边界 `size == MaxFileParseSize` 仍走 Processing。
- 端口错误与 `context.Context` 取消错误均原样传播（与基线未捕获异常一致），不包装为 `*app.Error`；仅缺失依赖/配置错误返回包着哨兵的 INTERNAL `*app.Error`。`ctx == nil` 视为 `context.Background()`；进入端口前检查 `ctx.Err()`。
- `ContentChunk.ChunkContent`: 规则列表为空（如命中全非法 service 的规则）时循环不执行并走 fallback default；`doc2x` 是占位，不调用 worker；`unstructured` 与 `default` 都走 worker-backed default 路径；错误时先判 `core.IsSharedLimitFailure` 立即抛出，再按 `service == services[len-1]` 的值比较决定抛出或继续；循环结束仍 fallback default。

### 7.5 与基线的差异 / 未实现项

1. **parse 触发失败的处理时机**：基线 `asyncParseFileToChunks` 对 `parseFileToChunks` 是 fire-and-forget（`.catch()` 不 await，立即返回 task id）。Go 端口 `TriggerParseFileToChunks` 同步返回 error，app 在更新 task 后返回 task id；最终状态一致（TaskTriggerError），差异是调用返回前 task 更新已完成（便于确定性测试）。embedding 触发基线本来 await，行为一致。
2. **日志**：基线两个 catch 分支调用 `console.error`；app 层无日志端口，不输出日志（由上层在端口实现或调用方记录）。
3. **`AsyncTaskError` body 字段子集**：只建模 `detail`；`AsyncTaskErrorBody` 的 `extractErrors/persistErrors/...` 未建模（本流程只写 `detail`）。枚举值完整保留。
4. **`ContentChunk` 规则来源**：基线构造时读 `knowledgeEnv.FILE_TYPE_CHUNKING_RULES`；Go 通过 `NewContentChunk(rulesStr, worker)` 显式注入，app 层不读 env。`canUseUnstructured()` 与 `mode` 字段在基线当前实现中未被使用，Go 保留 `Mode` 字段但不参与路由。
5. **worker 结果类型**：`core.DocumentChunk` 的 `ID` 为 `string`（基线 `id?: string`）；缺省空串在 JSON 输出中因 `NewChunkItem.ID` 的 `omitempty` 省略。`metadata` 原样透传（nil 不补空对象）。
6. **未实现真实装配**：不包含 DB/Postgres FileModel/AsyncTaskModel、真实 async router / queue / worker 调用、`ContentChunkWorker` 的 Rust lobe-parse worker 适配、embedding 向量存储/检索、`ChunkModel` 写 chunks、HTTP/tRPC/ConnectRPC 路由、proto/生成代码；本包只提供端口与编排。
7. **`AsyncTaskUpdateParams` 为部分更新**：支持 `Status`/`Error` 指针字段与可选 `Metadata` map（LOBE-777 扩展，用于记录 `documentParseError`）；基线 `Partial<AsyncTaskSelectItem>` 的其他列（duration 等）未建模。
8. **`ChunkServiceConfig.UserID` / `WorkspaceID`**：端口实现需自行按 scope 构造；`UserID` 仅透传到触发参数（对应 `createAsyncCaller({userId})`），File/AsyncTask 端口的 userId/workspaceId 过滤由适配器负责。`WorkspaceID == ""` 代表基线 `undefined`（personal scope）。

### 7.6 测试覆盖与门禁

离线 fake 测试（无 sleep/网络/DB）：

- `core/chunking_test.go`：基线 `rules.test.ts` 全部 8 组 + 额外畸形规则；`ResolveChunkingServices` 大小写/多斜杠/空规则/不修改输入；`ChunkingLoaderType` 基线用例 + 路径/大小写/语言与文本优先级；`IsChunkingSupported` 基线用例；`MapDocumentChunks` 顺序/index/type/metadata/空结果；`IsSharedLimitFailure` 共享与非共享 code、budget reason、包装链与 5 层深度上限、首个识别错误决定；常量与错误消息/retryable。
- `core/exported_api_test.go`（`package core_test`）：从外部包调用导出 API。
- `app/chunk_content_test.go`：默认路由与映射、顺序/metadata、空结果、扩展名/多斜杠/空规则/doc2x 占位/fallback、单服务抛错、共享限制短路（INPUT_TOO_LARGE、zip-expansion）、非共享错误重试下一服务、末服务抛错、`service === at(-1)` 按值比较、default+doc2x fallback、context 取消、nil ctx、nil worker 配置错误。
- `app/chunk_service_test.go`：`chunkContent` 委托与错误透传；embedding 缺失文件/成功顺序与参数/workspace 透传/触发失败 TaskTriggerError/业务已标 Error 保留/查询或更新失败/端口错误/缺依赖/context 取消与 nil ctx；parse 缺失文件/无 loader（dwg、png）/skipExist 命中与未命中/skipExist=false 强制重建/超大文件 Error task + 文件 taskId + FileTooLargeToParse/边界等于上限仍 Processing/成功顺序与参数/workspace 透传/触发失败 TaskTriggerError（即使 task 已 Error 也覆盖）/端口与更新错误/缺依赖/context 取消与 nil ctx。

验证命令：

```bash
go test -count=1 ./internal/domain/knowledge/...
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 8. L3-28 knowledge app search（KnowledgeBaseSearchService + fileEmbeddingModel 编排）

本任务在不修改既有 writeFlow / chunk 行为的前提下，把基线 `apps/server/src/services/knowledgeBase/index.ts` 的 `KnowledgeBaseSearchService`（`semanticSearchForChat`、`getFileContents`）与 `fileEmbeddingModel.ts` 的 `resolveFileEmbeddingModel` 移植为纯编排 + 可注入端口。全部数据库、权限、向量/BM25、embedding provider、文件解析与配置读取都经端口注入；app 层不访问 DB、HTTP、Redis、store 或全局 env。

### 8.1 文件与导出 API

| 文件 | 导出 API | 职责 |
| --- | --- | --- |
| `search_types.go` | `KnowledgeBaseSearchServiceConfig` 之外的结果/输入/配置类型：`SemanticSearchInput`、`ChatSemanticSearchChunk`、`FileSearchResult`/`FileSearchResultChunk`、`FtsSearchKnowledgeBaseDocumentHit`、`SemanticSearchForChatResult`、`SemanticSearchErrors`、`SemanticSearchRejections`、`FileContentResult`、`GetFileContentsOptions`、`UsableKnowledgeBaseResolver`、`SearchScope`、`SearchDocumentRecord`、`SearchFileRecord`、`ParsedFileDocument`、`FilesConfigItem`/`FilesConfig`、`UserSettings`/`UserSystemAgentSettings` | 基线类型投影；常量 `DefaultSemanticSearchTopK=20`、`EmbeddingDimensions=1024`、`RequestTriggerSemanticSearch="semantic_search"`、`KnowledgeBaseFTSUsage="knowledge_base"`、`SearchQueryEmbeddingMaxChars=8000`、`DefaultFileEmbeddingModel="text-embedding-3-small"`、`DefaultFileEmbeddingProvider="openai"`、`CustomDocumentFileType="custom/document"`、`DefaultFileEmbeddingModelItem` |
| `search_ports.go` | `SearchKnowledgeBaseFileStore`、`SemanticChunkSearcher`、`KnowledgeBaseDocumentSearcher`、`SearchEmbeddingGenerator`、`SearchDocumentStore`、`SearchFileStore`、`SearchFileParser`、`SearchAccessChecker`、`EnterpriseContentScopeResolver`、`UserSettingsReader`、`DeploymentFilesConfigReader` 及参数类型 | 全部 I/O 端口 |
| `file_embedding_model.go` | `FileEmbeddingModelDependencies`、`ResolveFileEmbeddingModel(ctx, deps, userID, workspaceID)`；方法 `(*KnowledgeBaseSearchService).ResolveFileEmbeddingModel(ctx, userID, workspaceID)` | 嵌入模型选择与回退 |
| `search_service.go` | `KnowledgeBaseSearchServiceConfig`、`NewKnowledgeBaseSearchService(config)`、`(*KnowledgeBaseSearchService).SemanticSearchForChat(ctx, input)`、`groupAndRankFiles`（内部）、UTF-16/查询截断 helpers | 双路径检索编排、结果映射与文件聚合排序 |
| `search_content.go` | `(*KnowledgeBaseSearchService).GetFileContents(ctx, ids, options...)`、`readScopedContents`、`readDocumentContent`、`readFileContent`、`isFileBackedPlaceholder`、`readOriginalCharCount` | 文件/文档内容读取、访问校验、企业作用域与错误条目 |
| `search_errors.go` | 缺端口/空 embedding 响应哨兵错误（包在 INTERNAL `*app.Error` 中，`errors.Is` 可检测；`ErrEmptyEmbeddingResponse` 作为路径错误原样保留） | 配置与错误语义 |

所有方法接受 `context.Context` 作为第一个参数并传入每次端口调用；`nil` context 视为 `context.Background()`；入口及关键步骤前检查 `ctx.Err()`，已取消/超时返回原始 `ctx.Err()`（不包成 `*app.Error`）。service 不可变，`GetFileContents` 通过浅拷贝派生不同 owner/workspace scope 的子 service，不修改自身，可并发调用（端口需并发安全）。

### 8.2 基线 file:line 对照

| 本仓库 | 基线位置 | 语义 |
| --- | --- | --- |
| `file_embedding_model.go` `ResolveFileEmbeddingModel` | `apps/server/src/services/knowledgeBase/fileEmbeddingModel.ts:12-38`；`packages/database/src/utils/workspace.ts:136-140` | workspace 经 `normalizeWorkspaceId`（trim 后为空=personal）；personal 读 `UserSettings.SystemAgent.FileEmbedding`，`model` 与 `provider` 均非空才命中且不读部署配置；否则读 `getServerDefaultFilesConfig().embeddingModel`；缺失回退 `DEFAULT_FILE_EMBEDDING_MODEL_ITEM`；workspace 统一读部署默认；端口错误传播 |
| `search_service.go` `SemanticSearchForChat` | `apps/server/src/services/knowledgeBase/index.ts:137-238` | `Promise.allSettled([vectorPath, bm25Path])` 并发；`topK = input.topK ?? 20`；`knowledgeIds ?? []`；仅一条路径失败仍返回另一条；`errors`/`rejections` 仅失败时存在；`totalResults = chunks.length + documents.length` |
| `search_service.go` `vectorPath` | `knowledgeBase/index.ts:143-186` | 解析 embedding 模型 → 初始化 runtime/embedding → 查询截断 8000 → `embeddings({dimensions:1024,input,model},{metadata:{trigger:'semantic_search'},user})` → `knowledgeIds` 非空时按 caller/workspace 展开 `knowledge_base_files`（结果在前、`input.fileIds` 在后）→ `chunkModel.semanticSearchForChat({embedding: embeddings[0],fileIds,query,topK})` |
| `search_service.go` `bm25Path` | `knowledgeBase/index.ts:189-205` | `knowledgeIds` 为空直接返回 `[]` 且不创建 FTS repo；否则以 `callerAgentVisibility`、`usage:'knowledge_base'`、`userId`、`workspaceId` 调 `searchKnowledgeBaseDocuments(query, knowledgeIds, topK)` |
| `search_service.go` `groupAndRankFiles` | `knowledgeBase/index.ts:58-90` | 按 `fileId || 'unknown'` 分组（首次出现顺序），`fileName || 'File <fileId>'`；每组 `topChunks` 按 similarity 降序稳定排序，取前 3，`relevanceScore` 为这前 3 的均值；文件按 `relevanceScore` 降序稳定排序后 `slice(0, topK)`；无相似度阈值、无跨 chunk 去重；`chunks` 原样透传（不被 topK 截断） |
| `search_content.go` `GetFileContents` | `knowledgeBase/index.ts:24-37,240-296` | 批量先校验：workspace 下 `assertContentsNotInRestrictedKnowledgeBase`（actor userId=`askerId ?? userId`，带 optional `resolveUsableKnowledgeBaseIds`）→ `resolveEnterpriseContentScopes`（actor userId=`askerId`，workspace 同请求）→ 有 scopes 时逐项读；否则 `askerId && askerId !== userId` 切到 asker scope 读同 workspace；否则当前 scope 读 |
| `search_content.go` `readScopedContents` | `knowledgeBase/index.ts:301-368` | 先对 batch 内 `docs_*` 一次性 `AgentDocumentModel.listRevokedFromAllAgents(docIds)`；逐项：`docs_*` 走 `documentModel.findById`，其余走文件读取；顺序保持输入顺序 |
| `search_content.go` `readDocumentContent` | `knowledgeBase/index.ts:312-343` | 文档缺失或 revoked → `{content:"", error:"Document not found", fileId:id, filename:"Unknown document <id>"}`；`isFileBackedPlaceholder` 时改用 backing `fileId` 读取（filename 优先 `title || filename`，resultId 保持 `docs_*` id）；普通文档内容为 `content ?? ''`，filename 回退 `title || filename || "Untitled"`，返回 metadata / originalCharCount / preview / totalCharCount / totalLineCount |
| `search_content.go` `readFileContent` | `knowledgeBase/index.ts:375-403` | `fileModel.findById` 缺失 → `{content:"", error:"File not found", fileId:resultId, filename: filename ?? "Unknown file <resultId>"}`；`documentModel.findByFileId` 命中直接返回；未命中调 `documentService.parseFile`，失败转为 `{error:"Failed to parse file: <message>", fileId:resultId, filename: filename ?? file.name}` 条目（不抛出）；成功返回解析内容与 metadata/计数 |
| `search_content.go` `isFileBackedPlaceholder` | `packages/database/src/utils/fileBackedPlaceholder.ts:19-23` | `sourceType === 'file' && fileId 非空 && content 空/null && fileType !== 'custom/document'` |
| `search_content.go` `readOriginalCharCount` | `packages/database/src/utils/parsedDocument.ts:5-10` | 仅接受有限数值（NaN/Inf/字符串/对象视为缺失） |
| `search_service.go` `previewAndCounts` / `truncateUTF16` | 基线 `content.length`、`content.split('\n')`、`query.slice(0,8000)` | UTF-16 码元计数；空内容 `split('\n').length === 1`；embedding 查询仅截断 UTF-16 单元到 8000，chunk/BM25 仍收到原 query |

### 8.3 端口语义

| 端口 | 替代基线依赖 | 语义 |
| --- | --- | --- |
| `SearchKnowledgeBaseFileStore.FindFileIDsByKnowledgeBaseIDs(ctx, actor, kbIDs)` | `knowledgeBaseFiles.findMany` + `buildWorkspaceWhere({userId,workspaceId})` | 仅 `knowledgeIds` 非空时调用；actor 为 service scope 的 UserID/WorkspaceID（不传 callerAgentVisibility，与基线一致）；返回行顺序 fileId（保留重复/空值），向量路径拼接为 `resolved + input.fileIds` |
| `SemanticChunkSearcher.SemanticSearchForChat(ctx, scope, params)` | `ChunkModel.semanticSearchForChat` | scope 携带 userId/workspaceId（基线 ChunkModel 不消费 visibility，adapter 可忽略）；params 为 first embedding、最终 fileIds、原 query、topK；实现负责文件/chunk ownership 过滤；fileIds 为空返回空 |
| `KnowledgeBaseDocumentSearcher.SearchKnowledgeBaseDocuments(ctx, scope, params)` | `createFtsSearchRepo` + `searchKnowledgeBaseDocuments` | 仅 knowledgeIds 非空时调用；scope 含 CallerAgentVisibility 用于 provider 选择与 public-agent gate；params 含 `Usage:'knowledge_base'`、query、knowledgeIds、topK |
| `SearchEmbeddingGenerator.Embed(ctx, params)` | `initModelRuntimeFromDB(db,userId,provider,workspaceId)` + `runtime.embeddings(...)` | params 含 UserID/WorkspaceID/Provider/Model/Input(截断后)/Dimensions=1024/Trigger=`semantic_search`；返回 `Embeddings [][]float32`，编排取 `[0]`，空数组按向量路径失败（`ErrEmptyEmbeddingResponse`） |
| `SearchDocumentStore.FindByID/FindByFileID/ListRevokedFromAllAgents(ctx, scope, id(s))` | `DocumentModel.findById/findByFileId`、`AgentDocumentModel.listRevokedFromAllAgents` | `FindByID` 用完整 scope（含 CallerAgentVisibility）且缺失返回 `(nil,nil)`；`FindByFileID` 只返回非 placeholder 的最老解析缓存行（adapter 负责 `notFileBackedPlaceholder`/`created_at,id` 排序）；revoked lookup 基线仅用 userId/workspaceId，adapter 可忽略 visibility；无结果为空列表 |
| `SearchFileStore.FindByID(ctx, scope, fileID)` | `FileModel.findById` | scope 为 owner/workspace；缺失或不可见返回 `(nil,nil)`；adapter 负责 soft-delete/ownership 与 ordinary file accessScope |
| `SearchFileParser.ParseFile(ctx, scope, fileID)` | `DocumentService.parseFile` | 缓存 miss 时调用，adapter 应幂等（可再次检查 findByFileId）并持久化解析行；返回 `{content, metadata}`；任何错误被编排转为结果条目 `Failed to parse file: <err.Error()>`（context 取消除外） |
| `SearchAccessChecker.AssertContentsNotInRestrictedKnowledgeBase(ctx, actor, ids, resolveUsable)` | `assertContentsNotInRestrictedKnowledgeBase` | 仅 workspace 且 ids 非空时调用；actor.UserID=`askerId || userId`；`resolveUsable` 为调用方可选 resolver 原样传递；实现需按基线对 file/document 抛出 FORBIDDEN 具体消息；错误原样传播 |
| `EnterpriseContentScopeResolver.ResolveEnterpriseContentScopes(ctx, actor, ids)` | `resolveEnterpriseContentScopes` | 每个非空 batch 都调用（adapter 自己按 workspace/enterprise toggle 早退，与基线一致）；actor.UserID=`askerId`（可为空），WorkspaceID=请求 workspace；返回 id→ownerId，非空 map 才能进入企业 owner 读取分支；错误应已映射基线 NOT_FOUND |
| `UserSettingsReader.GetUserSettings(ctx, userID)` | `new UserModel(db,userId).getUserSettings()` | 仅 personal 作用域调用；无行返回 `(nil,nil)`；只消费 `SystemAgent.FileEmbedding.Model/Provider` |
| `DeploymentFilesConfigReader.GetServerDefaultFilesConfig(ctx)` | `getServerDefaultFilesConfig()` | personal 无完整 pick 或 workspace 时调用；返回 nil config 或 `EmbeddingModel==nil` 回退代码默认；返回 error 原样传播（对应基线 env 解析抛错） |

### 8.4 执行顺序、短路与错误语义

- **SemanticSearchForChat**：入口检查 context / nil service。vector 与 BM25 用两个 goroutine 并发执行，主流程等待两者（等价 `Promise.allSettled`，不互相取消）。vector 路径先检查 `Chunks`/`Embeddings` 端口，再解析 embedding 模型（personal 命中 pick 则跳过部署读取），再生成 embedding，再按 `knowledgeIds` 展开 fileIds，最后 chunk search；BM25 路径 `knowledgeIds` 为空直接返回空且不触碰 FTS 端口。任一端口错误作为该路径失败写入 `Errors`/`Rejections`（`rejections` 保存原始 error 值，可 type assert/`errors.Is`），另一路径结果保留；两路都失败时返回空 chunks/documents/fileResults 与两路错误。向量错误消息回退顺序：`err.Error()` → 可选 `ErrorType() string` → `"Vector search failed"`；BM25 回退 `"BM25 search failed"`。缺端口/模型解析失败/embedding 空响应等路径内错误按路径失败捕获，不导致整个方法报错；context 取消则在最终返回原始 `ctx.Err()` 且不返回部分结果。
- **GetFileContents**：`ids` 为空立即返回非 nil 空切片且不触碰端口。非空时：workspace 要求 access 端口并执行批量访问校验；任一校验 error 立即返回且不调用 enterprise/读取端口。随后调用 enterprise resolver（若注入；nil 视为未启用企业 scopes）。scopes 非空时对每个 id 按 `scopes[id]`（缺失则回退 `askerId || userId`）构造子 service，**workspace 置空**、UserID=owner、保持 CallerAgentVisibility 与 asker，仅执行 `readScopedContents([id])`（不再访问校验/enterprise）；否则若 `askerId != "" && askerId != userId`，子 service 用 UserID=asker、WorkspaceID 保持原值读取整批；否则当前 scope 读取。`readScopedContents` 先批量查 revoked docs（仅存在 `docs_*` 时），再按输入顺序逐项读取。`docs_*` 命中 revoked 或缺失返回 `Document not found` 条目；placeholder 转 backing file 且 resultId 保留原 docs id；文件缺失返回 `File not found` 条目；解析失败转为 `Failed to parse file: ...` 条目（不抛错）。端口查询错误与 context 取消原样返回（顶层 error，不转条目）。缺 `Documents`/`Files`/`FileParser` 端口返回包着对应哨兵的 INTERNAL 配置错误；workspace 缺 access 端口同理。
- **ResolveFileEmbeddingModel**：workspace 值 trim 后为空才走 personal；personal 读取用户设置，`model` 与 `provider` 均为非空字符串才返回该项（不调用部署读取）；否则调用部署默认读取，返回非 nil `EmbeddingModel` 项；config nil/项 nil 返回 `DefaultFileEmbeddingModelItem`（`text-embedding-3-small/openai`）；workspace 永远跳过用户设置。settings/deployment 端口错误原样传播；缺端口返回 INTERNAL 配置哨兵；预取消返回 `ctx.Err()` 且不调用端口。
- **content 计数与预览**：`content` 空字符串/null 视为 `""`；`lines = split('\n')`（空串仍为 1 行）；`preview` 取前 5 行 join；`totalCharCount` 为 UTF-16 码元数（emoji 计 2）；`originalCharCount` 仅接受有限数值（float/int/json.Number），字符串/NaN/Inf 忽略。错误条目只含 `content:""`、`error`、`fileId`、`filename`，计数/metadata 保持零值并因 `omitempty` 省略。

### 8.5 与基线的差异 / 已知缺口

1. **无真实实现与接线**：不包含 vector ANN/SQL 检索、BM25/FTS repo、真实 embedding provider 或 `initModelRuntimeFromDB`、Postgres Document/File/AgentDocument 查询、知识库文件展开 SQL、RBAC 受限知识库判断、企业 content scope 解析、文件解析 worker/持久化、用户设置与部署 env 解析的实际适配器；也不新增 proto/ConnectRPC/HTTP 路由或 store 表（后续 L3 接线任务实现端口适配）。
2. **GetFileContents 并发**：基线 `pMap(..., {concurrency:3})`（含企业 scopes 分支）改为按输入顺序串行读取；结果顺序与首个错误即失败语义一致，差异在于并发度与错误后已启动任务数量。SemanticSearchForChat 保留双路径并发（goroutine）。
3. **GetFileContents 无分页/limit**：基线 `getFileContents` 只接受 `fileIds` 与可选 `resolveUsableKnowledgeBaseIds`，没有 offset/limit/分页参数，本移植同样没有；`SemanticSearchForChat` 的 limit 为 `topK`（默认 20），且没有 similarity 阈值或跨 chunk 去重参数；`slice(0, topK)` 的负数 JS 语义（从尾部排除）也按 `sliceToTopK` 复刻。
4. **configured context 扩展**：基线无显式取消；Go 在入口/端口间检查 `ctx.Err()`，并在 SemanticSearchForChat 两路结束后若 context 已取消则返回 `ctx.Err()` 而非把取消编码进 `Errors`。端口自身返回的 context error 在 GetFileContents 中按端口错误传播；解析失败若同时 context 已取消也返回 `ctx.Err()` 而非 error 条目。
5. **配置错误归属**：`SemanticSearchForChat` 中缺端口/模型解析/空 embedding 等属于路径内失败，按基线 `allSettled` 捕获进 `errors/rejections`；`GetFileContents` 与独立 `ResolveFileEmbeddingModel` 的缺端口是顶层 INTERNAL `*app.Error`。`SearchAccessChecker` 缺失只在 workspace 非空批触发错误，personal/空批不要求。
6. **askerId 空串语义**：基线 `askerId` 为 `string | null | undefined`，`??` 只对 null/undefined 回退；Go 用空字符串表示缺失，因此空串 `AskerID` 等同 undefined（不会作为显式空身份）。非空 askerId 行为与基线一致。
7. **错误消息提取**：基线向量失败取 `error.message || errorType || fallback`；Go 端口错误为 `error`，使用 `Error()`，并在实现 `ErrorType() string` 时回退（`errorTypeOf` 通过 `errors.As` 穿透 wrapper）。解析失败消息使用 `err.Error()`；`error` 非 Go `Error` 对象时无额外字段。
8. **JSON 结构细节**：`FileContentResult` 的成功空 `preview`/零计数、nil `metadata` 在 JSON 中因 `omitempty` 省略，而基线 JS 对象可能保留 `preview:''`/`metadata:null`；Go 结构字段本身完整可读。`ChatSemanticSearchChunk` 保留基线运行时返回的 `index` 等可选字段。`Errors`/`Rejections` 仅在失败时非 nil；`Rejections` 的 `any` 保存原始 Go error 值，不做 JS 对象字段序列化。`FileID`/`FileName`/`Text` 为可空指针以保留 SQL null/undefined 语义。
9. **UTF-16 截断**：查询截断按 UTF-16 码元，若第 8000 个码元切在代理对中间，Go 字符串转换会产生 U+FFFD（无孤立代理项）；与 JS 产生孤立代理项后经 JSON/UTF-8 传输的效果相近，极端代理对边界有码元表示差异。`utf16UnitLength` 对无效 UTF-8 字节按 Go RuneError 计 1。
10. **日志**：基线两个失败分支调用 `console.error`；app 层不输出日志，由调用方/端口适配层记录。
11. **metadata `originalCharCount` 类型**：额外接受 Go 整数类型与 `json.Number`（数值等价），仍拒绝字符串/NaN/Inf/对象，符合基线 `typeof value === 'number' && Number.isFinite` 的本意。
12. **Enterprise 解析失败归一化**：基线 `resolveEnterpriseContentScopes` 内部 catch 后统一抛 `TRPCError NOT_FOUND`；本包端口负责该语义，app 原样传播端口 error。

### 8.6 测试覆盖与门禁

全部测试离线、无 DB/网络/真实 embedding API，使用线程安全 fake 端口记录调用、参数与顺序：

- `file_embedding_model_test.go`：personal 完整 pick 压过部署默认且不读部署（即使部署端口报错）；workspace 多成员不同个人 pick 统一部署默认且不读设置；缺/半套 pick、缺设置行回退部署；部署配置无 `embeddingModel` 或 nil config 回退代码默认（`text-embedding-3-small/openai`）；部署解析错误在无 pick/workspace 下传播；用户设置错误先于部署传播；缺端口配置哨兵（部署缺端口在 pick 命中时不需要）；nil service；预取消 context 不触端口；trim 空 workspace 走 personal。
- `search_service_test.go`：workspace 解析部署模型后 embedding 参数（provider/model/user/workspace/input/1024/semantic_search）与 chunk 参数；personal pick 与端口调用顺序（设置→embedding→chunk，不读部署）；callerAgentVisibility 与 `usage:'knowledge_base'` 透传 FTS；chunk 分组/排序/前 3 均值/topK 截断/chunks 不截断；`unknown` 回退与默认文件名/text 空；无 knowledgeIds 完全跳过 FTS 且向量路径仍执行；knowledgeIds→fileIds 展开顺序（展开在前输入在后）与调用先后（embedding→KB 展开→chunk）；向量失败保留 BM25；BM25 失败保留 chunks；双路失败空结果双错误；错误消息回退（message/errorType/generic）；空 embedding 响应；模型解析错误/知识库文件查询错误捕获；长 query 向量输入截到 8000（含 emoji UTF-16）而 chunk/FTS 仍收原 query；topK=0 透传且 fileResults 为空；预取消/embedding 期间取消/nil context；缺 Chunks/FTS/KB 端口按路径捕获；输入切片不被修改/别名；两并发 scope 隔离。
- `search_content_test.go`：docs 直读与 metadata/originalCharCount/preview/UTF-16 计数/行数；file-backed placeholder 解析 backing file、复用 parse 缓存、编辑过/自定义类型行不走 placeholder；revoked agent document 批量查询与拒绝条目；缺失文档/文件条目；file 解析缓存命中与 miss 解析回退；解析失败条目（含 nil 解析结果）；混合 batch 顺序；6 行预览与空内容行数/非法 originalCharCount 忽略；workspace access 拒绝短路（不调 enterprise/读取）、asker 身份与 usable resolver 透传、personal 跳过 access、缺 access 端口；enterprise scopes owner personal 读取（workspace 清空）与未映射 id 回退 asker/user、resolver 错误传播；distinct asker scope 切换与相同的 asker 不派生；空 ids、nil service、缺 store/parser 端口、各查询端口错误传播、预取消、读取/解析期间取消、nil context。

验证命令：

```bash
gofmt -l internal/domain/knowledge/app
go test -count=1 -p 1 ./internal/domain/knowledge/...
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```


## Expertise app 编排（LOBE-735）

`expertise_service.go` 新增 `ExpertiseService`，只依赖 `expertise_ports.go` 定义的
`ExpertiseDomainPort` / `ExpertiseLessonPort` / `ExpertiseMetricsPort`，不访问 SQL/HTTP：

- `ListByAgent`：组合 `ListDomainsForAgent` + `LatestSnapshots` + `SeriesForDomains` +
  `ReliabilitySeries` + `ListLessonsWithRecent`，从 `AnchorCandidates[0].layerCanonRef` 提取
  `layer_canon_ref`，以最新 snapshot 的 `capturedAt` / `runIndex` 投影 `last_practiced_at` / `run_count`。
- `GetDomain`：组合 domain、snapshots、run count、human flags、lesson stats、layer/canon counts，
  并用 `core.ProjectExpertiseMaturity`（纯规则，4 分支 + `speculative`）投影 maturity，
  `tailGain` 取最后 6 个 snapshot 的首尾 activeCount 差（基线 <=1 时为 0）。
- `ListLessons` 先 `FindDomain`，缺失/越权返回空列表（对齐基线路由）。
- 写路径：`CreateRule` / `UpdateRule` / `TeachLesson` / `ReviseLesson` / `MoveRule` /
  `MergeRules` / `RestoreLesson` / `RetireLesson` / `ReorderRule` / `CreateDomain` /
  `DeleteDomain` / `CreateRuleGroup` / `UpdateRuleGroup` / `SetHitDecision` 负责校验结果并在
  store 返回 nil 时映射 `app.NotFound`（`NotFound` Connect code）；`CommitDistilledRules` 在
  app 校验 material 与 item 形状后交给 store 单事务。
- bindings / insights 透传 store 结果并补 NotFound 映射；所有方法在端口缺失时返回
  `ErrExpertisePortsRequired`（Internal）。
- `expertise_types.go` 定义 portrait / detail / rules / lesson detail 视图类型；
  测试由 api 真实 PG 测试按端口全链路覆盖（无单独 fake 单测，核心纯规则在 `../core/expertise_test.go`）。


## Document social app（LOBE-769）

新增 `document_social_ports.go`、`document_comment_service.go`、`document_like_service.go`、
`document_share_service.go`、`file_share_service.go`，仅依赖存储端口，不直接访问 SQL/HTTP：

- `DocumentCommentService`：校验 id/clientId `<=255`、content trim/`<=10000` UTF-16、editorData `<=128KiB`、
  attachment 完整性（uploaded file/image -> completed；其余 -> incomplete）、empty content 需 completed
  attachment、selection anchor 与 reply 禁止 anchor；从 editorData 提取 member mention 并经
  `FilterActiveWorkspaceMemberIDs` 过滤；`Update` 支持 content/editorData 至少一项并 diff mention；分页
  limit 0 默认、`1..50`，cursor 不可为空白。
- `DocumentLikeService`：文档 id 非空 trim 后调用 repository `Like`/`Unlike`/`Summary`。
- `DocumentShareService`：默认 visibility `private` / permission `read`，校验枚举；`UpdateShare` 至少一项；
  `GetSharedDocument` 透传 access user id；`Delete` 返回受影响行数。
- `FileShareService`：默认 visibility `private`；`CreateShare` 校验 file id/visibility 并传 config/metadata；
  `UpdateShareInput` 区分 visibility capsule 与 Config/Metadata presence（可显式清 SQL NULL）；`GetSharedFile`
  校验 share token 非空。
- 测试：`document_social_service_test.go` 使用 fake repository 覆盖 normalization、mention 过滤、body/anchor
  校验、分页参数、默认值与非法枚举；核心纯规则测试在 `../core/document_social_test.go`，真实 PG 端到端
  测试在 `../api` 与 `../store`。
- 缺口：不计算通知收件人/不发送通知、不做 share 过期以外的配额/限流、不做公共 HTTP 路由与 edge 装配。

## Chunk embedding 编排（LOBE-784）

新增 `chunk_embedding.go`，把基线 `file.embeddingChunks` 的分批/校验/并发控制做成纯编排：

- `EmbeddingChunk`（chunk id + text）→ 按 `DefaultEmbeddingBatchSize=50` 分批；
  `DefaultEmbeddingConcurrency=10` 有界并发（可经配置覆盖）。
- 每批调用注入的 `SearchEmbeddingGenerator.Embed`：`EmbeddingParams` 新增 `Inputs []string`
  批量输入（非空时优先于单文本 `Input`），携带 UserID/WorkspaceID/Provider/Model/
  Dimensions(1024)/Trigger(`file_embedding`)。
- 写库前校验：返回向量数必须等于批大小、每个向量维度必须为 1024、元素必须有限；
  违规返回 `EmbeddingCountMismatchError` / `EmbeddingDimensionMismatchError` /
  `EmbeddingInvalidValueError`，该批不调用 writer（不写坏数据）。
- 每批经 `ChunkEmbeddingWriter.UpsertChunkEmbeddings` 原子写入（按 chunk id upsert）。
  任一批失败时取消同批其它 in-flight provider 调用、不再调度后续批次；已成功的有效批次保留，
  重试幂等。调用方 context 取消/超时返回原始 `ctx.Err()`。
- 缺失 generator/writer 返回包在 INTERNAL `*app.Error` 中的
  `ErrChunkEmbeddingGeneratorRequired` / `ErrChunkEmbeddingWriterRequired`。

隐藏依赖语义说明：`SearchEmbeddingGenerator` 的既有单文本搜索调用保持 `Input` 不变；
批量生成器需读取 `Inputs`（`OpenAICompatibleEmbeddingProvider` 已支持数组 `input`）。
测试见 `chunk_embedding_test.go`（分批/内容/参数、默认并发上界、三类校验失败不写库、
批失败停止后续、已取消/执行中取消、缺失端口）。
