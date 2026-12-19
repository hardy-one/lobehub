# knowledge/core — 文档与文件纯规则核心（L3-7 knowledge core A + L3-9 附件解析核心 B + L3-14 chunking 纯规则）

本目录把基线 `knowledge` 域中**文档 / 文件纯规则切片**移植为无 I/O 的 Go 核心包：文档编辑数据规则、文档 JSON diff、父子关系守卫、写入额度规则、文件引用提取、内联图片提取 / 解析，解析文档截断规则，以及附件解析纯编排（`resolveAttachmentsByFileIds` / `resolveAttachmentMetadata` 等价流程、音频 / 原文长度元数据读取与 `/f/{id}` 代理 URL 生成）。所有基线事实来自只读基线 `/home/hardy/Workspace/LobeHub/lobehub`（`next`，按 LOBE-608 冻结 `5270b46b30a`），行号即该 commit。

`internal/domain/knowledge/core` 禁止 I/O/ 存储依赖（`.golangci.yml` 的 `domain-core-pure` depguard 规则覆盖 `**/internal/domain/*/core/**`）。所有需要 DB、worker 或 URL 签名的步骤都抽象成接口，由后续 `store` / `app` 实现，测试用 fake 覆盖。没有改动其它域、proto、DB 迁移或路由。

## 1. 模块与导出 API

| 文件                     | 导出 API                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | 职责                                                                                                                                                                                   |
| ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `constants.go`           | `CustomDocumentFileType` / `CustomFolderFileType` / `HTMLDocumentFileType` / `DocumentCharLimitExceeded`                                                                                                                                                                                                                                                                                                                                                                                                               | 基线常量（`@lobechat/const`、`@lobechat/types`）                                                                                                                                       |
| `editor_data.go`         | `IsValidEditorData`、`ExtractMarkdownH1Title`、`StripTitleHeading`、`CountEditorDataText`、`MeasureDocumentCharCount`、`ResolveDocumentWrite`、`MarkdownSnapshotBuilder`、`MarkdownSnapshotBuilderFunc`、`MarkdownEditorSnapshot`、`ResolveDocumentWriteParams`、`ResolvedDocumentWrite`、`ErrMarkdownSnapshotBuilderRequired`                                                                                                                                                                                         | Lexical editorData 校验 / 文本计数（UTF-16 码元）、Markdown H1 提取、标题重复去重、写入解析决策                                                                                        |
| `json_diff.go`           | `JSONDelta`、`CreateJSONPatch`、`ApplyJSONPatch`、`IsOversizedJSONPatch`                                                                                                                                                                                                                                                                                                                                                                                                                                               | 与基线 jsondiffpatch 配置一致的 JSON 结构化 diff /patch/ 体积判定                                                                                                                      |
| `parent_guard.go`        | `DocumentParentRejection`、五个拒绝码常量、`DocumentParentError`、`AsDocumentParentError`、`IsDocumentParentRejection`、`DocumentParentRecord`、`DocumentLookup`、`DocumentParentInput`、`AssertValidDocumentParent`、`FileParentTarget`、`FileParentInput`、`FileParentLookup`、`AssertValidFileParent`                                                                                                                                                                                                               | 文档 / 文件父子关系守卫（同一知识库、父节点必须是 folder、禁止自环与祖先环；fileBacked 例外）                                                                                          |
| `write_limit.go`         | `DocumentWriteSource` 三常量、`DocumentCharLimitErrorData`、`DocumentCharLimitError`、`FormatDocumentCharLimitMessage`、`CheckDocumentCharLimitParams`、`CheckDocumentCharLimitResult`、`DocumentCharLimitChecker`、`DocumentCharLimitCheckerFunc`、`UnlimitedDocumentCharLimitChecker`、`AssertDocumentWriteWithinLimitParams`、`AssertDocumentWriteWithinLimit`、`GetDocumentCharLimitErrorData`                                                                                                                     | 每文档字符额度纯规则、错误数据与错误读取                                                                                                                                               |
| `file_references.go`     | `FileLookupScope`、`FileURLRow`、`FileIDLookup`、`CollectAttachmentUrlsFromEditorData`、`ExtractProxyFileID`、`ExtractStorageKeyFromURL`、`ResolveFileIDsFromURLs`、`ExtractFileIDsFromEditorData`、`ErrFileIDLookupRequired`                                                                                                                                                                                                                                                                                          | Lexical 附件 URL 提取、`/f/{id}` 代理 URL 解析、legacy 预签名 URL→S3 key→fileId（通过接口注入查询）                                                                                    |
| `inline_images.go`       | `InlineImage`、`AttachmentMetadata`、`AttachmentMetadataLookup`、`IsModelImageFileType`、`CollectMarkdownImageUrls`、`ResolveInlineImages`、`ErrAttachmentMetadataLookupRequired`                                                                                                                                                                                                                                                                                                                                      | Markdown 内联图片纯提取（代码 / 转义 / 围栏 / 引用定义 / 实体）、模型可读图片 MIME 过滤、内联图片解析流水线                                                                            |
| `parsed_file_cap.go`     | `ParsedFileContentMaxChars`、`ParsedFileDocument`、`CapParsedFileDocument`、`StripPageWrappers`                                                                                                                                                                                                                                                                                                                                                                                                                        | 解析文件字符上限、UTF-16 代理对安全截断、PDF `<page>` 截断闭合与 wrapper 剥离                                                                                                          |
| `attachments.go`         | `FileAccessScope` / 普通与 agentShare 工厂、`Validate`、`IsValidFileAccessScope`、`ChatFileItem` / `ChatImageItem` / `ChatVideoItem` / `ChatAudioItem`、`AudioMetadata`、`ResolvedAttachments`、`AttachmentFileRecord`、`AttachmentParsedDocument`、端口 `AttachmentFileLookup` / `FileURLAccessor` / `DocumentParser` / `FileProxyURLBuilder`（及 `FileProxyURLBuilderFunc`）、`ResolveAttachmentsInput` / `ResolveAttachmentMetadataInput`、`ResolveAttachmentsByFileIDs`、`ResolveAttachmentMetadata`、五个错误变量 | 附件解析纯编排：显式 scope 校验、去重保序、并发解析、媒体分类、文档 parse 警告逐字对齐、metadata-only 解析、URL 优先级与默认值                                                         |
| `attachment_metadata.go` | `NormalizeAudioDurationMs`、`ReadAudioDurationMs`、`ReadOriginalCharCount`、`GetAudioMetadata`、`GetFileProxyURL`、`ResolveFileProxyBaseURL`、`NewFileProxyURLBuilder`                                                                                                                                                                                                                                                                                                                                                 | 纯元数据读取（`metadata.durationMs` 向上取整、`originalCharCount` 有限数、codec/mimeType fallback）与参数化 base URL 的 `/f/{id}` 代理 URL 规则（无编码、去尾斜杠、LOBEHUB\_URL 优先） |
| `doc.go`                 | 包注释                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | 模块说明与无 I/O 约束                                                                                                                                                                  |

## 2. 基线 file:line 对照

| 本仓库                                                                           | 基线位置                                                                                                                                                                                                                                   | 语义                                                                                                                                                                                                                             |
| -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `editor_data.go` `IsValidEditorData`                                             | `src/libs/editor/isValidEditorData.ts:1-11`                                                                                                                                                                                                | 非 null 对象且 `root.type === 'root'`、`root.children` 非空数组                                                                                                                                                                  |
| `editor_data.go` `ExtractMarkdownH1Title`                                        | `packages/database/src/models/agentDocuments/filename.ts:36-52`                                                                                                                                                                            | 跳过前导空行，匹配 `^ {0,3}#[ \t]+(\S.*)$`，剥离标题与后续空行；无 H1 原样返回                                                                                                                                                   |
| `editor_data.go` `normalizeHeadingText` / `isTitleHeading` / `StripTitleHeading` | `apps/server/src/services/document/editorData.ts:21-26`, `:33-44`, `:54-59`                                                                                                                                                                | 去尾部 `#`、压缩空白、小写；标题相等或 “短文本 + 非字母数字后缀” 才视为同一标题                                                                                                                                                  |
| `editor_data.go` `ResolveDocumentWrite`                                          | `apps/server/src/services/document/editorData.ts:77-90`                                                                                                                                                                                    | HTML 丢弃 editorData → 合法 editorData 原样保留 → 无 content/folder 原样返回 → 去标题标题后用 builder 生成 snapshot                                                                                                              |
| `editor_data.go` `CountEditorDataText` / `MeasureDocumentCharCount`              | `apps/server/src/services/document/editorData.ts:96-121`；`apps/server/src/services/document/index.ts:209,819-822`                                                                                                                         | 遍历 `text`/`code` 字段，UTF-16 码元计数；服务层取 `max(content.length, countEditorDataText)`                                                                                                                                    |
| `json_diff.go` 全部                                                              | `apps/server/src/services/document/diff/json.ts:4-65`                                                                                                                                                                                      | `createHashComparable` 递归排序并跳过 `id`/`text`；`stableStringify`；`detectMove:false`、`includeValueOnMove:false`、`cloneDiffValues:structuredClone`、`objectHash`；`createJsonPatch`/`applyJsonPatch`/`isOversizedJsonPatch` |
| `parent_guard.go` 错误码 / 错误结构                                              | `apps/server/src/services/document/parentGuard.ts:13-28`                                                                                                                                                                                   | 五类 `DOCUMENT_PARENT_*` 拒绝码，message = code，附带 `parentId`                                                                                                                                                                 |
| `parent_guard.go` 输入 / 文档守卫                                                | `apps/server/src/services/document/parentGuard.ts:30-80`                                                                                                                                                                                   | `documentId` 自环 → `findById` 存在性 → library 一致性（`fileBacked && !knowledgeBaseId` 例外）→ library 行的 folder 规则 → 祖先环                                                                                               |
| `parent_guard.go` 文件守卫                                                       | `apps/server/src/services/document/parentGuard.ts:89-98`                                                                                                                                                                                   | `parent.fileId === fileId` 自环短路；否则 `isFileOnParentChain(fileId, parent.id)`                                                                                                                                               |
| `write_limit.go` 常量 / 类型 / 消息 / 断言 / 读取                                | `packages/types/src/document/writeLimit.ts:6,12,15-22`；`apps/server/src/services/document/writeLimit.ts:10-19,27-34,41-64,67-74`；`packages/business-server/src/document/writeLimit.ts:3-26`                                              | 默认 `source=user`；system 或 `charCount <= previousCharCount` 跳过；拒绝时产出 `DocumentCharLimitErrorData` 与逐字一致的提示；默认 `checkDocumentCharLimit` 永不限制                                                            |
| `file_references.go` 节点遍历 / URL 规则                                         | `apps/server/src/services/file/extractFileIdsFromEditorData.ts:23-136`                                                                                                                                                                     | 正则 \`//f/(\[\w-]+)(?:\[/?#]                                                                                                                                                                                                    | $)/`；image/block-image 取 `src`，file 取 `fileUrl`；缺省状态视为 uploaded；legacy URL pathname 去前导 `/\` 作 key；按 URL 顺序去重；同 key 多行取首个 |
| `inline_images.go` 提取 / MIME / 解析                                            | `apps/server/src/services/file/inlineImages.ts:12-50`；`packages/database/src/models/message/attachments.ts:148-161`；`apps/server/src/services/agentRuntime/finalReplyImages.ts:5-22`                                                     | `![` 快速短路；CommonMark 图片 / 引用图片收集与定义先到先得；模型图片 MIME 白名单；排除已有附件后只保留有 URL 的可读图片                                                                                                         |
| `parsed_file_cap.go` 全部                                                        | `apps/server/src/services/document/parsedFileCap.ts:13,17,25-35,41-59,65-71`；`packages/prompts/src/textWindow/index.ts:81-88`                                                                                                             | 5,000,000 字符上限；`sliceHead` 不拆分 UTF-16 代理对；PDF 截断页闭合 / 半开标签丢弃；非 PDF 保留字面量 `<page`；截断时丢弃 pages 并记录 metadata；wrapper 剥离                                                                   |
| `attachments.go` scope / 结果类型 / 端口                                         | `packages/types/src/files/upload.ts:127-138`；`packages/types/src/message/ui/chat.ts:44-66`；`packages/types/src/message/common/image.ts:3-20`；`packages/types/src/message/ui/video.ts:1-5`；`packages/types/src/message/ui/audio.ts:1-9` | `FileAccessScope` 判别联合（ordinary /agentShare shareId+visitorUserId，可选 topicId 扩展）；结果类型字段与 camelCase JSON/omitempty 语义；size/name/fileType/content/originalCharCount 可空语义                                 |
| `attachments.go` `ResolveAttachmentsByFileIDs`                                   | `apps/server/src/services/file/resolveAttachments.ts:42-46,70-190`                                                                                                                                                                         | 空输入短路；`dedupe` 保首现；`findByIds(ids, scope)`；每条并发 \`getFileAccessUrl (file)                                                                                                                                         |                                                                                                                                                        | file.url`；image/video/audio 前缀分类；文档 `parseFile (id, scope)\` 读取 content/metadata originalCharCount 且 catch 为警告仍入 fileList；missing 与 parseError 警告逐字一致；结果按输入顺序组装；无记录时返回空结果不产 missing 警告 |
| `attachments.go` `ResolveAttachmentMetadata`                                     | `apps/server/src/services/file/resolveAttachments.ts:200-235`                                                                                                                                                                              | 空输入短路；dedupe/shape；不 parse；`signUrls` 默认 true：true 时 \`getFullFileUrl (file.url)                                                                                                                                    |                                                                                                                                                        | file.url`，false 时原样 `file.url` 且不调用 URL accessor；`downloadUrl = proxy(file.id)`；字段 defaults `application/octet-stream`/`file`/`0`；缺失文件丢弃、保留调用方顺序；scope 透传到 `findByIds\`                                 |
| `attachment_metadata.go` `ReadAudioDurationMs` / `NormalizeAudioDurationMs`      | `packages/token-estimator/src/audio.ts:19-23,31-39`                                                                                                                                                                                        | 仅非空对象（非数组）metadata 的 `durationMs`；正有限数 Math.ceil 向上取整毫秒；0 / 负数 / Inf/NaN/ 字符串等返回 nil                                                                                                              |
| `attachment_metadata.go` `ReadOriginalCharCount`                                 | `packages/database/src/utils/parsedDocument.ts:5-10`                                                                                                                                                                                       | `metadata.originalCharCount` 为有限数时返回，缺失 / 非数 / NaN/Inf 返回 nil                                                                                                                                                      |
| `attachment_metadata.go` `GetAudioMetadata`                                      | `apps/server/src/services/file/resolveAttachments.ts:44-58`；`packages/database/src/models/message/attachments.ts:118-136`                                                                                                                 | codec 仅字符串；mimeType 字符串优先否则回退 fileType；durationMs 走共享读取器；其余 metadata 不物化                                                                                                                              |
| `attachment_metadata.go` `GetFileProxyURL` / `ResolveFileProxyBaseURL`           | `apps/server/src/services/file/index.ts:18-23`；`packages/env/src/app.ts:32-35`；`apps/server/src/services/file/getFileProxyUrl.test.ts:11-32`                                                                                             | \`(LOBEHUB\_URL                                                                                                                                                                                                                  |                                                                                                                                                        | APP\_URL).replace(//+$/, '') + '/f/' + fileId`；LOBEHUB_URL trim 后优先，否则 APP_URL；fileId 不做 URL 编码；base 末尾所有 `/\` 去除                                                                                                   |

## 3. 错误码与判定顺序

### 3.1 父子守卫（`parent_guard.go`）

`DocumentParentError{Code, ParentID}`，`Error()` 返回错误码字符串（与基线 TRPCError message 一致），`AsDocumentParentError` / `IsDocumentParentRejection` 支持 `errors.As` 链。按顺序短路：

1. `DOCUMENT_PARENT_SELF`：`documentId != "" && documentId == parentId`（不调用 lookup）。
2. `DOCUMENT_PARENT_NOT_FOUND`：`FindByID(parentId)` 返回 `nil, nil`。
3. `DOCUMENT_PARENT_OUTSIDE_KNOWLEDGE_BASE`：`libraryUnknown := fileBacked && knowledgeBaseId == ""`；若 `!libraryUnknown` 且 `parent.KnowledgeBaseID != knowledgeBaseId`。
4. `DOCUMENT_PARENT_NOT_FOLDER`：`knowledgeBaseId != ""` 且 `parent.FileType != "custom/folder"`。
5. `DOCUMENT_PARENT_CYCLE`：`documentId != ""` 且 `IsAncestorOf(documentId, parentId)` 为真。

例外：`fileBacked=true` 且无 `knowledgeBaseId` 的上传文件页面跳过 library 一致性与 folder 规则，只保留 self 与 cycle；带 knowledgeBaseId 的 file-backed note 仍执行 library/folder 规则。lookup 返回的 error 原样向上传播。

文件侧 `AssertValidFileParent`：

1. `DOCUMENT_PARENT_SELF`：`parent.FileID` 非空且等于 `fileId`（不调用 lookup）；空字符串代表 SQL NULL。
2. `DOCUMENT_PARENT_CYCLE`：`IsFileOnParentChain(fileId, parent.ID)` 为真。

### 3.2 写入额度（`write_limit.go`）

`DOCUMENT_CHAR_LIMIT_EXCEEDED = "DocumentCharLimitExceeded"`。

判定顺序：

1. `source` 为空默认 `user`。
2. `source == "system"` 或 `charCount <= previousCharCount`（含相等 / 缩短）直接通过，不调用 quota checker。
3. 调用 `DocumentCharLimitChecker.CheckDocumentCharLimit`（nil checker 等价基线默认实现 `UnlimitedDocumentCharLimitChecker`，永不限制）；checker 返回 error 原样传播。
4. `Allowed=false` 时返回 `*DocumentCharLimitError`，`Data{Actual: charCount, Code: DocumentCharLimitExceeded, Limit: result.Limit, Plan: result.Plan}`；`Plan` 为空时 JSON 省略且消息不含 plan 片段。
5. `FormatDocumentCharLimitMessage` 逐字对齐基线；数字用 `%d` 普通十进制，不带千分位，避免被工具错误分类误判为 HTTP 状态码。
6. `GetDocumentCharLimitErrorData(err)` 只识别 `*DocumentCharLimitError` 且 `Data.Code == DocumentCharLimitExceeded`（支持 wrapped error）；其它 error / 错误 code 返回 `false`。

### 3.3 JSON diff 边界

- 相同文档返回 `nil` delta（基线 `undefined`）。
- 基本类型变化：`[old, new]`；新增：`[new]`；删除：`[old, 0, 0]`；类型变化 / 数组与对象互换：`[old, new]`。
- 数组 diff 使用 jsondiffpatch 同款 LCS + `objectHash`（递归跳过 `id`/`text`，对象 key 排序，稳定 JSON 序列化）；`detectMove=false`，因此删除 + 新增不会输出 move（`[old,new,3]`）。相同长度、语义匹配但内部字段变化的数组输出数字索引子 delta + `_t:"a"`，不降级成 `_index` 删除。
- 数组 patch 先按旧索引逆序删除，再按新索引升序插入，最后应用修改；支持读取已有 move delta。
- `ApplyJSONPatch` 深拷贝 base 后应用，不修改 base；`CreateJSONPatch` 的 diff 值也深拷贝，不受之后修改 current 影响。
- `IsOversizedJSONPatch` 使用 UTF-16 码元长度比较（对齐 JS `String#length`），字符串转义与数字格式按 JS `JSON.stringify` 语义实现。

### 3.4 文件引用 / 内联图片边界

- `CollectAttachmentUrlsFromEditorData` 先序递归；未知节点仍继续遍历 children；节点自身状态非 `undefined` 且非 `"uploaded"`（含 `loading`/`error`/`null`）时不收集该节点 URL，但 children 仍访问。
- legacy 提取：仅接受绝对 URL（有 scheme）；使用 WHATWG 风格 pathname（保留百分号编码）去掉前导 `/`；proxy URL 优先走正则，不触发 `FileIDLookup`；没有可用 key（如 `not-a-real-url`、空 path）时跳过并保持 `[]`。
- `ResolveFileIDsFromURLs` 仅在存在非 proxy key 时调用 lookup 一次，key 去重且保持出现顺序；结果按 URL 顺序去重；同 key 多行取第一行 id。
- `CollectMarkdownImageUrls`：忽略围栏代码块（\`\`\` / \~\~\~、可更长 fences）、行内代码（含跨多反引号、未闭合反引号按文本继续）、反斜杠转义、缩进代码块与常见 HTML 块；支持 inline image、完整 / 折叠 / 快捷引用图片、引用定义先到先得、跨行定义 destination、HTML 实体与反斜杠转义解码、包围括号 destination 与 title、`<>` 空 destination 仍返回 `""`。
- `ResolveInlineImages`：无图片不触碰 lookup；排除 `excludeIds` 后为空则不调用 metadata lookup；metadata 过滤为 `IsModelImageFileType`（`image/gif|jpeg|jpg|png|webp`，去参数 / 大小写 / 空白）且 `URL != ""`。

### 3.5 EditorData / 解析文档边界

- `IsValidEditorData` 对 `nil`/ 数组 / 空对象 / 缺 root/`root.type != "root"`/ 空或非数组 children 返回 false；旧版 CLI `{type:"doc", content}` 视为无效，`ResolveDocumentWrite` 会走 snapshot builder。
- `CountEditorDataText` 对所有可遍历节点累加 `text`/`code` 字符串的 UTF-16 码元（非 BMP 字符计 2）；无效 editorData 返回 0；嵌套 children 递归；未知节点与 nil 子节点不 panic。
- `ExtractMarkdownH1Title` 仅在行首 0–3 空格 + `#` + 空格 /tab + 非 JS 空白的标题时生效；4 空格 /tab 缩进不是标题；`##` 不是 H1；无标题时返回原始内容（保留原换行风格）；命中标题后返回行以 `\n` 连接。
- `CapParsedFileDocument` 超过 5,000,000 UTF-16 码元才截断；截断不拆分高代理对；PDF 页截断按 `<page` / `</page>` 位置闭合或丢弃半开标签，输出不超过上限；非 PDF 不处理字面量 `<page`；截断后 `Pages=nil`、metadata 包含 `originalCharCount` 与 `truncated:true` 且不修改输入 metadata map。

### 3.6 附件解析与元数据边界（`attachments.go` / `attachment_metadata.go`）

- **显式 scope，不可伪造**：`FileAccessScope` 零值与未知 type 均返回 `ErrInvalidFileAccessScope`，不默认回落 ordinary；ordinary 不得携带 shareId/visitorUserId/topicId；agentShare 必须同时提供 shareId 与 visitorUserId（topicId 可选）。`ResolveAttachmentsByFileIDs` 的 `FindByIDs` 与 `ParseFile`、`ResolveAttachmentMetadata` 的 `FindByIDs` 均原样收到调用方 scope，不从 userId/workspaceId 推导。
- **顺序 / 去重 / 短路**：`FileIDs` 按 `Array.from(new Set(ids))` 去重保首现；空输入不触碰任何端口且返回已初始化空切片 / 空结果；`FindByIDs` 返回 0 条记录时直接返回空结果（不产 missing 警告）；记录按 id 建 map（重复 id 后出现覆盖前者，与 JS `new Map` 一致）。
- **并发与确定性**：每个去重 id 独立 goroutine，结果写入各自索引槽，最终按输入顺序组装；任一 port 返回 error 时取消共享子 context、等待全部 goroutine 退出（无泄漏）并返回 first error；父 context 预取消时不调用 lookup。文档 `ParseFile` 普通错误被捕获为 `parseError=true` 并继续入 `fileList`；若错误发生在 context 已取消时则向上传播取消。lookup 与 URL accessor 错误始终向上传播。`ParseFile` 返回 `(nil, nil)` 按 parse failure 防御处理。
- **警告逐字文本与顺序**：缺失记录 `Attachment "<id>" was not found and skipped.`；文档解析失败 `File "<name>" was attached but its contents could not be extracted.`（解析失败警告的 name 空值回退 `"unknown"`，而 `fileList.name` 空值回退 `"file"`）；警告在最终顺序遍历中按输入顺序与 `parseError` 交错追加，`orderedFileIds` 只包含成功找到的记录（含解析失败文档，不含缺失）。
- **媒体分类与字段默认值**：按 `file.fileType` 前缀区分（大小写敏感）：`image*` → `imageList{alt: name||"image", id, mimeType: fileType, url}`；`video*` → `videoList{alt: name||"video", id, url}`；`audio*` → `audioList{alt: name||"audio", ...GetAudioMetadata(metadata, fileType), id, url}`；其余 → 文档 `fileList{content, fileType: fileType||"application/octet-stream", id, name: name||"file", originalCharCount, size: size??0, url}`。`content` 保留 `""`（仅 null/undefined 变 nil）；`originalCharCount` 仅有限数；`size` 缺省 0。
- **URL 优先级**：`ResolveAttachmentsByFileIDs` 对每个找到的文件调用 `GetFileAccessURL(file)`，空串回退 `file.url`，不使用 `GetFullFileURL`（保证首轮与运行时重载 prompt-cache URL 一致）；`ResolveAttachmentMetadata` 在 `SignURLs` nil/true 时调用 `GetFullFileURL(file.url)`，空串回退 `file.url`，`SignURLs=false` 时不调用任何 URL accessor 并原样使用 `file.url`；`downloadUrl` 始终 `FileProxyURLBuilder.BuildFileProxyURL(file.ID)`。
- **元数据读取**：`NormalizeAudioDurationMs` 仅接受正有限 JS number（Go 的 int/float/json.Number 等也按 number 识别），`Math.ceil` 向上取整，字符串 "2500" 拒绝；`ReadAudioDurationMs` 只读对象型 metadata（非 null / 数组 / 字符串）的 `durationMs`，忽略 `duration`；`ReadOriginalCharCount` 只读对象型 metadata 的 `originalCharCount`，按基线接受任意有限数（截断写入方实际写正整数），拒绝字符串 / NaN/Inf；`GetAudioMetadata` 的 codec 为空字符串时仍保留为空指针；`mimeType` 非字符串回退 `fileType`。`AttachmentFileRecord.Metadata` / `AttachmentParsedDocument.Metadata` 为 `map[string]any`（JSON object 形状）；非对象通过 helper 直接测试。
- **代理 URL**：`GetFileProxyURL(base, id)` 等价 `${base.replace(/\/+$/, '')}/f/${id}`，不编码 id（空格、`%`、`?`、`/`、Unicode 原样拼接），空 base 得 `/f/{id}`，所有尾部 `/` 去掉；`ResolveFileProxyBaseURL` 对 `lobeHubURL` 做 trim 后非空优先，否则原样 `appURL`；`NewFileProxyURLBuilder` 组合两者并实现 `FileProxyURLBuilder`。
- **字段 /omitempty 语义**：`ChatFileItem.content`、`originalCharCount`、`ChatAudioItem.codec`、`durationMs`、图片高度 / 比例 / 宽度与 `AudioMetadata` 的可选字段为指针 + `omitempty`（nil 即省略）；`ChatAudioItem.codec` 为空字符串时指针非 nil 仍序列化为 `""`；`ChatAudioItem.mimeType` / `ChatImageItem.mimeType` / `ChatFileItem.downloadUrl` 为字符串 + `omitempty`（resolver 正常路径始终非空，空字符串折叠为省略）；`ResolvedAttachments` 六个切片使用基线 camelCase key（`audioList/fileList/imageList/orderedFileIds/videoList/warnings`）；`FileAccessScope` agentShare 字段 `shareId/visitorUserId` 必填、`topicId` 可选，ordinary JSON 仅 `{"type":"ordinary"}`。
- **nil 端口防护**：空输入在端口校验前短路；非空输入缺少 lookup / URL accessor /parser（仅 resolveAttachments 用）/proxy builder（仅 metadata 用）时分别返回 `ErrAttachmentFileLookupRequired` / `ErrFileURLAccessorRequired` / `ErrDocumentParserRequired` / `ErrFileProxyURLBuilderRequired`；`SignURLs=false` 时允许 nil accessor；nil ctx 视为 `context.Background()`。

## 4. I/O 端口定义

全部在 `internal/domain/knowledge/core` 内声明，不依赖 store/database/http：

```go
type DocumentLookup interface {
    FindByID(ctx context.Context, id string) (*DocumentParentRecord, error)
    IsAncestorOf(ctx context.Context, ancestorID, nodeID string) (bool, error)
}

type FileParentLookup interface {
    IsFileOnParentChain(ctx context.Context, fileID, nodeID string) (bool, error)
}

type DocumentCharLimitChecker interface {
    CheckDocumentCharLimit(ctx context.Context, params CheckDocumentCharLimitParams) (CheckDocumentCharLimitResult, error)
}

type MarkdownSnapshotBuilder interface {
    CreateMarkdownSnapshot(ctx context.Context, content string) (MarkdownEditorSnapshot, error)
}

type FileIDLookup interface {
    FindFileURLsByKeys(ctx context.Context, scope FileLookupScope, keys []string) ([]FileURLRow, error)
}

type AttachmentMetadataLookup interface {
    ResolveAttachmentMetadata(ctx context.Context, scope FileLookupScope, fileIDs []string) ([]AttachmentMetadata, error)
}
```

同时提供函数适配器 `DocumentCharLimitCheckerFunc`、`MarkdownSnapshotBuilderFunc`，以及默认 `UnlimitedDocumentCharLimitChecker`。`context.Context` 仅作为调用契约透传给后续 store/worker 实现，核心函数自身不发起任何 I/O。

L3-9 附件解析端口（`attachments.go`，纯接口，无 I/O）：

```go
type AttachmentFileLookup interface {
    FindByIDs(ctx context.Context, ids []string, scope FileAccessScope) ([]AttachmentFileRecord, error)
}

type FileURLAccessor interface {
    GetFileAccessURL(ctx context.Context, file AttachmentFileRecord) (string, error)
    GetFullFileURL(ctx context.Context, storedURL string) (string, error)
}

type DocumentParser interface {
    ParseFile(ctx context.Context, fileID string, scope FileAccessScope) (*AttachmentParsedDocument, error)
}

type FileProxyURLBuilder interface {
    BuildFileProxyURL(fileID string) string
}
```

对应基线：`AttachmentFileLookup` ↔ `FileModel.findByIds(ids, scope)`；`FileURLAccessor` ↔ `FileService.getFileAccessUrl` / `getFullFileUrl`（`internal://`→空串的回退语义由 accessor 实现或返回空串触发 `file.url` fallback）；`DocumentParser` ↔ `DocumentService.parseFile(fileId, scope)`（返回 `content` 与 `metadata`）；`FileProxyURLBuilder` ↔ `getFileProxyUrl`（提供 `NewFileProxyURLBuilder(lobeHubURL, appURL)` 与 `FileProxyURLBuilderFunc`）。`AttachmentMetadata`（id/fileType/url）与 `AttachmentMetadataLookup` 仍保留供 `ResolveInlineImages` 使用。core 自身不做 DB 查询、文件下载、S3 签名、worker 调用或 env 读取。

## 5. 测试覆盖

全部离线、无 `t.Skip`、无 sleep / 网络，使用表驱动与 fake：

- `editor_data_test.go`：`IsValidEditorData` 12 组畸形 / 边界输入；`ExtractMarkdownH1Title` 16 组（空文档、CRLF、缩进代码、Unicode 标题、空标题等）；`StripTitleHeading` 9 组（大小写 / 空白 / 尾部 `#`/Unicode 后缀 / 词边界 / 数字后缀）；`CountEditorDataText` 嵌套、代码块 /math、未知节点、UTF-16 代理对、无效输入；`MeasureDocumentCharCount`；`ResolveDocumentWrite` 10 组（合法 / 旧 CLI 形状 / 仅 content/folder/metadata-only/HTML/ 标题剥离 / 空 content / 错误传播 / 缺 builder），fake `MarkdownSnapshotBuilder` 校验调用入参与短路。
- `json_diff_test.go`：基线 4 个用例（数组删除 / 插入 / 重 key 语义对齐 / 相同返回 nil）；对象增删改与 null；数组原语 / 头尾插入删除 / 空数组往返 / 子序列；`id`/`text` 哈希忽略；base/patch 深拷贝隔离；nil patch、非法 delta 错误、move 应用；`IsOversizedJSONPatch` 阈值与 UTF-16 长度。
- `parent_guard_test.go`：文档守卫全部基线用例 + library folder for file-backed note + 错误传播；fake 记录 `FindByID`/`IsAncestorOf` 调用次数与参数，断言判定顺序和短路；文件守卫自环 / 祖先环 / 错误传播。
- `write_limit_test.go`：额度拒绝的结构化数据 / 逐字消息 /checker 参数；allowed；system 跳过；不增长 / 相等跳过；超限文档继续增长时检查；checker error 传播；nil checker 默认不限制；消息无千分位；`GetDocumentCharLimitErrorData` wrapped / 非法 code / 其它 error。
- `file_references_test.go`：附件 URL 收集（空输入 / 嵌套 / 状态 / 未知节点 /image+block-image+file / 子节点仍访问 /status null）；proxy 正则与 legacy key 表驱动；`ExtractFileIDsFromEditorData` 基线全部场景（proxy 不查库、legacy lookup、混合去重、同 key 多行首行、不可解析 URL、非 uploaded、lookup error、缺 lookup）；`ResolveFileIDsFromURLs` 顺序 / 去重 key / 空输入。
- `inline_images_test.go`：基线 3 组提取用例 + 引用定义 / 先到先得 / 后置定义 / 围栏忽略 / 转义 / 代码 span / 嵌套 alt / 括号与 title / 波浪线与长 fence / 未闭合反引号；额外边界（blockquote 定义、缩进代码、段落后的伪定义、HTML 块、空 destination、实体解码、跨行定义、下一行 title）；`IsModelImageFileType` 白名单；`ResolveInlineImages` 基线 4 组 + 顺序 / 空 URL / 排除后不查 metadata / 错误传播 / 缺 metadata lookup。
- `parsed_file_cap_test.go`：基线截断与代理对、PDF 页闭合、半开标签丢弃、部分 closing tag 处理、非 PDF 字面量保留、pages/metadata/lineCount；输入 metadata 不被修改；`StripPageWrappers` 正常 / 无标签 / 不完整标签。
- `attachments_test.go`：移植基线 `resolveAttachments.test.ts` 全部 5 个场景（metadata 稳定 proxy + refreshed preview URL；agentShare scope 传 `findByIds`；agentShare scope 传 `parseFile`；截断 `originalCharCount`；prompt-cache 使用与运行时相同的 file access URL）；metadata `signUrls=false` 不调用 accessor 且允许 nil accessor；默认字段 / 丢缺失 / 去重保序 / URL 空串回退 / 错误传播 / 缺端口 / 非法 scope / 空输入 / 无记录；resolveAttachments 媒体分类与 alt 默认值、audio metadata codec/duration/mime fallback、文档 name/fileType/size/content 空字符串 /payload nil 语义、missing 与 parse 警告逐字及顺序、orderedFileIds、lookup/accessor 错误传播、parse 错误仅警告、并发 barrier 证明多文档同时解析且完成顺序反转仍按输入顺序输出、context 取消时全部 worker 退出无泄漏、nil 端口与预取消拦截。
- `attachment_metadata_test.go`：`FileAccessScope` 合法 / 非法矩阵与 camelCase JSON；`NormalizeAudioDurationMs`/`ReadAudioDurationMs` 基线正向与非法边界（小数上取整、0 / 负 / NaN/±Inf / 字符串 / 缺字段 / 数组）；`ReadOriginalCharCount` 有限数 / 缺失 / 非法 / 非对象；`GetAudioMetadata` codec/mimeType fallback 与空字符串；`GetFileProxyURL`/`ResolveFileProxyBaseURL`/`NewFileProxyURLBuilder` 移植 `getFileProxyUrl.test.ts` 三组（APP\_URL、LOBEHUB\_URL、尾斜杠）+ 多尾斜杠 /base path/LOBEHUB trim 回落 / 无 URL 编码 / 空 id / 空 base；结果类型 JSON omitempty 语义。

运行与门禁：

```bash
go test -timeout 300s -count=1 ./internal/domain/knowledge/... ./internal/kernel/...
gofmt -l internal/domain/knowledge/core
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 6. 明确未做 / 已知差距

**未做（后续任务范围）**：

- DB store（`knowledge/store`）：所有接口的 sqlc/Postgres 实现、事务、树查询 depth 上限（`MAX_DOCUMENT_PARENT_WALK_DEPTH=512` 由 store 实现 `IsAncestorOf` / `IsFileOnParentChain` 保证）、知识库 / 文件行查询与 workspace 过滤。
- RAG /chunk/embedding / 全文检索与文件解析 worker 接线。
- `document service` 写入流（create/update/move 流程、edit lock、history、autosave、房间投影、事件发布、HTML 清理、KB mirror file、`assertContentsNotInRestrictedKnowledgeBase` 等）；本任务只交付纯规则。
- expertise /memory/knowledge base 管理、资源权限结合（权限判定在 identity core）。
- API / ConnectRPC /proto/ 路由 / 生成代码；本任务不修改 proto、DB 或路由，也未在 `internal/domain/knowledge/ports.go` 做顶层 re-export（后续集成任务按需添加）。
- 附件解析的真实 I/O 实现：`FileModel.findByIds` / `FileService.getFileAccessUrl` / `getFullFileUrl` / `DocumentService.parseFile` 的 DB + S3 签名 + 文件下载 / 解析 worker 实现仍属于后续 `knowledge/store` 或 app / 集成任务；本任务只交付纯编排与端口。`groupMessageFilesByKind`、`resolveAttachmentMetadata` 的 HTTP/API 路由与消息组装未做。

**已知差距与刻意取舍**：

1. **JSON delta Go map 键序**：Go `map[string]any` 不保留插入顺序，`encoding/json` 会按 key 排序输出；基线 JS 对象的属性插入顺序在结构上不影响 delta 语义，数组 delta 的索引 /`_` key/`_t` 与 LCS 顺序、`ApplyJSONPatch` 结果均与基线一致（已用基线 `jsondiffpatch@0.7.7` 对多组用例逐结构核对）。不提供有序 JSON 对象类型。
2. **`ResolveDocumentWrite` 的 snapshot 步骤**：Go 核心不包含 Lexical headless editor /worker（不引入 JS 运行时或新依赖），真实 snapshot 生成通过 `MarkdownSnapshotBuilder` 注入；测试用 fake 验证决策与标题剥离，未验证真实 Lexical 节点 ID 稳定性（基线 `editorData.test.ts` 中依赖 `@lobehub/editor` 的断言由后续 worker/editor 集成任务承担）。
3. **Markdown 解析器覆盖**：基线使用 remark/micromark（CommonMark + GFM），本核心为无依赖纯扫描器，覆盖图片、引用定义、代码围栏 / 行内代码 / 缩进代码、转义、HTML 块、实体与常见嵌套括号；极端的 CommonMark 容器（如列表 / 块引用内围栏嵌套定义跨多行、完整 GFM 表格 / 脚注上下文）未做到 micromark 全语法等价，如后续需要逐字节等价应接入 Go Markdown 解析器并补充差分测试。
4. **JS `toLowerCase` 特殊大小写映射**：`normalizeHeadingText` 使用 Go `strings.ToLower`（简单 Unicode 映射），未实现 `İ`→`i\u0307`、`ß`→`SS` 这类 full case folding；标题比较在常见中英文场景与基线一致。
5. **`ParsedFileDocument` 字段子集**：只建模 `content/fileType/filename/metadata/pages/totalCharCount/totalLineCount`（基线 `FileDocument` 的其它字段未逐字段保留），`Pages` 使用 `any` 保留原样或置 `nil`。
6. **`IsOversizedJSONPatch` 数字格式**：实现 JS 数字 `toString` 的常见范围与指数格式（`1e-7` 等）；Go 与 JS 在极端 IEEE754 数值（非 JSON 常规值）上的最短表示理论边界可能有细微差异，不影响 Lexical 文档场景。
7. **顶层 `knowledge/ports.go`**：当前仅原样保留骨架注释，未 re-export core 类型；按任务约束只改 `internal/domain/knowledge/core/**`（以及为 `doc.go` 增加包说明），后续需要跨域消费时再在顶层统一导出。
8. **附件解析的异步 I/O/ 签名实现**：core 中的 `FileURLAccessor` 返回字符串而非内部签名细节；`internal://` 等存储特例、dev/prod 分支（`getFileAccessUrl` 在 dev 走存储 URL）与并行度控制由 app/store 实现决定；core 只保证调用顺序语义、URL 优先级（accessor 返回值非空否则 `file.url`）与并发顺序。`FileProxyURLBuilder` 无内置默认 origin（不读 env），调用方需注入 `APP_URL`/`LOBEHUB_URL`；base 为空时按表达式得到 `/f/{id}`。
9. **Metadata 形状**：`AttachmentFileRecord.Metadata` / `AttachmentParsedDocument.Metadata` 使用 `map[string]any`（JSON object 解码形态）；`ReadAudioDurationMs`/`GetAudioMetadata`/`ReadOriginalCharCount` 对非 map（nil、数组、字符串等）返回空 / 回退，数字识别覆盖 Go 数值类型与 `json.Number`，不把数字字符串当 number。`ChatAudioItem.mimeType` 等可选字符串空值在 JSON 中折叠为省略（resolver 正常路径非空；仅在 metadata.mimeType="" 边界与 JS 对象保留空串有序列化差异）。

## 7. L3-14 chunking 纯规则（`chunking.go`）

| 导出 API | 基线位置 | 语义 |
| --- | --- | --- |
| `ParseChunkingRules` / `ChunkingRules` / `ChunkingService` | `apps/server/src/modules/ContentChunk/rules.ts:1-23` | `;` 分规则、`=` 取前两段、fileType 小写、service trim+小写+白名单过滤，保留重复与空列表 |
| `ResolveChunkingServices` | `apps/server/src/modules/ContentChunk/index.ts:28-31` | 取 fileType 最后一个 `/` 段小写查表，未知 key fallback `['default']`，命中空列表返回空 |
| `ChunkingLoaderType` / `IsChunkingSupported` / `IsChunkingUnsupported` | `src/libs/document-loaders/loaderType.ts:12-60`；`packages/utils/src/isChunkingUnsupported.ts` | 文件名最后段扩展名注册表（`SUPPORTED_LANGUAGES` 优先 `code`，`SUPPORT_TEXT_LIST` 为 `text`），MIME 前缀兜底 |
| `MapDocumentChunks` / `DocumentChunk` / `NewChunkItem` / `ChunkResult` | `apps/server/src/modules/ContentChunk/index.ts:67-81` | worker 结果映射 `{id,index,metadata,text,type:'DocumentChunk'}`，保序 |
| `FileParseError` / `FileParseBudgetError` / `IsSharedLimitFailure` | `apps/server/src/services/fileParse/{failure,errors}.ts`；`packages/file-loaders/src/fileParseBudget.ts` | cause 深度 5 查找首个 parse 错误；共享限制 = `INPUT_TOO_LARGE` 或 budget `sheet-xml/zip-entries/zip-expansion/zip-input` |
| `MaxFileParseSize` / `FileParseSizeLimitErrorMessage` | `packages/const/src/file.ts:26-28` | `64*1024*1024` 与逐字错误消息 |

边界差异：`FileParseError` / `FileParseBudgetError` 目前只以指针实现 `error`（值类型不实现 error，因此不参与类型断言）；`NewChunkItem.ID` 为空时 JSON 省略；`IsChunkingSupported(fileType, name)` 用 `name == nil || *name == ""` 等价基线 falsy 文件名；`strings.TrimSpace` 与 JS `trim` 的极少数 Unicode 空白码点差异同 §6。测试见 `chunking_test.go` 与外部包测试 `exported_api_test.go`。

## 8. User Memory 纯规则（`user_memory.go`）

- 归一/校验层：`activity|context|experience|identity|preference`、`hypothesis|active|superseded|rejected`；`superseded/rejected` 默认不可见（`IsVisibleUserMemoryState`）。
- identity 归一：relationship/type 白名单来自 `packages/types/src/userMemory/shared.ts`，未知值返回 nil（对应基线写 NULL）。
- 查询与列表：分页默认 1/20、上限 100；get-list limit 上限 100；profile 默认 `default`；history ID trim + 1..255 校验。
- 提取任务：`fromDate <= toDate`、5 分钟/topic 超时预算、`TaskTimeout` 文案、metadata 归一化（progress/range/source/control.upstash.workflowRunIds 默认空数组）与 active 状态判定。
- dossier 状态归一：`active|dormant|closed`，未知值回退 `closed`（对齐 `contextStory.toStatus`）。
