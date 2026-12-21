# LOBE-784 交付报告：L3 knowledge 向量入库 D（chunks 自动 embedding 与 embedding 落库）

## 基线 / 分支 / 提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`42dfcf782aae5b4d39f55f1675f9d02fd8ecd52b`（启动前已确认，未写主线）
- 工作 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-embedding-d`
- 分支：`refactor/native-layer3-knowledge-embedding-d`
- 实现提交：`8696cf810009bc3787686dbd604cf5e63f895a10`
  （`✨ feat(knowledge): auto-embed ingested chunks into embedding store (LOBE-784)`）
- 报告随后以 docs 提交入库；未 push。交付时 `git status --porcelain` 为空。

## 1. 交付范围

1. **应用层分批 embedding 编排**（`app/chunk_embedding.go`）
   - `ChunkEmbeddingService.EmbedChunks`：按 `DefaultEmbeddingBatchSize=50`、
     `DefaultEmbeddingConcurrency=10`（均可配置）分批并调用注入的
     `SearchEmbeddingGenerator.Embed`；`EmbeddingParams` 新增 `Inputs []string` 批量输入
     （非空优先于单文本 `Input`），携带 UserID/WorkspaceID/Provider/Model/Dimensions=1024/
     Trigger=`file_embedding`。
   - 写库前显式校验：向量数量 == 批大小、每维 1024、元素有限（拒绝 NaN/Inf）；错误类型
     `EmbeddingCountMismatchError` / `EmbeddingDimensionMismatchError` /
     `EmbeddingInvalidValueError`，坏批不调用 writer。
   - 任一批失败记录首错、取消同批 in-flight provider 调用并停止调度后续批次；调用方
     context 取消/超时返回原始 `ctx.Err()`；批次成功后经 `ChunkEmbeddingWriter` 原子写入。
2. **Store 扩展**（`store/embedding_store.go`、`store/chunk_store.go`）
   - `EmbeddingStore.BulkUpsert`：单事务分批（500/批）`ON CONFLICT (chunk_id) DO UPDATE
     SET embeddings, model WHERE user_id/workspace_id 匹配`；保留原行 id/client_id，重复运行
     不新增、内容/模型变化原地更新、跨作用域不覆盖；同批重复 chunk id 拒绝；维度/有限值
     复用 `encodeEmbeddingVector` 校验，失败整批回滚；`BulkCreate` 的 `DO NOTHING` 语义不变。
   - `ChunkStore.GetChunksTextByDocumentID`：读取 `document_chunks` 关联 chunks，排序、过滤空
     文本、Table `text_as_html` 后缀与基线 `getChunksTextByFileId` 一致，应用 caller scope
     与软删文档过滤。
3. **Ingest 接线**（`wiring/knowledge_ingest.go`、`wiring/knowledge_ingest_embedding.go`）
   - `KnowledgeIngestService` 新增选项：`WithIngestEmbeddingGenerator`、
     `WithIngestAutoEmbedding`、`WithIngestEmbeddingWriter`、`WithIngestEmbeddingBatchSize`、
     `WithIngestEmbeddingConcurrency`、`WithIngestUserSettingsReader`、
     `WithIngestDeploymentFilesConfigReader`。
   - parse-to-chunks 成功且自动 embedding 开启时，复用 `app.ChunkService.AsyncEmbeddingFileChunks`
     创建 `embedding` async task、写 `files.embedding_task_id`，经
     `TriggerEmbeddingChunks` 同步执行 embedding；chunk task 保持 `success`，embedding 失败
     记录在 embedding task（`EmbeddingError` / `ServerError` / `TaskCancelled` / `TaskTimeout`）。
   - 模型/provider 解析复用 `app.ResolveFileEmbeddingModel`（personal `user_settings`.
     `system_agent.fileEmbedding` 优先，workspace/缺省走 `DEFAULT_FILES_CONFIG`，回退
     `text-embedding-3-small`/`openai`）；成功写 task `duration` 与 metadata
     `model/provider/dimensions/chunkCount/batchCount/batchSize/concurrency/trigger`。
   - 新增 `KnowledgeIngestService.EmbedFileChunks` 支持不重新分块的重跑/重试；`IngestResult`
     增加 `EmbeddingTaskID` / `EmbeddingTaskStatus`；`app.AsyncTaskUpdateParams` 增加
     `Duration *int` 并由 `wiring.AsyncTaskStore.Update` 落库。
   - 关闭配置（`WithIngestAutoEmbedding(false)` 或未注入 generator）保持旧行为：不建
     embedding task、不写 embeddings、不调用 provider，直接 trigger/`EmbedFileChunks` 返回
     `ErrIngestEmbeddingTriggerUnavailable`。
4. **Provider 批量协议**（`wiring/embedding_provider.go`）
   - `OpenAICompatibleEmbeddingProvider.Embed` 在 `params.Inputs` 非空时发送 JSON 数组
     `input`，单文本 `Input` 搜索路径语义不变。
5. **测试**（真实 PG + fake embedding，无外网）
   - `wiring/knowledge_ingest_embedding_integration_test.go`：
     - 落库/幂等/更新/re-chunk；
     - 模型解析（personal 覆盖、workspace 部署默认、代码默认回退、workspace 隔离）；
     - 配置关闭与缺 generator 的显式错误；
     - 维度不匹配（1023 vs 1024）零写入与重试；
     - batch 失败（首批保留、失败批零写入、task 错误）与重试；
     - 取消（`context.Canceled`）与超时（`context.DeadlineExceeded`）传播、
       `TaskCancelled`/`TaskTimeout` 与零写入。
   - `app/chunk_embedding_test.go`、`store/embedding_store_test.go`、
     `store/chunk_store_test.go`、`wiring/embedding_provider_test.go` 覆盖批次/校验/并发上界/
     upsert/scope/回滚/文档文本/批量请求。

## 2. 基线映射

| 本仓库 | 基线 `/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`） | 映射 / 差异 |
| --- | --- | --- |
| `TriggerParseFileToChunks` 成功分支 → `ChunkService.AsyncEmbeddingFileChunks` | `apps/server/src/routers/async/file.ts:473-489`（`CHUNKS_AUTO_EMBEDDING` 后触发 embedding task） | chunks + `document_chunks` 落库且 chunk task `success` 后自动触发；本实现用 `WithIngestAutoEmbedding` 选项替代 env 开关 |
| `app.ChunkEmbeddingService.EmbedChunks` | `file.ts:160-245` `embeddingChunks`；`packages/env/src/file.ts:49-50`（batch 50 / concurrency 10） | 分批 + 有界并发 + 首批失败取消 siblings 并停止后续；`stopped` 语义以 derived context + 首错记录实现 |
| 向量校验（数量/维度/有限值） | 基线由 provider 与 `vector(1024)` 列约束兜底 | 写库前显式校验并返回 typed error，坏批零写入，不依赖数据库报错才发现 |
| `embeddingStoreWriter` → `EmbeddingStore.BulkUpsert` | `packages/database/src/models/embedding.ts:31-44` `bulkCreate`（`ON CONFLICT (chunk_id) DO NOTHING`） | 基线重复运行不重复插入但不更新既有行；本实现新增 `BulkUpsert`（`DO UPDATE SET embeddings, model` + scope 条件）满足「重复不重复插入、内容/模型变更时更新」，`BulkCreate` 保持不变 |
| `embeddingChunkTexts` → `GetChunksTextByDocumentID`（回退 `GetChunksTextByFileID`） | `packages/database/src/models/chunk.ts:127-138` `getChunksTextByFileId` | ingest 写 `document_chunks`；新增文档版读取（排序/空文本过滤/Table `text_as_html` 拼接一致），无文档 chunks 时回退 `file_chunks` |
| `app.ResolveFileEmbeddingModel` + `UserSettingsStore` + `EnvDeploymentFilesConfigReader` | `apps/server/src/services/knowledgeBase/fileEmbeddingModel.ts`、`DEFAULT_FILES_CONFIG` | personal 完整 pick 优先；workspace/缺 pick 走部署 `embedding_model`；缺失回退 `text-embedding-3-small/openai` |
| `TriggerEmbeddingChunks` 状态机 | `file.ts:160-270` + `AsyncTaskModel` | `pending → processing → success/error`；成功写 `duration` + metadata；失败写 `{name,body:{detail}}`，错误类型对齐基线 |
| `KnowledgeIngestService.EmbedFileChunks` | `ChunkService.asyncEmbeddingFileChunks` / 手动 `file.embeddingChunks` 重试 | 不重新分块的重跑/重试；upsert 幂等；失败态在返回的 embedding task 上可见 |
| `OpenAICompatibleEmbeddingProvider` 批量 `input` | `runtime.embeddings({ input: chunks.map(c => c.text), dimensions: 1024, model })` | 批量请求发送 JSON 数组；搜索单文本 `Input` 保持不变 |

## 3. 未实现 / 范围外（缺口）

- **真实外部 embedding provider 网络调用**：本任务使用 fake embedding generator；只补充了
  OpenAI-compatible adapter 的批量协议支持，不做真实外网调用/凭据测试。
- **后台 River 调度/重试队列**：embedding 在 ingest 调用内同步执行（任务状态完整落库），
  不创建后台重试 job。
- **Embedding quota 中间件**（`checkEmbeddingUsage`）、tracing/billing/usage hooks：不在范围。
- **向量 ANN 索引重建、混合检索评分调优**：不在范围；pgvector 精确检索沿用既有实现。
- **`file_chunks` 写入**：ingest 仍只写 `document_chunks`（沿用 LOBE-777 差异），embedding
  以 `document_chunks` 为准并在缺失时回退 `file_chunks`。
- **取消 in-flight 的 30s grace 等待**：基线在报错前最多等待 30s 让已开始的 batch 结束；
  本实现通过 derived context 立即取消并依赖 PostgreSQL 事务回滚，未实现 grace 等待。
- **用户记忆/Expertise 自动抽取、edge/cmd 装配**：不在范围。

## 4. 验收命令原始输出

以下命令在实现提交 `8696cf810009bc3787686dbd604cf5e63f895a10` 上执行（工作树内容与提交一致）。

```text
$ go test -p 1 -count=1 ./internal/domain/knowledge/...
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	30.500s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.063s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	103.449s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	24.643s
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
OVERALL_EXIT=0
```

补充：

- `golangci-lint` 使用 `/home/hardy/go/bin/golangci-lint`（`which` 不在默认 PATH）。
- `make gen-check` 使用主线 worktree `.tools/bin`、`.tools/cargo/bin` 与
  `tools/ts/node_modules/.bin` 中的固定版本工具（`buf`/`sqlc`/protoc 插件/TS 插件）。
- 测试临时库前缀 `lobe_native_knowledge_{api,store,wiring}_*`，各包 `TestMain` 在结束时
  `DROP DATABASE ... WITH (FORCE)` 并校验本 run 前缀无残留，不创建/读取/删除
  `lobechat_test_hl`。
- 最终数据库检查（`docker exec lobe-postgres psql -U postgres -Atc ...`）：

```text
SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_knowledge_%' ORDER BY 1
（0 行，输出为空）

SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'
lobechat_test_hl
```

- worktree 检查：`git status --porcelain` 为空（docs 报告提交后），分支
  `refactor/native-layer3-knowledge-embedding-d`，未 push。
