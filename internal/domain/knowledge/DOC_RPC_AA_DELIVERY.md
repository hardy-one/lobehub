# LOBE-816 交付报告：L3 knowledge 文档解析 / 锁 / 可见性 / transfer RPC 与 UpdateFile 镜像同步

## 基线 / 分支 / 提交

- 基线仓库：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
- 基线分支：`refactor/native-backend`
- 基线 HEAD：`2466f136fd2a4405d9f758618c5897960b7c7a5e`
- 工作 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-doc-rpc-aa`
- 分支：`refactor/native-layer3-knowledge-doc-rpc-aa`
- 实现提交：`d1506362067ad445e4d9ef7dc2c18b7f9b4255a8`（后续 hash 见 git log；修复已折叠进该实现提交）
  （`✨ feat(knowledge): add document parse lock visibility RPCs and file mirror sync (LOBE-816)`）
- 本报告随后以单独 docs 提交入库；未 push。

## 范围与实现

### 1. Proto / 生成物

在 `proto/lobehub/v1/knowledge/knowledge.proto` 的 `KnowledgeService` 末尾追加 8 个 unary RPC
（只追加 RPC / 新消息 / `DocumentAccessLevel` 枚举，不修改既有字段与编号，保持向后兼容）：

- `ParseDocument`、`ParseFileContent`
- `AcquireDocumentLock`、`GetDocumentLock`、`ReleaseDocumentLock`
- `SetDocumentVisibility`、`PublishDocumentToWorkspace`、`TransferDocument`

`AcquireDocumentLock` / `GetDocumentLock` 各使用独立命名响应类型
`AcquireDocumentLockResponse` / `GetDocumentLockResponse`（字段均为 `DocumentLock lock = 1`，
字段编号与语义不变），满足 `buf lint` 的 RPC 响应类型规则；同步更新 handler、测试与生成物。

`make gen` 重新生成 Go（`gen/go/lobehub/v1/knowledge/knowledge*.go` + `knowledgev1connect/knowledge.connect.go`）、
TS（`knowledge_pb.ts` / `knowledge_connect.ts`）、Rust（`lobehub.v1.knowledge*.rs` / `.tonic.rs`），
未手改生成物；提交后 `make gen-check` 通过。

### 2. Document 解析

- `wiring/document_parse_service.go`
  - `DocumentParseService.ParseDocument`：按 fileId 读取 file 元数据，经 `FileContentReader` 读取字节、
    `DocumentContentParser` 解析，执行 `core.StripPageWrappers` + `core.CapParsedFileDocument`，
    每次创建新的 `custom/document` 文档（file_id/title/filename/parent/source/source_type/metadata/
    字符行计数，写 FTS outbox），返回新建行。
  - `ParseFileContent`：先 `FindByFileID` 幂等命中直接返回；未命中解析后经
    `DocumentStore.FindOrCreateByFileID` 的 `parseFile:<fileId>` advisory lock + 事务内复查创建，
    失败/竞态不会重复插入；保留 pages。
  - 默认 `NewDefaultDocumentParseService(db)` 组装 `NewS3FileContentReaderFromEnv`（解析 `files.url`
    为对象 key，下载上限 64MiB）与 `DocumentParseWorker`（`LOBE_WORKER_*` → `WorkerService.ParseDocument`）。
  - API handler（`document_parse_handler.go`）做 `document:update` scoped 权限与受限 KB 守卫；
    解析错误映射为 Connect 固定安全文案（缺失/空/大文件/worker Unavailable/InvalidArgument/
    Unimplemented/Cancel/Deadline/Internal），不泄露 worker/provider 细节。

### 3. 文档编辑锁

- 端口 `app.DocumentEditLockStore`（`app/document_lock.go`）。
- Redis adapter：`internal/platform/redis/editlock/store.go` + `wiring/edit_lock_store.go`
  - key `editlock:<type>:<id>` 走 AgentRuntime Redis 客户端（`REDIS_URL`；测试通过 redistest 隔离前缀），
    30s TTL，SET NX 抢占；同 userId heartbeat/takeover；异用户返回 `lockedByOther` 与当前 holder/owner。
  - release 使用 Lua compare-and-delete，绑定 userId + ownerId；兼容 legacy 裸 userId 值。
  - personal/private/缺失文档恒 unlocked；Redis 不可用/命令失败 handler fail-open 返回 unlocked。
- Handler（`document_lock_handler.go`）：`document:update` scoped 权限 + 受限 KB 守卫；
  `AcquireDocumentLock` / `GetDocumentLock` 分别返回 `AcquireDocumentLockResponse` /
  `GetDocumentLockResponse`；`GetDocumentLock` 的 `lockedByOther` 与基线一致（有 ownerId 比 ownerId，
  legacy 比 userId）；release 对错误 owner/重复释放 no-op。

### 4. 文档可见性 / 发布 / Transfer

- Store：
  - `DocumentStore.SetVisibility`（`store/document_visibility.go`）事务内更新 documents
    （`id + user_id=caller + readScope + not trashed`，`updated_at` 单调），镜像配对 files / works
    visibility，写 destructive FTS outbox，未命中返回 `ErrDocumentNotFound`。
  - `DocumentStore.TransferTo`（`store/document_transfer.go`）事务 BFS 子树 + 行锁 + 可选 foreign-row
    检查（foreign docs / 已删除作者的 comments / likes / anchored files → `ErrDocumentTransferForeignRows`），
    target scope slug 冲突 `-1..-99` + UnixMilli fallback；迁移 documents/comments/mentions/likes/
    anchored files/histories；personal 目标删除 comments（mentions 级联）与 likes、history 改 owner；
    写 documents/files destructive FTS outbox。
- Handler：
  - `document_resource_access.go` + `resource_permission_writer_read.go` 复刻 `getResourceMeta` +
    `canPerformResourceAction`（workspace membership/RBAC/general access/collaborator grant，
    填充 `Membership.IsPrimaryOwner` 支持 primary owner transfer），`GetAccessLevel` 读取显式 general access。
  - `SetDocumentVisibility`：workspace-only、creator-only（ActionChangeVisibility）、同可见性
    更新/默认 edit、私有清空权限、公有保留 staged 行、返回 `DocumentPermissionState`。
  - `PublishDocumentToWorkspace`：workspace creator-only 检查或 personal 翻转，保留 staged/显式级别并
    写 general access，返回 documentIds。
  - `TransferDocument`：`document:update` scoped 权限、transfer 动作（creator/primary owner）、
    同 workspace/personal 拒绝、目标 `document:create`、非 owner foreign rows 拒绝（owner override）、
    源权限清理、目标 public 时按 targetAccessLevel（默认 edit）种子权限。
- 文档分享：沿用既有 LOBE-769 `DocumentShareService` / `FileShareService`（api README §11），
  本次盘点确认已覆盖。

### 5. FileWriteStore.UpdateFile 镜像同步与守卫

- `store/document_sync_from_file.go` 提取 `syncDocumentsFromFileTx`：与 `DocumentStore.SyncFromFile`
  相同谓词（readScope + ordinary document/file provenance + 排除同 created_at 的 agent_documents 导入副本），
  `Name` 写 title/filename、`ParentID` 设置/清空 parent_id、`updated_at` 用
  `nextDocumentUpdatedAtExpr`。
- `FileWriteStore.UpdateFile`（`store/file_write_store.go`）在同一个事务内先同步 mirror documents，
  再更新 files 并写 files + documents FTS outbox；任一失败整体回滚（测试用 FK 失败验证 mirror 回滚）。
- `FileServiceHandler.UpdateFile` 新增 `file_update_guards.go`：`file:update` scoped 权限、受限 KB
  文件/父文档守卫、parent slug/id 解析（NotFound `Parent document not found`）、
  `DOCUMENT_PARENT_SELF` / `DOCUMENT_PARENT_CYCLE` 校验，再调用 store。

## 基线能力 → 实现 / 延后映射

| 基线能力 | 本层结果 | 说明 |
| --- | --- | --- |
| `document.parseDocument` | 实现 `ParseDocument` + `DocumentParseService` | 经 FileContentReader/DocumentContentParser（默认 fake/worker 可注入），每次新建 custom/document |
| `document.parseFileContent` | 实现 `ParseFileContent` | 幂等缓存 + advisory lock；`skip_exist` 协议对齐（始终幂等） |
| `document.acquire/get/releaseDocumentLock` | 实现 3 RPC + Redis EditLockStore | personal/private unlocked；Redis fail-open；ownerId 语义一致 |
| `document.setDocumentVisibility` | 实现 RPC + `DocumentStore.SetVisibility` | creator-only、workspace-only、镜像 files/works 与权限行 staged 保留/清理 |
| `document.publishDocumentToWorkspace` | 实现 RPC | workspace creator-only 或 personal 翻转，staged/显式级别保留 |
| `document.transferDocument` | 实现 RPC + `DocumentStore.TransferTo` | 全图迁移、foreign-row 守卫、slug 冲突、权限清理/种子 |
| 文档分享（DocumentShareModel / share RPC） | 已由 LOBE-769 §11 实现并复核 | 无需重复实现 |
| `DocumentModel.syncFromFile`（file.updateFile） | 实现 `UpdateFile` 同事务 mirror 同步 | 多 mirror/agent copy 排除/outbox/回滚 |
| `file.updateFile` 守卫 | 实现 scoped `file:update` + 受限 KB + parent 解析/自环校验 | 与基线顺序一致 |
| `document.copyDocumentToWorkspace` | **延后** | 未在任务列出的实现范围；可后续复用子树/权限模式 |
| `file.publishFileToWorkspace` / `setFileVisibility` | **延后** | 本次未扩展 file.proto 对应 RPC |
| `businessFileTransferStorageCheck` | **延后** | native 无 billing/存储配额子系统（同 KB ops §12.5） |
| `lock.changed` / `doc.updated` 资源事件、协同 room、WebSocket、真实外部解析/对象存储集群、前端 | 不在范围 | 无事件总线/room；对象存储与 worker 通过可注入端口，测试使用 fake worker / in-memory storage |

## 门禁原始输出

```text
=== go test -p 1 -count=1 ./internal/domain/knowledge/... ./internal/platform/redis/editlock/... ===
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	37.267s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.010s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.174s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	114.778s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	59.773s
ok  	github.com/hardy-one/lobehub-native/internal/platform/redis/editlock	0.008s
EXIT=0

=== go vet ./internal/domain/knowledge/... ===
(无输出)
EXIT=0

=== golangci-lint run ./internal/domain/knowledge/... ===
0 issues.
EXIT=0

=== go build ./... ===
(无输出)
EXIT=0

=== CGO_ENABLED=0 go build ./... ===
(无输出)
EXIT=0

=== make gen-check ===
cd proto && buf generate
sqlc generate
EXIT=0

=== (cd proto && buf lint) ===
(无输出)
EXIT=0

=== (cd proto && buf breaking --against buf.baseline.bin) ===
(无输出)
EXIT=0
```

## 测试覆盖

- `api/document_parse_lock_pg_test.go`：8 个新 RPC 缺失/匿名 actor `Unauthenticated`；
  fake gRPC `WorkerService.ParseDocument` + 真实 PG：ParseDocument 每次新建、字段/内容/计数/metadata/
  strip `<page>`、ParseFileContent 幂等与 `skip_exist`、pages 保留、personal scope、
  缺失/空/超大/对象缺失/worker 错误映射、受限 KB/viewer 拒绝；内存锁 store 的
  acquire/refresh/冲突、get ownerId 语义、foreign/wrong-owner release 幂等、restricted KB/viewer/
  non-member 守卫、Redis 错误 fail-open。
- `api/document_visibility_pg_test.go`：SetDocumentVisibility / PublishDocumentToWorkspace 的
  校验、权限、creator-only、镜像 files/works、权限行默认/显式/staged/清理/幂等、personal publish、
  缺失/非法错误。
- `api/document_transfer_pg_test.go`：workspace→workspace 子树/评论/mention/点赞/history/file/slug/
  权限迁移与目标权限种子、target private、workspace→personal 清理、personal→workspace、
  same-scope/no-write-access/non-creator/viewer/cross-scope/missing、foreign docs/comments 拒绝、
  owner override、目标作用域再转移。
- `api/file_update_sync_pg_test.go`：rename 同步多 mirror（title/filename/updated_at/FTS outbox）、
  parent slug/id 与 detach、metadata-only 不动 mirror、缺失 parent/self/cycle、FK 失败回滚、
  缺失文件、workspace 他人 public mirror、受限 KB 文件/父文档与 viewer 守卫。
- `internal/platform/redis/editlock/store_test.go`：真实 Redis（redistest 隔离前缀）验证 key/JSON/TTL、
  冲突、refresh/takeover、owner+user compare-and-delete、legacy 裸 userId、缺失/disabled fail-open。

## 临时库 / 工作区清理

- 测试使用临时库 `lobe_native_knowledge_api_*` / `lobe_native_knowledge_store_*`
  （`-p 1`，结束 `DROP DATABASE ... WITH (FORCE)` 并校验本 run 前缀无残留）。
- 本次排查发现两条早先失败测试遗留的 `lobe_native_knowledge_api_66661_dfe11cfd_main` /
  `lobe_native_knowledge_api_69432_f799435c_main`（0 连接）已手工 `DROP ... WITH (FORCE)`；
  清理后 `SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_knowledge_api_%'` 为空。
  未触碰 `lobechat_test_hl` 及其他会话/其他任务正在使用的临时库。
- 交付时工作 worktree 干净（`git status --porcelain` 为空），未 push；无后台进程/临时服务残留。
