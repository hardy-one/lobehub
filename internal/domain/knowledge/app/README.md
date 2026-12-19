# knowledge/app — 文档写入编排（L3-11 knowledge app A）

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
