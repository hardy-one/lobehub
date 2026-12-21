> **历史快照**：本文记录 LOBE-799 交付当时的状态；后续 LOBE-824 已提供统一跨域 TrashService，当前 knowledge 域 10/10 服务均已挂载。当前状态请以 `internal/domain/knowledge/api/README.md` 为准；历史门禁证据与数字保持原样。

# L3 knowledge 清理闭环交付报告（LOBE-799）：Document/KB 删除级联对象与过期上传清理 runner

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`，未写入） |
| 基线 HEAD | `b1258adbb883ad7c4c02cef0f00a926326dab012` |
| 只读基线语义参照 | `/home/hardy/Workspace/LobeHub/lobehub`（冻结 `5270b46b30a`，未写入） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-cleanup-d` |
| 本任务分支 | `refactor/native-layer3-knowledge-cleanup-d`（从上述基线创建） |
| 实现提交 SHA | `7417a3372c018b89ea6695cbe6be4d349fa176ed`（`7417a3372c0`） |
| 提交主题 | `✨ feat(knowledge): close document/KB object cleanup and upload cleanup runner (LOBE-799)` |
| 报告提交 | 本报告以 `📝 docs(knowledge)` 提交入库；不 push |

## 2. 交付范围与改动文件

1. **Document 删除级联文件行与对象**（`store/document_delete.go`、`store/file_hard_delete.go`、
   `wiring/document_deleter.go`、`wiring/write_context.go`、`api/knowledge_base_handler.go`）
   - `DocumentStore.DeleteSubtree` 复用 `hardDeleteFilesTx`（与 `HardDeleteFile(s)` 同一事务内
     chunk/镜像文档/async task/files/global_files 级联），删除文档 `file_id` 与已删除文件夹下
     `files.parent_id` 的可见 live ordinary 文件；`DocumentDeleteOptions` 支持 `ObjectDeleter`、
     `RemoveGlobalFile`、`RestrictToCreator`；`PurgeSubtree` 提供软删/回收站 purge 路径
     （`IncludeTrashed`）清理软删文档/文件及对象，仍受 caller scope 限制。
   - `wiring.DocumentDeleter` 新增 `NewDocumentDeleterWithObjectDeleter`；`NewDocumentWriteContext`
     新增 `WithDocumentObjectStorage` / `WithDocumentObjectDeleter`；`KnowledgeBaseHandler` 新增
     `WithKnowledgeBaseObjectStorage`（默认 `NewS3ObjectStorageFromEnv`）并接入 write context。

2. **KnowledgeBase 删除级联 exclusive 文件对象**（`store/knowledge_base_delete.go`、
   `store/knowledge_base_store.go`、`api/knowledge_base_handler.go`）
   - `KnowledgeBaseStore.Delete` / `DeleteAll` 对齐基线 `deleteWithFiles` / `deleteAllWithFiles`：
     事务内锁 live KB，按 caller scope 的 `knowledge_base_files` 聚合出「所有可见 link 都指向目标
     KB 集合」的 exclusive 文件，复用 `hardDeleteFilesTx` 删除文件行/级联/对象后删除 KB 行并保持
     既有 FTS outbox/fanout；共享给幸存 KB、软删 KB 或外作用域 link 的文件保留，文档
     `knowledge_base_id` 仍由 FK `SET NULL` 解绑。新增 `Purge` 供软删 KB purge。
   - `KnowledgeBaseHandler` 的 `requestStore` 注入 `wiring.NewFileObjectDeleter(h.objectStorage)`。

3. **过期 Upload 清理可调用 worker/tick**（`store/file_upload_cleanup.go`、
   `wiring/upload_cleanup_runner.go`、`wiring/upload_object_store.go`）
   - `store.ListFileUploadCleanupScopes` 只读发现存在 `active expired` / `cleaning stale` /
     `terminal past retention` 的 distinct `(user_id, workspace_id)`。
   - `wiring.UploadCleanupRunner`（`NewUploadCleanupRunner`、`Tick` / `RunOnce`）支持注入时钟
     （`WithUploadCleanupClock`）、BatchSize、SessionTTL、CleanupLease、TerminalRetention、
     MaxScopes、Logger、FailureHandler；每 tick 用同一时钟值逐 scope 调用既有
     `SweepExpiredUploads`（`ClaimExpired` → `DeleteUploadObject` → `MarkExpired` →
     `DeleteTerminal`）。失败计入 `Failed`、通知 failure handler/logger、行保留 `cleaning` 并在
     lease 过期后重试；无对象存储 fail closed；重复 tick 幂等。周期调度守护进程留给后续装配。

4. **错误映射与失败语义**（`api/errors.go`）
   - `*store.ObjectCleanupError` 在 `mapStoreError` / `mapAppError` 中映射为
     `Unavailable`（对象存储禁用/缺凭据 `FailedPrecondition`，取消/超时 `Canceled` /
     `DeadlineExceeded`），不泄露凭据/SQL/provider 内部消息。
   - 对象删除在 DB 提交前执行：deleter 失败则整笔事务回滚、行与对象保持可重试；若对象已删除而
     commit 失败，重试行以缺失对象幂等 no-op 完成落库；部分对象失败时外部对象无法随 DB 回滚，
     但 DB 行完整回滚并幂等重试。未注入 storage 时退化为 DB-only（与 LOBE-791 FileService 一致）。

5. **测试与文档**
   - 新增 `store/cleanup_cascade_test.go`、`api/cleanup_closure_pg_test.go`、
     `wiring/upload_cleanup_runner_test.go`；更新 `store/api/wiring` README（§17 / §19 / §19）。
   - 未新增 proto/RPC/字段，`make gen-check` 无生成差异。

## 3. 基线语义映射

| 本层实现 | 基线位置 | 语义 / 差异 |
| --- | --- | --- |
| `DocumentStore.DeleteSubtree` + `DocumentDeleteOptions` | `apps/server/src/services/document/index.ts:643-685` `deleteDocument` | 根可见范围沿 `custom/folder` 递归；删除文档 `file_id` 与文件夹 `files.parent_id` 的 live ordinary 文件（scope/visibility/not trashed/ordinary provenance）；文件级联 chunks/镜像文档/async task/global_files；对象在提交前删除；失败回滚重试。基线 `fileModel.delete` → `FileService.deleteFile` 是 DB 提交后外部删除，本层改为同事务提交前删除可回滚（同 LOBE-791 取舍）；page room 未实现 |
| `DocumentStore.PurgeSubtree` | 软删设计文档 purge 契约（`soft-delete-recycle-bin-design.md`；基线快照尚未接 document Trash handler） | 回收站 purge 钩子：`IncludeTrashed` 包含软删文档/软删文件并释放对象；普通 `DeleteDocument` API 仍按基线 live-only，软删文档返回 NotFound、软删文件保留行与对象 |
| `KnowledgeBaseStore.Delete` / `DeleteAll` / `Purge` | `packages/database/src/models/knowledgeBase.ts:719-803` `deleteWithFiles` / `deleteAllWithFiles` | caller scope `knowledge_base_files` 聚合 exclusive 文件（共享给幸存 KB / 软删 KB / 外 scope 不删）；文件行/级联/对象在 KB 删除事务内先删；KB link FK 级联、documents.knowledge_base_id SET NULL、FTS outbox/fanout 保留；对象失败回滚整笔；支持 `RestrictToCreator`/`RemoveGlobalFile` 与 purge |
| `UploadCleanupRunner` + `ListFileUploadCleanupScopes` | `apps/server/src/services/fileUpload.ts` `sweepFileUploads` + `FileUploadModel.claimExpiredBatch/deleteTerminalBatch` | 基线全局 sweep；本层用 store 只读发现多 actor scope 后逐 scope 调用 `SweepExpiredUploads`，同一 tick 共享注入时钟；单行失败保留 `cleaning` 并计数/回调/日志，lease 后重试；无对象存储 fail closed；重复 tick 幂等 |

## 4. 真实 PG 与 fake 测试矩阵

全部 PG 测试使用既有 `lobe_native_knowledge_{store,api,wiring}_*` 临时库，`-p 1` 串行，结束
`DROP DATABASE ... WITH (FORCE)` 并校验前缀无残留；不删除 `lobechat_test_hl`。无外网/真实 S3。

- **Store**（`store/cleanup_cascade_test.go`）：
  - Document 多文件（doc fileId + folder anchored + no-hash）级联、软删文件保留、他人文件保留、
    对象 deleter URL 去重、重复调用幂等；对象删除失败回滚（docs/files/global 保留）并重试成功；
    跨用户/跨 workspace/软删文档不触碰；`PurgeSubtree` 清理软删文档与软删文件对象。
  - KB exclusive vs 共享 KB 文件/软删文件/他人文件；跨用户/跨 workspace 拒绝；重复删除幂等；
    对象失败回滚并重试；`DeleteAll` 保留 trashed KB 与他人的文件；`Purge` 清理软删 KB 文件对象。
- **API**（`api/cleanup_closure_pg_test.go`，真实 PG + in-memory/fault object storage）：
  - `DeleteDocument` / `DeleteDocuments`：文件夹多文件/锚定文件级联并删除对象、软删文件与无关对象
    保留、跨用户 `NotFound` 零对象删除、对象失败 `Unavailable` 回滚（对象部分删除幂等重试）、
    重复删除 `NotFound`、批量去重。
  - `DeleteKnowledgeBase` / `DeleteAllKnowledgeBases`：exclusive 对象清理、共享/软删/他人对象保留、
    文档 KB 解绑、跨用户/跨 workspace `NotFound`、对象失败 `Unavailable` 回滚重试、重复删除
    `NotFound`、DeleteAll 级联共享文件、workspace KB 删除。
- **Wiring**（`wiring/upload_cleanup_runner_test.go`，真实 PG + in-memory object storage）：
  - 多 scope（alice personal / alice ws_1 / bob personal）过期 single/multipart/stale cleaning/
    terminal retention 清理、非过期上传保留、`Tick` 后重复 tick 全零幂等。
  - 对象删除部分失败：成功行 expired、失败行 cleaning、对象保留、failure handler 捕获 upload id/err；
    lease 前不再领取；lease 后健康重试清理对象并 expired。
  - nil DB `ErrNilDB`、nil storage `ErrObjectStorageDisabled`、取消 `context.Canceled`。

## 5. 门禁原始输出

```text
=== go test -p 1 -count=1 ./internal/domain/knowledge/... ===
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	35.090s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.011s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.067s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	199.316s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	26.942s
EXIT:0
```

```text
=== go vet ./internal/domain/knowledge/... ===
EXIT 0

=== golangci-lint run ./internal/domain/knowledge/... ===
0 issues.
EXIT 0

=== go build ./... ===
EXIT 0
=== CGO_ENABLED=0 go build ./... ===
EXIT 0

=== make gen-check ===
cd proto && buf generate
sqlc generate
EXIT 0
```

```text
=== git status --short --branch ===
## refactor/native-layer3-knowledge-cleanup-d (clean)

=== temporary databases before/after ===
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_%' ORDER BY 1"
（无输出）

$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

## 6. 剩余缺口 / 范围外

1. **周期调度装配**：`UploadCleanupRunner` 是可调用 tick/runner，但 River worker 注册、cron/daemon
   周期调度与 edge/cmd 装配未在本任务实现。
2. **软删 / 回收站复杂度**：`PurgeSubtree` / `KnowledgeBaseStore.Purge` 提供 store 级 purge 钩子，
   但 knowledge 尚未接统一 TrashService 的 list/restore/purge RPC；API `DeleteDocument` 保持基线
   live-only（软删文档 `NotFound`、软删文件行/对象保留），符合基线 `deleteDocument` /
   `deleteWithFiles` 的 `notTrashed` 语义。
3. **非原子对象/DB 边界**：对象删除仍发生在 DB commit 前；对象成功删除后 commit 失败只能靠重试时
   「缺失对象幂等」收敛，不引入 outbox/清理表；部分对象已删而另一对象失败时外部对象不回滚。
   未注入对象存储时退化为 DB-only（与 LOBE-791 FileService 相同）。
4. **协作 room / 其它外部副作用**：Document 删除仍不 drop page rooms，不触发 room 事件；不修改
   `documents` 正常读写、File/Upload 既有状态机语义。
5. **不接真实 S3/集群与运维特性**：不实现真实外部 S3、对象存储 GC、病毒扫描、配额/计费或
   `global_files` 去重语义变化；测试仅用 in-memory fake 与既有 httptest fake S3 覆盖。
