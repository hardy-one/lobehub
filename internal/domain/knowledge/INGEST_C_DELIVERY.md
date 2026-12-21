# LOBE-777 交付报告：L3 knowledge 入库管线 C（Upload/File → Document → 解析分块 → chunks）

## 基线 / 分支 / 提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`0b1bc558697ff14dd6e3df2fa148ee77d905a29c`（启动前已确认，未写主线）
- 工作 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-ingest-c`
- 分支：`refactor/native-layer3-knowledge-ingest-c`
- 实现提交：`c37875b819eee965daeed06554c661ac77b17a0e`
  （`✨ feat(knowledge): wire upload ingest to documents and chunks (LOBE-777)`）
- 报告/README 随后以 docs 提交入库；未 push。交付时 `git status --porcelain` 为空。

## 1. 交付范围

1. **幂等 Document 创建**（`store/document_ingest.go`）
   - `DocumentStore.FindOrCreateByFileID(ctx, CreateDocumentRecord) (*DocumentRecord, bool, error)`：
     单事务内 `pg_advisory_xact_lock(hashtext('parseFile:' || fileId)::bigint)` 后再按
     `file_id` + scope/visibility/ordinary file provenance/notFileBackedPlaceholder 复查，
     命中返回既有行，否则复用 `createDocumentTx` 插入并同事务写 FTS outbox。
   - `DocumentStore.Create` 抽出 `createDocumentTx` 供 Create 与幂等创建共用，不改变既有
     Create 语义。
2. **上传完成接线**（`api/upload_handler.go`）
   - `UploadServiceHandler` 新增 `ingest *wiring.KnowledgeIngestService`（默认
     `NewKnowledgeIngestService(db)`；`WithUploadServiceIngest` 可替换/关闭）。
   - `CompleteUpload` 在 `uploads.Complete` 成功 settle `files` 后调用
     `IngestUploadedFile(ctx, actor, file.ID, IngestFileOptions{})`；错误经
     `mapUploadError` 返回（新增 `store.ErrFileNotFound` → `NotFound`）。
3. **入库服务与 worker 适配**（`wiring/knowledge_ingest.go`、
   `wiring/document_parse_worker.go`）
   - `KnowledgeIngestService.IngestUploadedFile`：
     - 仅对 `core.ChunkingLoaderType(file.Name) != ""` 的文件入库，其他返回 `Skipped`；
     - 通过 `DocumentStore.FindOrCreateByFileID` 创建/复用 `file_type='custom/document'`、
       `file_id`、`source=file.url`、`source_type='file'`、`parent_id=file.parentId`、
       `title/filename`（metadata title 或去扩展名文件名，fallback `Untitled`）的 Document；
     - 配置了 chunk worker 时通过 `app.NewChunkService` /
       `app.ChunkService.AsyncParseFileToChunks` 建 `chunk` async task（初始
       `processing`，超大文件 `FileTooLargeToParse`/`error`）、写 `files.chunk_task_id`
       并触发 `TriggerParseFileToChunks`。
   - `ingestParseTrigger.TriggerParseFileToChunks` 同步执行基线
     `parseFileToChunks` 流程：读取文件字节（`FileContentReader` 端口）、可选
     `DocumentContentParser`（`ParseDocument`）更新 Document content/pages/metadata/
     total counts、经 `ContentChunk` + `ContentChunkWorker`（真实 `ContentChunkWorker`
     适配 `workerclient.ChunkDocument`）解析分块、空结果记 `NoChunkError`、通过
     `ChunkStore.ReplaceByDocumentID` 在单事务写 `chunks` + `document_chunks`，最后更新
     task `success` / `error`。
   - 新增 `DocumentParseWorker`（`workerclient.ParseDocument` → `core.ParsedFileDocument`，
     空行拼接 blocks、`core.CapParsedFileDocument` 截断、format/block/char/byte metadata）。
   - 扩展 `app.AsyncTaskUpdateParams.Metadata` + `wiring.AsyncTaskStore.Update`，用于把
     非致命 document parse 警告写入 `async_tasks.metadata.documentParseError`。
4. **重放兼容**（`store/file_upload_store.go`）
   - `settledFileMatchesInput` 对 settle 后由 ingest 写入的 `chunk_task_id` /
     `embedding_task_id`：重放请求未显式提供时忽略，显式提供不同值仍返回
     `ErrUploadConflict`，使重复 Complete 在入库后仍幂等成功。
5. **测试**
   - `api/upload_ingest_pg_test.go`（真实 PG 临时库 `lobe_native_knowledge_api_*` +
     loopback fake gRPC `WorkerService` + HTTP `UploadService`）：
     - 成功：Complete → Document 创建/解析内容更新 → chunks + `document_chunks` 落库
       （text/index/type/metadata/page_index）、task `success`、`files.chunk_task_id`；
       worker 执行中观测 task `processing` 且 Document 已创建；重复 Complete 不新增
       document/chunks/task；`RetryParseFileToChunks` 替换 chunks 不重复。
     - 失败：worker gRPC 错误落 `ServerError` + task `error`，`chunks`/
       `document_chunks` 为 0；空 chunks 落 `NoChunkError`。
     - 取消：worker 阻塞时取消 Complete 返回 `Canceled`、task 落 `TaskCancelled`、
       无 chunks；预取消直接 ingest 返回 `context.Canceled` 且不新增任务。
     - 不支持类型（`.bin`）不建 Document/task。
   - `store/document_ingest_test.go`（真实 PG 临时库 `lobe_native_knowledge_store_*`）：
     幂等重放/既有行复用/workspace 复用、4 并发仅一次插入同一 id、非法入参 /
     nil DB / 取消 context。

## 2. 基线映射

| 本仓库 | 基线 `/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`） | 映射 / 差异 |
| --- | --- | --- |
| `CompleteUpload` → `IngestUploadedFile` | `file.upload.ts` / `fileUploadService.model.settle` | 基线上传 settle 后不自动建 Document；本任务按目标要求在 `CompleteUpload` 后同步接线。Complete 本身仍只负责 `files` 结算，重复 Complete 幂等 |
| `DocumentStore.FindOrCreateByFileID` | `apps/server/src/services/document/index.ts:976-1057` `parseFile`：`findByFileId` + `pg_advisory_xact_lock(hashtext('parseFile:' \|\| fileId))` + 事务内复查再 `DocumentModel.create` | 合并为 store 原生方法；字段 `custom/document`、`source=file.url`、`source_type='file'`、`parent_id=file.parentId`、title/filename 规则一致；未新增唯一约束，由 advisory lock 串行化 |
| Document 创建时机 | 基线 `parseFile` 在解析 worker 成功后创建 Document | 本实现先在 Complete 时创建/复用 Document（保证 File→Document 关联与失败态可见），解析成功后再更新 content/pages/metadata/counts；解析失败时保留空内容 Document + error task |
| parse 状态机 | `documents` 无 parse 状态列；`ChunkService.asyncParseFileToChunks` + `AsyncTaskModel` + `files.chunk_task_id` | 完全沿用：初始 `processing`（超大 `error`/`FileTooLargeToParse`）、成功 `success`、失败 `error` + `{name, body:{detail}}`；`AsyncTaskStore.Update` 扩展写 `metadata` 记录非致命 `documentParseError` |
| 解析分块 | `ChunkService.chunkContent` → `ContentChunk` → `chunkContentInWorker` → `ChunkDocument` | 复用既有 `ContentChunk`/`ContentChunkWorker` 真实适配；`DocumentParseWorker` 适配 `ParseDocument`（与基线 `parseFileInWorker` 对应，metadata 仅含 format/blockCount/charCount/byteCount） |
| chunks 落库 | `ChunkModel.bulkCreate(chunks, fileId)` 写 `chunks` + `file_chunks` | 基线 `document_chunks` 无写方法；本实现按任务要求经 `ChunkStore.ReplaceByDocumentID` 单事务写 `chunks` + `document_chunks` 桥接，字段按 schema（`id/text/metadata/index/type/user_id/workspace_id`；`page_index` 从 `location.page/slide/index` 映射）。未写 `file_chunks`（差异，文档按 `document_chunks` 关联） |
| 失败/重试/取消 | `parseFileToChunks` 捕获错误写 `AsyncTaskError`；`NoChunkError`; `FileTooLargeToParse`; `TaskTriggerError` | worker/parse 失败写 task error 且不写 chunks；新增 `TaskCancelled`/`Timeout` 取消语义（detached context 落状态）并传播 ctx error；`RetryParseFileToChunks` 建新 task 并替换 chunks 不重复；只有支持 loader 的文件建任务 |
| Document parse 失败 | 基线对非共享限制失败 `console.warn` 后继续 chunking | 同样继续 chunking，同时写 `async_tasks.metadata.documentParseError`（不静默吞错）；共享限制失败终止并记 `FileTooLargeToParse` |

## 3. 未实现 / 范围外

以下属于任务明确范围外，不作为缺口：

- 真实 Rust lobe-worker 进程/外网调用；本任务使用 loopback fake gRPC `WorkerService` 验证真实
  `workerclient` / `ContentChunkWorker` / `DocumentParseWorker` 适配。
- 真实 S3 对象读写；`FileContentReader` 端口由调用方/测试注入，未改 `platform/storage`。
- embedding 生成、自动 embedding 触发（`TriggerEmbeddingChunks` 显式返回
  `ErrIngestEmbeddingTriggerUnavailable`，不静默成功）、向量索引、语义检索/RAG。
- 后台 River 调度/重试队列；当前在 CompleteUpload 内同步执行 parse-to-chunks。
- 文档评论/分享（后续 LOBE-769 已交付）；edge/cmd 装配（后续 LOBE-763 等已挂载；真实 worker/reader 注入仍由装配层提供）。
- `ChunkDocumentResponse.metadata` 汇总字段（chunk 数量/总字符/字节）仍未消费；
  `file_chunks` 未由本链路写入。

## 4. 验收命令原始输出

```text
=== go test -p 1 -count=1 ./internal/domain/knowledge/... ===
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	27.049s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.005s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	149.386s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	35.519s
EXIT=0

=== go vet ./internal/domain/knowledge/... ===
EXIT=0

=== golangci-lint run ./internal/domain/knowledge/... ===
0 issues.
EXIT=0

=== go build ./... ===
EXIT=0

=== CGO_ENABLED=0 go build ./... ===
EXIT=0

=== make gen-check ===
cd proto && buf generate
sqlc generate
EXIT=0
```

补充：`golangci-lint` 位于 `/home/hardy/go/bin/golangci-lint`（host PATH 缺失）；`make
gen-check` 使用主线 worktree `.tools/bin`、`.tools/cargo/bin` 与
`tools/ts/node_modules/.bin` 中的固定版本工具执行。临时库由各包 `TestMain` 创建并在结束时
`DROP DATABASE ... WITH (FORCE)` 且校验前缀无残留；通过
`docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_knowledge_%'"` 复核输出为空，`lobechat_test_hl` 仍存在。
