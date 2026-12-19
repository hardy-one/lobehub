# knowledge/core — 文档与文件纯规则核心（L3-7 knowledge core A）

本目录把基线 `knowledge` 域中**文档/文件纯规则切片**移植为无 I/O 的 Go 核心包：文档编辑数据规则、文档 JSON diff、父子关系守卫、写入额度规则、文件引用提取、内联图片提取/解析，以及解析文档截断规则。所有基线事实来自只读基线 `/home/hardy/Workspace/LobeHub/lobehub`（`next`，按 LOBE-608 冻结 `5270b46b30a`），行号即该 commit。

`internal/domain/knowledge/core` 禁止 I/O / 存储依赖（`.golangci.yml` 的 `domain-core-pure` depguard 规则覆盖 `**/internal/domain/*/core/**`）。所有需要 DB、worker 或 URL 签名的步骤都抽象成接口，由后续 `store` / `app` 实现，测试用 fake 覆盖。没有改动其它域、proto、DB 迁移或路由。

## 1. 模块与导出 API

| 文件 | 导出 API | 职责 |
| --- | --- | --- |
| `constants.go` | `CustomDocumentFileType` / `CustomFolderFileType` / `HTMLDocumentFileType` / `DocumentCharLimitExceeded` | 基线常量（`@lobechat/const`、`@lobechat/types`） |
| `editor_data.go` | `IsValidEditorData`、`ExtractMarkdownH1Title`、`StripTitleHeading`、`CountEditorDataText`、`MeasureDocumentCharCount`、`ResolveDocumentWrite`、`MarkdownSnapshotBuilder`、`MarkdownSnapshotBuilderFunc`、`MarkdownEditorSnapshot`、`ResolveDocumentWriteParams`、`ResolvedDocumentWrite`、`ErrMarkdownSnapshotBuilderRequired` | Lexical editorData 校验/文本计数（UTF-16 码元）、Markdown H1 提取、标题重复去重、写入解析决策 |
| `json_diff.go` | `JSONDelta`、`CreateJSONPatch`、`ApplyJSONPatch`、`IsOversizedJSONPatch` | 与基线 jsondiffpatch 配置一致的 JSON 结构化 diff / patch / 体积判定 |
| `parent_guard.go` | `DocumentParentRejection`、五个拒绝码常量、`DocumentParentError`、`AsDocumentParentError`、`IsDocumentParentRejection`、`DocumentParentRecord`、`DocumentLookup`、`DocumentParentInput`、`AssertValidDocumentParent`、`FileParentTarget`、`FileParentInput`、`FileParentLookup`、`AssertValidFileParent` | 文档/文件父子关系守卫（同一知识库、父节点必须是 folder、禁止自环与祖先环；fileBacked 例外） |
| `write_limit.go` | `DocumentWriteSource` 三常量、`DocumentCharLimitErrorData`、`DocumentCharLimitError`、`FormatDocumentCharLimitMessage`、`CheckDocumentCharLimitParams`、`CheckDocumentCharLimitResult`、`DocumentCharLimitChecker`、`DocumentCharLimitCheckerFunc`、`UnlimitedDocumentCharLimitChecker`、`AssertDocumentWriteWithinLimitParams`、`AssertDocumentWriteWithinLimit`、`GetDocumentCharLimitErrorData` | 每文档字符额度纯规则、错误数据与错误读取 |
| `file_references.go` | `FileLookupScope`、`FileURLRow`、`FileIDLookup`、`CollectAttachmentUrlsFromEditorData`、`ExtractProxyFileID`、`ExtractStorageKeyFromURL`、`ResolveFileIDsFromURLs`、`ExtractFileIDsFromEditorData`、`ErrFileIDLookupRequired` | Lexical 附件 URL 提取、`/f/{id}` 代理 URL 解析、legacy 预签名 URL→S3 key→fileId（通过接口注入查询） |
| `inline_images.go` | `InlineImage`、`AttachmentMetadata`、`AttachmentMetadataLookup`、`IsModelImageFileType`、`CollectMarkdownImageUrls`、`ResolveInlineImages`、`ErrAttachmentMetadataLookupRequired` | Markdown 内联图片纯提取（代码/转义/围栏/引用定义/实体）、模型可读图片 MIME 过滤、内联图片解析流水线 |
| `parsed_file_cap.go` | `ParsedFileContentMaxChars`、`ParsedFileDocument`、`CapParsedFileDocument`、`StripPageWrappers` | 解析文件字符上限、UTF-16 代理对安全截断、PDF `<page>` 截断闭合与 wrapper 剥离 |
| `doc.go` | 包注释 | 模块说明与无 I/O 约束 |

## 2. 基线 file:line 对照

| 本仓库 | 基线位置 | 语义 |
| --- | --- | --- |
| `editor_data.go` `IsValidEditorData` | `src/libs/editor/isValidEditorData.ts:1-11` | 非 null 对象且 `root.type === 'root'`、`root.children` 非空数组 |
| `editor_data.go` `ExtractMarkdownH1Title` | `packages/database/src/models/agentDocuments/filename.ts:36-52` | 跳过前导空行，匹配 `^ {0,3}#[ \t]+(\S.*)$`，剥离标题与后续空行；无 H1 原样返回 |
| `editor_data.go` `normalizeHeadingText` / `isTitleHeading` / `StripTitleHeading` | `apps/server/src/services/document/editorData.ts:21-26`, `:33-44`, `:54-59` | 去尾部 `#`、压缩空白、小写；标题相等或“短文本 + 非字母数字后缀”才视为同一标题 |
| `editor_data.go` `ResolveDocumentWrite` | `apps/server/src/services/document/editorData.ts:77-90` | HTML 丢弃 editorData → 合法 editorData 原样保留 → 无 content/folder 原样返回 → 去标题标题后用 builder 生成 snapshot |
| `editor_data.go` `CountEditorDataText` / `MeasureDocumentCharCount` | `apps/server/src/services/document/editorData.ts:96-121`；`apps/server/src/services/document/index.ts:209,819-822` | 遍历 `text`/`code` 字段，UTF-16 码元计数；服务层取 `max(content.length, countEditorDataText)` |
| `json_diff.go` 全部 | `apps/server/src/services/document/diff/json.ts:4-65` | `createHashComparable` 递归排序并跳过 `id`/`text`；`stableStringify`；`detectMove:false`、`includeValueOnMove:false`、`cloneDiffValues:structuredClone`、`objectHash`；`createJsonPatch`/`applyJsonPatch`/`isOversizedJsonPatch` |
| `parent_guard.go` 错误码/错误结构 | `apps/server/src/services/document/parentGuard.ts:13-28` | 五类 `DOCUMENT_PARENT_*` 拒绝码，message = code，附带 `parentId` |
| `parent_guard.go` 输入/文档守卫 | `apps/server/src/services/document/parentGuard.ts:30-80` | `documentId` 自环 → `findById` 存在性 → library 一致性（`fileBacked && !knowledgeBaseId` 例外）→ library 行的 folder 规则 → 祖先环 |
| `parent_guard.go` 文件守卫 | `apps/server/src/services/document/parentGuard.ts:89-98` | `parent.fileId === fileId` 自环短路；否则 `isFileOnParentChain(fileId, parent.id)` |
| `write_limit.go` 常量/类型/消息/断言/读取 | `packages/types/src/document/writeLimit.ts:6,12,15-22`；`apps/server/src/services/document/writeLimit.ts:10-19,27-34,41-64,67-74`；`packages/business-server/src/document/writeLimit.ts:3-26` | 默认 `source=user`；system 或 `charCount <= previousCharCount` 跳过；拒绝时产出 `DocumentCharLimitErrorData` 与逐字一致的提示；默认 `checkDocumentCharLimit` 永不限制 |
| `file_references.go` 节点遍历/URL 规则 | `apps/server/src/services/file/extractFileIdsFromEditorData.ts:23-136` | 正则 `/\/f\/([\w-]+)(?:[/?#]|$)/`；image/block-image 取 `src`，file 取 `fileUrl`；缺省状态视为 uploaded；legacy URL pathname 去前导 `/` 作 key；按 URL 顺序去重；同 key 多行取首个 |
| `inline_images.go` 提取/MIME/解析 | `apps/server/src/services/file/inlineImages.ts:12-50`；`packages/database/src/models/message/attachments.ts:148-161`；`apps/server/src/services/agentRuntime/finalReplyImages.ts:5-22` | `![` 快速短路；CommonMark 图片/引用图片收集与定义先到先得；模型图片 MIME 白名单；排除已有附件后只保留有 URL 的可读图片 |
| `parsed_file_cap.go` 全部 | `apps/server/src/services/document/parsedFileCap.ts:13,17,25-35,41-59,65-71`；`packages/prompts/src/textWindow/index.ts:81-88` | 5,000,000 字符上限；`sliceHead` 不拆分 UTF-16 代理对；PDF 截断页闭合/半开标签丢弃；非 PDF 保留字面量 `<page`；截断时丢弃 pages 并记录 metadata；wrapper 剥离 |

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
2. `source == "system"` 或 `charCount <= previousCharCount`（含相等/缩短）直接通过，不调用 quota checker。
3. 调用 `DocumentCharLimitChecker.CheckDocumentCharLimit`（nil checker 等价基线默认实现 `UnlimitedDocumentCharLimitChecker`，永不限制）；checker 返回 error 原样传播。
4. `Allowed=false` 时返回 `*DocumentCharLimitError`，`Data{Actual: charCount, Code: DocumentCharLimitExceeded, Limit: result.Limit, Plan: result.Plan}`；`Plan` 为空时 JSON 省略且消息不含 plan 片段。
5. `FormatDocumentCharLimitMessage` 逐字对齐基线；数字用 `%d` 普通十进制，不带千分位，避免被工具错误分类误判为 HTTP 状态码。
6. `GetDocumentCharLimitErrorData(err)` 只识别 `*DocumentCharLimitError` 且 `Data.Code == DocumentCharLimitExceeded`（支持 wrapped error）；其它 error/错误 code 返回 `false`。

### 3.3 JSON diff 边界

- 相同文档返回 `nil` delta（基线 `undefined`）。
- 基本类型变化：`[old, new]`；新增：`[new]`；删除：`[old, 0, 0]`；类型变化 / 数组与对象互换：`[old, new]`。
- 数组 diff 使用 jsondiffpatch 同款 LCS + `objectHash`（递归跳过 `id`/`text`，对象 key 排序，稳定 JSON 序列化）；`detectMove=false`，因此删除+新增不会输出 move（`[old,new,3]`）。相同长度、语义匹配但内部字段变化的数组输出数字索引子 delta + `_t:"a"`，不降级成 `_index` 删除。
- 数组 patch 先按旧索引逆序删除，再按新索引升序插入，最后应用修改；支持读取已有 move delta。
- `ApplyJSONPatch` 深拷贝 base 后应用，不修改 base；`CreateJSONPatch` 的 diff 值也深拷贝，不受之后修改 current 影响。
- `IsOversizedJSONPatch` 使用 UTF-16 码元长度比较（对齐 JS `String#length`），字符串转义与数字格式按 JS `JSON.stringify` 语义实现。

### 3.4 文件引用 / 内联图片边界

- `CollectAttachmentUrlsFromEditorData` 先序递归；未知节点仍继续遍历 children；节点自身状态非 `undefined` 且非 `"uploaded"`（含 `loading`/`error`/`null`）时不收集该节点 URL，但 children 仍访问。
- legacy 提取：仅接受绝对 URL（有 scheme）；使用 WHATWG 风格 pathname（保留百分号编码）去掉前导 `/`；proxy URL 优先走正则，不触发 `FileIDLookup`；没有可用 key（如 `not-a-real-url`、空 path）时跳过并保持 `[]`。
- `ResolveFileIDsFromURLs` 仅在存在非 proxy key 时调用 lookup 一次，key 去重且保持出现顺序；结果按 URL 顺序去重；同 key 多行取第一行 id。
- `CollectMarkdownImageUrls`：忽略围栏代码块（``` / ~~~、可更长 fences）、行内代码（含跨多反引号、未闭合反引号按文本继续）、反斜杠转义、缩进代码块与常见 HTML 块；支持 inline image、完整/折叠/快捷引用图片、引用定义先到先得、跨行定义 destination、HTML 实体与反斜杠转义解码、包围括号 destination 与 title、`<>` 空 destination 仍返回 `""`。
- `ResolveInlineImages`：无图片不触碰 lookup；排除 `excludeIds` 后为空则不调用 metadata lookup；metadata 过滤为 `IsModelImageFileType`（`image/gif|jpeg|jpg|png|webp`，去参数/大小写/空白）且 `URL != ""`。

### 3.5 EditorData / 解析文档边界

- `IsValidEditorData` 对 `nil`/数组/空对象/缺 root/`root.type != "root"`/空或非数组 children 返回 false；旧版 CLI `{type:"doc", content}` 视为无效，`ResolveDocumentWrite` 会走 snapshot builder。
- `CountEditorDataText` 对所有可遍历节点累加 `text`/`code` 字符串的 UTF-16 码元（非 BMP 字符计 2）；无效 editorData 返回 0；嵌套 children 递归；未知节点与 nil 子节点不 panic。
- `ExtractMarkdownH1Title` 仅在行首 0–3 空格 + `#` + 空格/tab + 非 JS 空白的标题时生效；4 空格/tab 缩进不是标题；`##` 不是 H1；无标题时返回原始内容（保留原换行风格）；命中标题后返回行以 `\n` 连接。
- `CapParsedFileDocument` 超过 5,000,000 UTF-16 码元才截断；截断不拆分高代理对；PDF 页截断按 `<page` / `</page>` 位置闭合或丢弃半开标签，输出不超过上限；非 PDF 不处理字面量 `<page`；截断后 `Pages=nil`、metadata 包含 `originalCharCount` 与 `truncated:true` 且不修改输入 metadata map。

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

`resolveAttachments.ts` 的核对结论：`resolveAttachmentsByFileIds` / `resolveAttachmentMetadata` 依赖 `FileModel`、`DocumentService.parseFile`、签名 URL 与 DB，整体延后到 knowledge store/app 层；本 core 仅保留 `AttachmentMetadata`（id/fileType/url）与 `AttachmentMetadataLookup` 端口，满足 `resolveInlineImages` 的纯规则边界，不引入 DB/signing。

## 5. 测试覆盖

全部离线、无 `t.Skip`、无 sleep/网络，使用表驱动与 fake：

- `editor_data_test.go`：`IsValidEditorData` 12 组畸形/边界输入；`ExtractMarkdownH1Title` 16 组（空文档、CRLF、缩进代码、Unicode 标题、空标题等）；`StripTitleHeading` 9 组（大小写/空白/尾部 `#`/Unicode 后缀/词边界/数字后缀）；`CountEditorDataText` 嵌套、代码块/math、未知节点、UTF-16 代理对、无效输入；`MeasureDocumentCharCount`；`ResolveDocumentWrite` 10 组（合法/旧 CLI 形状/仅 content/folder/metadata-only/HTML/标题剥离/空 content/错误传播/缺 builder），fake `MarkdownSnapshotBuilder` 校验调用入参与短路。
- `json_diff_test.go`：基线 4 个用例（数组删除/插入/重 key 语义对齐/相同返回 nil）；对象增删改与 null；数组原语/头尾插入删除/空数组往返/子序列；`id`/`text` 哈希忽略；base/patch 深拷贝隔离；nil patch、非法 delta 错误、move 应用；`IsOversizedJSONPatch` 阈值与 UTF-16 长度。
- `parent_guard_test.go`：文档守卫全部基线用例 + library folder for file-backed note + 错误传播；fake 记录 `FindByID`/`IsAncestorOf` 调用次数与参数，断言判定顺序和短路；文件守卫自环/祖先环/错误传播。
- `write_limit_test.go`：额度拒绝的结构化数据/逐字消息/checker 参数；allowed；system 跳过；不增长/相等跳过；超限文档继续增长时检查；checker error 传播；nil checker 默认不限制；消息无千分位；`GetDocumentCharLimitErrorData` wrapped/非法 code/其它 error。
- `file_references_test.go`：附件 URL 收集（空输入/嵌套/状态/未知节点/image+block-image+file/子节点仍访问/status null）；proxy 正则与 legacy key 表驱动；`ExtractFileIDsFromEditorData` 基线全部场景（proxy 不查库、legacy lookup、混合去重、同 key 多行首行、不可解析 URL、非 uploaded、lookup error、缺 lookup）；`ResolveFileIDsFromURLs` 顺序/去重 key/空输入。
- `inline_images_test.go`：基线 3 组提取用例 + 引用定义/先到先得/后置定义/围栏忽略/转义/代码 span/嵌套 alt/括号与 title/波浪线与长 fence/未闭合反引号；额外边界（blockquote 定义、缩进代码、段落后的伪定义、HTML 块、空 destination、实体解码、跨行定义、下一行 title）；`IsModelImageFileType` 白名单；`ResolveInlineImages` 基线 4 组 + 顺序/空 URL/排除后不查 metadata/错误传播/缺 metadata lookup。
- `parsed_file_cap_test.go`：基线截断与代理对、PDF 页闭合、半开标签丢弃、部分 closing tag 处理、非 PDF 字面量保留、pages/metadata/lineCount；输入 metadata 不被修改；`StripPageWrappers` 正常/无标签/不完整标签。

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

- DB store（`knowledge/store`）：所有接口的 sqlc/Postgres 实现、事务、树查询 depth 上限（`MAX_DOCUMENT_PARENT_WALK_DEPTH=512` 由 store 实现 `IsAncestorOf` / `IsFileOnParentChain` 保证）、知识库/文件行查询与 workspace 过滤。
- RAG / chunk / embedding / 全文检索与文件解析 worker 接线。
- `document service` 写入流（create/update/move 流程、edit lock、history、autosave、房间投影、事件发布、HTML 清理、KB mirror file、`assertContentsNotInRestrictedKnowledgeBase` 等）；本任务只交付纯规则。
- expertise / memory / knowledge base 管理、资源权限结合（权限判定在 identity core）。
- API / ConnectRPC / proto / 路由 / 生成代码；本任务不修改 proto、DB 或路由，也未在 `internal/domain/knowledge/ports.go` 做顶层 re-export（后续集成任务按需添加）。
- `resolveAttachmentsByFileIds` / `resolveAttachmentMetadata` 的 DB + 解析 + 签名流程，以及 `groupMessageFilesByKind` / `getAudioMetadata` 等未在纯规则依赖链上的看板辅助；`parsedFileCap` 已一并移植。

**已知差距与刻意取舍**：

1. **JSON delta Go map 键序**：Go `map[string]any` 不保留插入顺序，`encoding/json` 会按 key 排序输出；基线 JS 对象的属性插入顺序在结构上不影响 delta 语义，数组 delta 的索引/`_` key/`_t` 与 LCS 顺序、`ApplyJSONPatch` 结果均与基线一致（已用基线 `jsondiffpatch@0.7.7` 对多组用例逐结构核对）。不提供有序 JSON 对象类型。
2. **`ResolveDocumentWrite` 的 snapshot 步骤**：Go 核心不包含 Lexical headless editor / worker（不引入 JS 运行时或新依赖），真实 snapshot 生成通过 `MarkdownSnapshotBuilder` 注入；测试用 fake 验证决策与标题剥离，未验证真实 Lexical 节点 ID 稳定性（基线 `editorData.test.ts` 中依赖 `@lobehub/editor` 的断言由后续 worker/editor 集成任务承担）。
3. **Markdown 解析器覆盖**：基线使用 remark/micromark（CommonMark + GFM），本核心为无依赖纯扫描器，覆盖图片、引用定义、代码围栏/行内代码/缩进代码、转义、HTML 块、实体与常见嵌套括号；极端的 CommonMark 容器（如列表/块引用内围栏嵌套定义跨多行、完整 GFM 表格/脚注上下文）未做到 micromark 全语法等价，如后续需要逐字节等价应接入 Go Markdown 解析器并补充差分测试。
4. **JS `toLowerCase` 特殊大小写映射**：`normalizeHeadingText` 使用 Go `strings.ToLower`（简单 Unicode 映射），未实现 `İ`→`i\u0307`、`ß`→`SS` 这类 full case folding；标题比较在常见中英文场景与基线一致。
5. **`ParsedFileDocument` 字段子集**：只建模 `content/fileType/filename/metadata/pages/totalCharCount/totalLineCount`（基线 `FileDocument` 的其它字段未逐字段保留），`Pages` 使用 `any` 保留原样或置 `nil`。
6. **`IsOversizedJSONPatch` 数字格式**：实现 JS 数字 `toString` 的常见范围与指数格式（`1e-7` 等）；Go 与 JS 在极端 IEEE754 数值（非 JSON 常规值）上的最短表示理论边界可能有细微差异，不影响 Lexical 文档场景。
7. **顶层 `knowledge/ports.go`**：当前仅原样保留骨架注释，未 re-export core 类型；按任务约束只改 `internal/domain/knowledge/core/**`（以及为 `doc.go` 增加包说明），后续需要跨域消费时再在顶层统一导出。
