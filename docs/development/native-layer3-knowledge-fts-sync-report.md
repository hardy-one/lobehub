> **历史快照**：本文记录 LOBE-741 交付当时的 outbox 触发器范围（documents）。后续 LOBE-757 已补 knowledge_bases / knowledge_base_files / files 覆盖，LOBE-819 已补 messages / topics / user_memories 触发器；当前覆盖矩阵见 `internal/domain/knowledge/FTS_SYNC_B_DELIVERY.md` 与 `docs/development/native-layer3-knowledge-fts-outbox-report.md`。历史门禁证据与数字保持原样。

# L3 knowledge FTS 同步交付报告（LOBE-741）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 基线主仓（语义参照，只读） | `/home/hardy/Workspace/LobeHub/lobehub`（`next`，冻结 `5270b46b30a`） |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`） |
| 基线 SHA | `6fca2da28edb95bc89bcf98ca4ced27b75566607`（`6fca2da28ed`） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-fts-sync` |
| 本任务分支 | `refactor/native-layer3-knowledge-fts-sync` |
| 实现提交 SHA | `3c5a416ec4f52f1144c1fcc5a5358a500329b1e5`（`3c5a416ec4f`） |
| 文档提交 | 本报告作为后续 `📝 docs(knowledge)` 提交；不 push |

主线和基线 worktree 均未写入；本分支从 `6fca2da28edb95bc89bcf98ca4ced27b75566607`
创建，未 push。

## 2. 交付范围

- **Outbox 生产接线**：Document 创建/更新/删除（含 `DocumentWriter` / `RoomWriter` /
  `DocumentDeleter` 与 `DocumentStore` 直接路径）在业务写入的同一 PostgreSQL 事务内
  写入 `fts_search_sync_outbox`（entity `documents`，优先级与基线触发器一致，
  复用既有 Outbox coalesce/revive/revision 语义）。失败、越权或未命中不写 outbox；
  outbox 写入失败时业务写入回滚。
- **Worker 客户端**：`workerclient.Client` 新增 `FtsSyncDrain` 与 `FtsSyncStatus`，
  复用超时、metadata/trace 传播、`*Error` 映射及 `Retryable()`；连接/状态错误中的
  URL userinfo、裸 `user:pass@host`、Authorization 头以及密码、密钥、token 键值均已脱敏。
- **River 任务**：`knowledge/wiring` 新增 `FtsSyncDrainArgs`（`claim_limit` 1..100、
  `request_timeout_ms` > 0）、`FtsSyncDrainWorker`（默认 2 分钟尝试超时、
  15s~15m 指数退避、可配置重试预算 8）、`FtsSyncDrainError`（code/retryable/脱敏
  message）、`RegisterFtsSyncDrainWorker`、`EnqueueFtsSyncDrain`。
- **测试**：真实 PostgreSQL 17 临时库（`lobe_native_knowledge_*`）验证 outbox
  入队/去重/优先级/回滚，以及真实 River + 本地 fake Connect（h2c +
  `connect.NewUnaryHandler`，不访问 Rust worker/ES）验证请求、超时、错误映射、
  重试、取消与脱敏。

## 3. 改动文件

| 文件 | 说明 |
| --- | --- |
| `internal/platform/queue/outbox_sql.go` | `EnqueueSQLTx`：`database/sql` 事务内复用 `enqueueOutboxSQL` |
| `internal/platform/queue/outbox.go` | 抽取 `outboxEnqueueArgs`，供 pgx/SQL 两个入口共用 |
| `internal/platform/queue/types.go` | 转发 `JobCancel` 供 River worker 使用 |
| `internal/domain/knowledge/store/document_fts_outbox.go` | `documents` outbox 实体常量与事务内入队 |
| `internal/domain/knowledge/store/document_write.go` | Create/Update/SyncFromFile/Delete/DeleteSubtree/DeleteAll 事务化 + outbox 入队 |
| `internal/platform/workerclient/client.go` | `FtsSyncDrain` / `FtsSyncStatus` RPC 方法 |
| `internal/platform/workerclient/errors.go` | 状态消息/连接错误凭据脱敏 + `RedactSensitiveText` |
| `gen/go/lobehub/internalv1/alias.go` | 补充 FTS proto 消息与 full method 名别名 |
| `internal/domain/knowledge/wiring/fts_sync_worker.go` | Drain job args/worker/error/retry/enqueue 适配器 |
| `internal/domain/knowledge/*/README.md` | store 与 wiring 行为、映射、测试与缺口 |
| 新增测试 | `store/document_fts_outbox_test.go`、`wiring/document_fts_outbox_integration_test.go`、`wiring/fts_sync_worker_test.go`、`wiring/fts_sync_worker_river_integration_test.go`、`workerclient/fts_sync_test.go`、`queue/outbox_sql_test.go` |

## 4. 基线 file:line 映射

基线文件均位于 `/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）。

| 基线位置 | 基线语义 | 本层实现 |
| --- | --- | --- |
| `packages/database/src/repositories/ftsSearchSyncOutbox/captureInfrastructure.ts:27-44` | `enqueue_fts_search_sync_outbox` upsert：按 `(entity, document_id)` coalesce、`priority = LEAST`、清 attempts/lease/dead/error、分配新 revision | `internal/platform/queue/outbox_sql.go` + 既有 `outbox.go` 同一 SQL；`document_fts_outbox.go` 调用 |
| `captureInfrastructure.ts:47-107`、`:281-289` | `documents` 触发器：INSERT priority 10，DELETE priority 0；UPDATE 改 `user_id`/`visibility`/`workspace_id` 为 0 否则 10 | `document_write.go`：Create/SyncFromFile/Update 用 `OutboxPriorityDefault=10`；Delete/DeleteSubtree/DeleteAll 用 `OutboxPriorityDestructive=0`（`DocumentUpdate` 不接受 ownership/visibility 变更） |
| `packages/database/src/repositories/ftsSearchSyncOutbox/index.ts:324-360`、`:556-620` | outbox 存储与 claim/lease/fencing 语义 | 既有 `internal/platform/queue/outbox.go`（未改语义），本任务复用其 upsert 与优先级常量 |
| `apps/server/src/services/document/index.ts`（create/update/delete） | 文档写入成功后由数据库触发器入队 | `DocumentWriter` / `RoomWriter` / `DocumentDeleter` 复用 store；由 store 事务保证业务行 + outbox 原子提交/回滚 |
| `proto/lobehub/internal/v1/worker.proto:117,124,652-724` | `FtsSyncDrain` / `FtsSyncStatus` 请求响应与错误语义 | `workerclient.Client.FtsSyncDrain` / `FtsSyncStatus`；`wiring.FtsSyncDrainArgs` 映射 `claim_limit` 与 `RequestOptions.timeout_ms` |
| `proto/lobehub/internal/v1/worker.proto:100-113`（服务注释） | 错误码契约：INVALID_ARGUMENT / FAILED_PRECONDITION / UNAVAILABLE / DEADLINE_EXCEEDED / RESOURCE_EXHAUSTED / INTERNAL | `wiring.ftsSyncRetryableCode`：前可重试集合为 UNAVAILABLE、DEADLINE_EXCEEDED、RESOURCE_EXHAUSTED、ABORTED；其余用 `JobCancel` 不重试 |
| `workers/crates/lobe-worker/src/fts.rs:138-153` | Rust 端 `claim_limit` 1..=100 | `wiring.FtsSyncDrainArgs.Validate` 前置相同范围校验，非法参数不发 RPC |

## 5. 行为说明

### 5.1 Outbox 原子性与去重

- `DocumentStore.Create`：`INSERT documents ... RETURNING` 与 `fts_search_sync_outbox`
  upsert 在同一 `BeginTx` 中提交；outbox 失败或提交失败时事务回滚，无 document 行残留。
- `DocumentStore.Update` / `SyncFromFile`：以 `UPDATE ... RETURNING updated_at/id`
  判断实际命中；仅命中行入队（priority 10）。未命中作用域返回 `(nil, nil)` / 空切片，
  不入队。
- `DocumentStore.Delete` / `DeleteSubtree` / `DeleteAll`：以 `DELETE ... RETURNING id`
  收集实际删除的 document id，同一事务内以 priority 0 批量入队；没有删除行时不入队。
- 重复写入同一 `(documents, document_id)` 合并为一行，`priority` 取最小值（因此 delete
  覆盖 update 为 0），`attempts/dead_at/last_error/locked_until` 重置，`revision`
  由 `fts_search_sync_revision_seq` 递增；真实 PG 测试覆盖 create→update→dirty revive→
  delete 的完整合并链。
- `RoomWriter` 的 `hasPatch=false`（空参数）不进入 `Update`，因此无 outbox 行；
  `DocumentWriter` 缺失知识库/父节点校验和 `RoomWriter` 的 `expectedUpdatedAt`
  冲突也都不产生 outbox 行。
- 明确记录的缺口：`knowledge_base_files` / `knowledge_bases` 写路径间接引起的
  `documents.knowledge_base_id` / `visibility` 更新、`files` / `topics` / `messages` /
  `userMemories` 等其它实体的基线触发器尚未接入 outbox。

### 5.2 FtsSyncDrain Worker

- `FtsSyncDrainArgs.Kind()` 为 `knowledge_fts_sync_drain`；缺省 `claim_limit` 省略
  proto 字段（Rust 默认 100），显式值必须 1..100；`request_timeout_ms` 必须 >0 并写入
  `RequestOptions.timeout_ms`。
- `Timeout()` 默认 2 分钟（低于 Rust worker 300s server cap），可通过配置覆盖；Negative
  禁用 worker 级超时。
- `NextRetry()` 使用 `base * 2^(attempt-1)` 截断到 cap（默认 15s..15m，可配置）。
- 可重试错误返回普通 error 让 River 重试：Unavailable / DeadlineExceeded /
  ResourceExhausted / Aborted；永久错误（InvalidArgument / FailedPrecondition /
  Unimplemented / Canceled / Internal / Unknown / 参数非法 / 缺少 drainer）用
  `queue.JobCancel` 立即取消。
- `FtsSyncDrainError` 仅暴露 code、retryable 和脱敏 message；日志同样脱敏且只记录计数，
  不写请求 payload、地址或凭据。`workerclient.sanitizeMessage` 在传输层再次脱敏连接错误。
- `EnqueueFtsSyncDrain` 默认 `MaxAttempts=8`，调用方可覆盖；响应 `HasMore` 写入完成日志，
  下一次 drain 由调用方调度（不自动 re-enqueue）。

## 6. 验证命令与原始输出

以下命令在 worktree `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-fts-sync`
（实现提交 `3c5a416ec4f`）执行。

### 6.1 真实 PG + fake Connect 测试

```bash
$ go test -p 1 -count=1 ./internal/domain/knowledge/... ./internal/platform/queue/... ./internal/platform/workerclient/...
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	33.620s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.049s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	117.705s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	15.132s
ok  	github.com/hardy-one/lobehub-native/internal/platform/queue	9.714s
ok  	github.com/hardy-one/lobehub-native/internal/platform/workerclient	0.417s
exit 0
```

关键新增用例日志（`-v` 摘要）：

```text
[store-fts-outbox] create/update/revive/delete coalesced on docs_...; revisions 1 -> 3 -> 5 -> 7; final priority=0
[store-fts-outbox] subtree delete enqueued [documents:outbox_child documents:outbox_folder documents:outbox_subchild documents:outbox_subfolder] with priority 0
[store-fts-outbox] no-op/out-of-scope paths left 0 rows; SyncFromFile enqueued priority 10
[store-fts-outbox] outbox enqueue failure rolled back create/update/delete/subtree/deleteAll
[wiring-fts-outbox] create/update/delete coalesced priority 10->10->0 revisions 1->3->5
[wiring-fts-outbox] outbox failure rolled back create/update/delete through wiring adapters
[fts-worker-river] job 1 completed attempt=1 max_attempts=8; Connect received claim_limit=25 timeout_ms=1500
[fts-worker-river] transient Unavailable retried once; job 1 completed attempt=2 errors=1
[fts-worker-river] 80ms attempt timeout retried; job 1 completed attempt=2 errors=1
[fts-worker-river] permanent FailedPrecondition cancelled at attempt=1; secrets redacted in river_job.errors and logs
[fts-worker-river] persistent Unavailable discarded after max_attempts=2 attempts=2
[outbox-sql-tx] rollback left 0 rows; coalesced priority=3 revision=2; destructive revive priority=0 revision=4 rows=1
```

### 6.2 静态检查、构建与生成物一致性

```bash
$ go vet ./...
# (无输出)
exit 0

$ /home/hardy/go/bin/golangci-lint run ./internal/domain/knowledge/... ./internal/platform/queue/... ./internal/platform/workerclient/...
0 issues.
exit 0

$ go build ./...
# (无输出)
exit 0

$ CGO_ENABLED=0 go build ./...
# (无输出)
exit 0

$ PATH="<mainline .tools/bin>:$PATH" make gen-check
cd proto && buf generate
sqlc generate
exit 0
```

### 6.3 隔离、清理与 DB 残留

```bash
$ git status --porcelain
# (实现与报告提交后为空)

$ git log --oneline -2
3c5a416ec4f ✨ feat(knowledge): wire document FTS outbox and drain worker (LOBE-741)
6fca2da28ed Merge branch 'refactor/native-layer3-integration-core-a' into refactor/native-backend

$ git branch -vv --list refactor/native-layer3-knowledge-fts-sync
* refactor/native-layer3-knowledge-fts-sync 3c5a416ec4f ✨ feat(knowledge): wire document FTS outbox and drain worker (LOBE-741)
```

所有真实 PG 测试通过 TestMain 创建 `lobe_native_knowledge_store_*` /
`lobe_native_knowledge_wiring_*` / `lobe_native_queue_test_*` 临时库并在结束时
`DROP DATABASE ... WITH (FORCE)`；测试结束查询无 `lobe_native_knowledge_*` 残留，
未创建/删除/修改 `lobechat_test_hl`。

## 7. 差异、范围外与缺口

- 不实现 Rust `lobe-fts-sync` drain / Elasticsearch 索引 / 重建，不访问真实 Rust worker
  或 Elasticsearch；测试仅使用本地 h2c Connect fake 与真实 PostgreSQL 17/River。
- 不实现 `FtsReindexStatus` 客户端包装、全量重索引、dead-letter 运维 CLI、`cmd/lobe-core`
  生命周期装配或 edge/gateway 接线。
- 不自动周期调度或 `HasMore` 自动 re-enqueue；当前由调用方通过
  `EnqueueFtsSyncDrain` 调度，worker 在成功日志中暴露 `has_more`。
- 仅 `documents` 实体接入 outbox；KB/file/message/topic/user memory 等其它基线触发器和
  KB 写入引发的 documents 间接更新不在本任务范围。
- 文档写入的 outbox 事务边界基于 `database/sql` 独立事务；若上层 writeFlow 先做了校验
  查询（KB/父节点/权限），这些前置校验与文档写入不在同一事务，与基线触发器“插入事务
  内入队”语义一致但前置查询本身不参与回滚（校验失败发生在写入前，不会入队）。
