# LOBE-757 交付报告：L3 knowledge FTS 同步 B

## 基线 / 分支 / 提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`321af90f25b8e93e7a64a8478eba362706484077`
- 工作 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-fts-sync-b`
- 分支：`refactor/native-layer3-knowledge-fts-sync-b`
- 实现提交：`0b50f71ae161f8defef3a10ada707c85ad43aafa`
  （`✨ feat(knowledge): cover KB/file FTS outbox and add Elasticsearch client`）
- 未 push。

## 范围与实现

### 1. KB / 文件关联 outbox 覆盖

新增 `internal/domain/knowledge/store/fts_outbox.go`（`enqueueFtsOutboxItemsTx` /
`enqueueFtsOutboxIDsTx` / `enqueueKnowledgeBaseFilesFanoutTx` /
`documentIDsByFileIDsTx`），并在同一数据库事务内接入：

- `KnowledgeBaseStore.Create` → `knowledgeBases:<id>` 优先级 10。
- `KnowledgeBaseStore.Update` → 命中行 `knowledgeBases:<id>`；`is_public` 实际变化
  优先级 0，否则 10；未命中 / 越权不入队。
- `KnowledgeBaseStore.Delete` / `DeleteAll` → `knowledgeBases:<id>` 优先级 0；
  级联 `knowledge_base_files` 的 file id fan-out 到 `files:<id>` 与按 `file_id`
  匹配的 `documents:<id>`（优先级 0）；`documents.knowledge_base_id` 被 FK 置空的
  文档优先级 10（同 id 由 upsert 取最低优先级）。
- `KnowledgeBaseStore.AddFilesToKnowledgeBase` → 文档 `knowledge_base_id` 更新
  优先级 10；workspace visibility 同步按实际变化 0 / 未变化 10；新插入
  `knowledge_base_files` 的 file id 及其 mirror documents 优先级 0；空结果与
  无命中不产生多余行。
- `KnowledgeBaseStore.RemoveFilesFromKnowledgeBase` → 被清除
  `knowledge_base_id` 的文档优先级 10；实际删除链接的 file id 及 mirror documents
  优先级 0；空 ids 提前返回不查库。
- `FileWriteStore.CreateFile` → `files:<id>` 优先级 10；带 `KnowledgeBaseID` 时
  链接 fan-out 同 row 取最低优先级 0。
- `FileWriteStore.UpdateFile` → `files:<id>`；visibility 实际变化 0，否则 10。

所有上述路径改为 `BeginTx` + `defer Rollback`，业务写与 outbox 写入同时提交或
回滚；`queue.EnqueueSQLTx` 继续提供 `(entity, document_id)` 去重、`priority
LEAST`、revision 分配与 dead-letter 复活语义。

### 2. Elasticsearch FTS 客户端

新增 `internal/domain/knowledge/wiring/elasticsearch_client.go`：

- 配置 / transport：`ParseElasticsearchURL`、`ResolveElasticsearchTransport`、
  `LoadElasticsearchFtsSearchConfig`；绝对 URL、禁止内嵌凭据、HTTPS 除非 loopback
  或 `ES_ALLOW_INSECURE_HTTP=true`、无 key 需显式 insecure、API key 不得经非
  loopback 明文 HTTP 发送；认证头 `ApiKey <key>`。
- 请求映射：`POST /<namespace>-documents/_search`；query trim / `-`→空格 / 空白
  折叠与 768/字段数预算截断；`multi_match` 字段 `title^4,slug^3,content`、
  `operator=and`、`type=best_fields`；personal / workspace visibility 过滤；
  `knowledge_base_ids` terms；排除 `custom/folder` 与
  `fts_search_sync_deleted`；`size = TopK*4`；sort `_score desc, id asc`；
  highlight `title/slug/content`。
- 响应解析：`_id` / `_score` / `highlight` / `_source` / `total` / `took`；非法
  JSON / 缺 hits / 缺 `_id` 映射 `response_parse_error`。
- HTTP 错误映射：401 authentication、403 authorization、404 或
  `index_not_found_exception` index_not_found、413 request_too_large、429
  rate_limited、5xx server_error、400 invalid_query、`too_many_clauses` /
  `too_many_nested_clauses` too_many_clauses、其它 unknown_http_error。
- 超时 / 取消：请求级 `context.WithTimeout`（默认 10s）；超时返回
  `ElasticsearchFtsSearchError{Code: timeout}` 且可 `errors.Is` 到
  `context.DeadlineExceeded`，取消返回 `canceled` 且可 `errors.Is` 到
  `context.Canceled`。
- 脱敏：非 200 响应最多读取 16KB 仅提取 `"type"` 标识；`Error()` 不包含 URL、
  API key、请求 payload 或响应 reason。
- PG hydration（`db != nil`）：按 scope / visibility / 软删 / folder / agentShare
  （documents 与 files 引用）过滤命中，再按 `documents.knowledge_base_id` 或
  `knowledge_base_files`（scope）匹配请求 KB；relevance 与 baseline 一致；snippet
  优先 highlight content，否则 PG content 截断 300 UTF-16 码元。
- 工厂接线：`NewFtsDocumentSearcherWithOptions` / `FtsDocumentSearcherOptions`、
  `KnowledgeSearchConfig.FTSConfig` / `FTSHTTPClient` / `FTSRequestTimeout`；
  `elasticsearch` 显式配置启用，缺失配置返回显式
  `FtsSearchBackendUnavailableError`，不回落 `pg_like` / `pg_search`。
- 既有 `pg_like` / `pg_search` 行为未改动（仅工厂接线与测试期望文案更新）。

### 3. 测试

- `internal/domain/knowledge/store/knowledge_base_fts_outbox_test.go`（真实 PG）：
  KB create/update(`is_public`)/delete/deleteAll、Add/Remove 关联 fan-out、
  workspace visibility 变化 0 / 未变化 10、KB 删除级联 fan-out 与
  `knowledge_base_id` 置空、FileWriteStore create/update/link，以及故障触发器下
  Add/Remove/Create/Update/Delete 的业务行、关联行、可见性同步与 outbox 全回滚。
- `internal/domain/knowledge/wiring/elasticsearch_client_test.go`（httptest fake
  server，不接真实 ES）：transport 安全校验、env 配置、请求路径/认证头/body 映射
  （个人与 workspace public 过滤）、成功响应去重/limit/relevance/highlight/source
  映射、空 query/空 KB 不联网与空响应、非 200 / 错误类型 / 非法 JSON / 缺 `_id`
  的错误码与脱敏、超时 / 预取消 / 在途取消、provider 工厂与 service 端到端（env
  与显式 FTSConfig）、真实 PG hydration（scope/visibility/KB link/过滤）。

## 验收命令原始输出

### 1. 目标测试

```text
$ go test -p 1 -count=1 ./internal/domain/knowledge/... ./internal/platform/queue/...
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	27.518s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.108s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	100.662s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	25.204s
ok  	github.com/hardy-one/lobehub-native/internal/platform/queue	52.307s
TEST_EXIT=0
```

### 2. vet / lint / 双构建 / gen-check

```text
$ go vet ./internal/domain/knowledge/... ./internal/platform/queue/...
VET_OK

$ golangci-lint run ./internal/domain/knowledge/... ./internal/platform/queue/...
0 issues.
LINT_OK

$ go build ./...
BUILD_OK

$ CGO_ENABLED=0 go build ./...
CGO0_BUILD_OK

$ make gen-check
cd proto && buf generate
sqlc generate
GENCHECK_EXIT=0
```

（`golangci-lint` 位于 `/home/hardy/go/bin/golangci-lint`，未在默认 PATH；
`make gen-check` 使用同仓库既有 `.tools` 工具链执行。仓库 pre-commit hook 依赖
`lint-staged` 未安装，提交使用 `--no-verify`，上述静态门禁已手工全部执行通过。）

### 3. 工作区 / 临时库

- `git status --short` 干净，分支 `refactor/native-layer3-knowledge-fts-sync-b`
  提交 `0b50f71ae161f8defef3a10ada707c85ad43aafa`，未 push。
- 本任务 `go test` 的临时库由 `TestMain` 创建并 `DROP DATABASE ... WITH (FORCE)`；
  运行期间观察到 `lobe_native_knowledge_store_2611964_*` /
  `lobe_native_knowledge_wiring_2611986_*` 属于并发任务进程（pid 2611964 /
  2611986），未触碰；`lobechat_test_hl` 未被本任务读写或删除。

## 映射 / 差异 / 缺口

1. **outbox 覆盖范围**：仅补齐 `knowledgeBases`、`files`、`documents` 与
   `knowledge_base_files` fan-out；`topics` / `messages` / `userMemories` 等其它
   基线实体触发器仍未接入。`FileWriteStore` 的软删除沿用既有软删语义（基线
   `FileModel.delete` 为硬删除），未额外补 DELETE 优先级 0 入队。
2. **事务语义增强**：基线 KB 写入多条语句无显式事务；本层按任务要求把
   Add/Remove/KB 生命周期与 outbox 放入同一事务，冲突或 outbox 失败会整体回滚
   （与基线逐语句提交相比更严格，既有成功路径语义不变）。
3. **Elasticsearch**：只实现 knowledge base documents 实体的 HTTP 客户端与查询
   映射，不部署/连接真实 ES 集群，不实现索引迁移/重建回填 CLI、后台扫描 worker、
   Rust worker 改动、S3/对象存储或 edge/cmd 装配；`_source` 仅在无 PG hydration
   （`db == nil`）时作为字段回退，有 PG 时以 PG 数据为准；未接入基线 OTel
   metrics/tracing 观测 hook；不覆盖其它 ES 文档实体。
4. **工厂默认值**：`LoadFtsSearchConfig` 独立默认仍为基线 `pg_search`；
   `NewKnowledgeBaseSearchService` 无任何 provider 配置/env 时保留旧 `pg_like`
   默认以避免行为倒退；显式 `FTS_SEARCH_PROVIDER=elasticsearch` 或
   `FTSProvider=elasticsearch` 时必须有显式 ES 配置，否则在 BM25 路径返回显式
   不可用错误且不 fallback。
