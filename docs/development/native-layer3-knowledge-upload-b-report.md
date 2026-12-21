# L3 knowledge 上传管线 B 交付报告（LOBE-762）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`） |
| 启动前基线 SHA（已核验，worktree clean） | `739a9cd83f69a9c3be82839f9b7c5254f9d00a4a`（`739a9cd83f69`） |
| 只读基线语义参照 | `/home/hardy/Workspace/LobeHub/lobehub`（`next`，冻结 `5270b46b30a`） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-upload-b` |
| 本任务分支 | `refactor/native-layer3-knowledge-upload-b`（从上述基线创建） |
| 实现提交 SHA | `3b3fa92d3980808d6951dcbe32739c76ea6f551e`（`3b3fa92d398`） |
| 提交主题 | `✨ feat(knowledge): add uploads state machine, UploadService and S3 client (LOBE-762)` |
| 报告提交 | 本报告作为后续 `📝 docs(knowledge)` 提交；不 push |

主线 worktree 与只读基线均未写入；本分支未 push。

## 2. 交付范围

- **`file_uploads` 状态机 store**：新增 `FileUploadStore`，按 `db/schema.sql` 的
  `public.file_uploads` 实现 scope 内创建/读取/续期/状态更新/分片绑定/complete/fail/abort/
  list、过期领取与终态清理；状态机仅允许 `active → settled|cleaning`、
  `cleaning → released|expired`，缺失/冲突/过期/非法迁移分别返回 typed sentinel。
- **Complete 原子落 File 元数据**：`FileWriteStore.CreateFile` 抽出事务内 `createFileTx`，
  `FileUploadStore.Complete` 在同一事务内锁 `file_uploads`、检查 active/未过期、插入
  `files`（含 FTS outbox 与可选 `knowledge_base_files`）、更新 `settled/completed_at/file_id`；
  失败整体回滚，已 settled 重放校验元数据并返回同一 file，不重复插行。
- **独立 UploadService API**：新增 `proto/lobehub/v1/knowledge/upload.proto` 与生成物，
  实现 `InitiateUpload` / `GetUpload` / `UpdateUploadPart` / `CompleteUpload` /
  `AbortUpload` / `ListUploads` 六个 ConnectRPC，不改 `file.proto` 的 FileService RPC；
  身份与 workspace 只来自 `kernel.ActorContext`。
- **对象存储端口与默认 S3 适配**：
  - `internal/platform/storage` 增加 `Put/Delete/Head/List` 的错误分类、session token 支持、
    multipart Create/UploadPart/ListParts（R2 安全分页停止）/Complete/Abort 与
    `PresignUploadPart`；
  - `internal/domain/knowledge/wiring` 增加可注入 `ObjectStorage` 端口、`S3ObjectStorage`
    默认适配（每操作从 env 或 KeyVaults 解析凭据）、`InMemoryObjectStorage` fake；
    预签名复用现有 SigV4 `storage.Presigner`，不接真实网络。
- **测试**：真实 PG 17 临时库测试 + ConnectRPC client + fake/in-memory 对象存储 +
  httptest fake S3，覆盖状态机、scope/越权、冲突/过期/重试、Complete 创建 File/回滚、
  multipart 完成/缺失分片/预完成 fallback、对象操作/错误/取消与凭据脱敏。

### 2.1 改动文件

| 文件 | 说明 |
| --- | --- |
| `proto/lobehub/v1/knowledge/upload.proto` | 新 `UploadService` 契约（6 RPC + `Upload` / `UploadStatus` / `UploadedPart`） |
| `gen/go/.../upload*.go`、`gen/go/.../knowledgev1connect/upload.connect.go`、`gen/ts/.../upload_{pb,connect}.ts`、`gen/rust/.../lobehub.v1.knowledge*.rs` | Go / TS / Rust 生成物 |
| `internal/domain/knowledge/store/file_upload_store.go` | `FileUploadStore`、状态机、scope、过期/终态清理、Complete 原子结算 |
| `internal/domain/knowledge/store/file_write_store.go` | 抽出 `createFileTx` 供 Complete 复用，保持不变 CreateFile 语义 |
| `internal/domain/knowledge/store/file_upload_store_test.go` | 真实 PG 状态机/scope/冲突/过期/Complete/回滚测试 |
| `internal/domain/knowledge/api/upload_handler.go` | `UploadServiceHandler`、actor/workspace、6 RPC 编排、对象存储与 URL accessor 接线 |
| `internal/domain/knowledge/api/upload_mapping.go` | Upload/UploadStatus/headers 映射 |
| `internal/domain/knowledge/api/upload_handler_test.go` | actor 缺失/匿名、参数校验、nil DB 测试 |
| `internal/domain/knowledge/api/upload_service_pg_test.go` | 真实 PG + ConnectRPC 单对象/multipart/FileService/回滚/过期/scope/清理重试测试 |
| `internal/domain/knowledge/wiring/object_storage.go` | `ObjectStorage` 端口、`S3ObjectStorage`、env/KeyVaults 凭据适配 |
| `internal/domain/knowledge/wiring/object_storage_memory.go` | `InMemoryObjectStorage` 测试 fake |
| `internal/domain/knowledge/wiring/object_storage_test.go` | httptest fake S3、错误/取消、env/KeyVaults、in-memory 测试 |
| `internal/domain/knowledge/wiring/file_url_accessor.go` | env 凭据读取 `S3_SESSION_TOKEN`，KeyVaults 使用共享常量 |
| `internal/platform/storage/{multipart.go,errors.go,storage.go}` | S3 multipart、UploadPart presign、错误分类、session token 透传 |
| `internal/domain/knowledge/{store,api,wiring}/README.md`、`store/doc.go` | 上传状态机、API、对象存储与差异说明 |

## 3. 基线语义映射

基线事实来自只读 `/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）：

| 本层实现 | 基线位置 | 语义 |
| --- | --- | --- |
| `FileUploadStore.Initiate` | `packages/database/src/models/fileUpload.ts` (`FileUploadModel.create/findActiveByPathname/touchActive`)、`apps/server/src/services/fileUploadReservation.ts` (`reserveUpload`) | 同 scope/size/partSize 的 active 预留幂等续期；其他 scope/参数/cleaning 冲突；过期不复活；唯一索引并发冲突后重读 |
| `FileUploadStore.FindByID` / `FindLatestByPathname` / `List` | `FileUploadModel` ownership / `findLatestByPathname` | personal 要求 `workspace_id IS NULL`，workspace 同时匹配 `user_id` 与 `workspace_id`；越权返回缺失；List 支持 status/前缀/limit/offset 与 Total |
| `AttachMultipartUpload` / `TouchActive` | `FileUploadModel.attachMultipartUpload/touchActive` | active 未过期行更新；同 multipart id 幂等；不同 id 冲突；过期返回 `ErrUploadExpired` |
| `Fail` / `Abort` / `MarkReleased` / `MarkExpired` | `FileUploadModel.claimActiveForCleanup/markReleased/markExpired`、`FileUploadService.release` | active→cleaning（失败/取消共用），cleaning→released/expired；终态幂等；settled 不允许 fail/abort |
| `ClaimExpired` / `DeleteTerminal` | `FileUploadModel.claimExpiredBatch/deleteTerminalBatch` | 当前 scope 内过期 active/超 lease cleaning 领取；终态按 `TerminalRetention` 清理（保留 `files`） |
| `Complete` | `apps/server/src/routers/lambda/upload.ts` (`createFile` + settle)、`FileModel.create` | 单事务锁 upload、校验 active/未过期、`FileWriteStore.createFileTx` 写 `files` + outbox + 可选 KB link、写 `settled/completed_at/file_id`；重放校验元数据，不重复 |
| `UploadService` | `apps/server/src/routers/lambda/upload.ts`、`apps/server/src/services/fileUpload.ts` | 6 个控制面 RPC：Initiate/Get/UpdatePart/Complete/Abort/List；不流式传输对象字节 |
| `S3ObjectStorage` / `ObjectStorage` | `apps/server/src/modules/S3/index.ts` (`createPreSignedUpload/createMultipartUpload/completeMultipartUpload/abortMultipartUpload`)、`packages/env/src/file.ts` | 复用平台 S3 HTTP 客户端与 SigV4 presigner；Put/Delete/Head/Multipart/UploadPart presign；env 或 KeyVaults 凭据 |
| `UploadServiceHandler` 与 FileService 衔接 | `FileService.getFileAccessUrl` / `S3StaticFileImpl.getFullFileUrl`（LOBE-754） | Complete 返回 `File` 并通过注入的 `core.FileURLAccessor` 生成 `access_url`；settled `files` 行可直接被 `FileService.GetFile/GetFileAccessURL` 读取 |

## 4. UploadService RPC 与对象存储约定

- `InitiateUpload`：预留 pathname/size；single 返回 pre-signed PUT URL + headers；
  multipart 使用 `max(32 MiB, ceil(size/10000))` 或显式 `part_size`，创建并绑定
  `multipart_upload_id`，返回 `part_size` / `part_count`。
- `UpdateUploadPart`：校验 active/未过期、multipart id 与 part 序号，返回该片 pre-signed PUT URL、
  `content_length`（末片按余数）与分片布局；逐片元数据由 S3 `ListParts` 持有（schema 无分片表）。
- `CompleteUpload`：single 用 `HeadObject` 校验大小；multipart 用 `ListParts` 校验连续序号/片大小/
  可选客户端 ETag 后 `CompleteMultipartUpload`，再 `HeadObject` 复核；若对象已预完成导致
  `NoSuchUpload`，Head 大小一致时允许幂等 settle。随后原子创建 `files` 元数据（可带
  `knowledge_base_id`、metadata、visibility、hash 等）并返回 `access_url`。
- `AbortUpload`：active/cleaning 进入清理，先 abort multipart（忽略 `NoSuchUpload`）再删除对象
  （忽略缺失对象）；TTL 已过标 `expired`，否则 `released`；清理失败保持 `cleaning` 可重试；
  settled 拒绝。
- `GetUpload` / `ListUploads`：scope 内只读；List 默认 limit 50 / max 100，支持 statuses 与
  pathname 前缀、pre-pagination `total`。
- 错误映射：`ErrUploadNotFound` → `NotFound`；`ErrUploadExpired` /
  `ErrUploadInvalidTransition` → `FailedPrecondition`；`ErrUploadConflict` → `Aborted`；
  `ErrInvalidInput` → `InvalidArgument`；`ErrReferenceViolation` → `NotFound`；对象存储
  disabled/缺凭据/对象或 multipart 缺失 → `FailedPrecondition`；provider 失败 →
  `Unavailable`；不泄露 SQL、凭据或 provider 细节。

## 5. 真实 PG 与 fake HTTP 测试

- **Store 真实 PG（`store/file_upload_store_test.go`）**：
  - `TestFileUploadStoreStateMachineScopeAndExpiry`：创建/续期、size/partSize 与跨用户冲突、
    personal/workspace/跨用户隔离、multipart 绑定幂等/冲突、非法迁移、ClaimExpired、
    MarkExpired/MarkReleased 幂等、过期后 Touch/Attach/Complete/Initiate 拒绝、List 过滤/前缀/
    分页、DeleteTerminal 终态清理。
  - `TestFileUploadStoreCompleteCreatesFileAndRollsBack`：Complete 创建 File + KB link、重放幂等、
    冲突重放拒绝、缺失 KB 时 upload/file 整体回滚、修正后重试成功。
  - `TestFileUploadStoreValidationAndNilDB`：nil DB 与非法输入。
- **API 真实 PG + ConnectRPC + fake（`api/upload_service_pg_test.go`、`upload_handler_test.go`）**：
  - 全部 6 RPC actor 缺失/匿名 → `Unauthenticated`，参数校验 → `InvalidArgument`，nil DB → 通用
    `Internal`。
  - `TestUploadServicePGSingleAndMultipartLifecycle`：single 预签名 → fake 上传 → Complete →
    `FileService.GetFile/GetFileAccessURL` 衔接、Complete 幂等、multipart 分片 URL/内容长度 →
    服务端 ListParts 校验/完成 → 预完成 `NoSuchUpload` fallback → 不完整分片拒绝与 Abort 清理。
  - `TestUploadServicePGErrorsRollbackExpiryAndScope`：路径冲突/已有对象冲突、对象缺失/size 不匹配、
    KB FK 失败回滚、过期拒绝与 Abort→expired、personal/workspace/跨用户越权、
    Abort 清理失败保留 cleaning 后重试成功、无对象存储 fail closed。
- **对象存储 fake HTTP（`wiring/object_storage_test.go`）**：httptest fake S3 验证 Put/Head/Delete、
  multipart Create/UploadPart/分页 ListParts/Complete/Abort、presign 无网络 I/O 且使用注入 clock、
  404/500 错误分类与脱敏、预取消/运行中超时、env 与 KeyVaults 凭据（含 session token）以及
  `InMemoryObjectStorage` fake。
- 所有 PG 测试复用既有 `lobe_native_knowledge_{store,api,wiring}_*` 临时库与 `DROP DATABASE ...
  WITH (FORCE)` 清理，`-p 1` 串行运行；不删除 `lobechat_test_hl`。

## 6. 已知差异与缺口

1. **不在范围**：真实 S3 网络/集群、edge HTTP multipart 流式路由、病毒扫描、文档解析/Chunk
   自动工作流、RAG embedding、前端上传 UI、其它域。
2. **后台 sweeper**：store 提供 `ClaimExpired` / `DeleteTerminal` 原语，但本任务不实现周期任务调度；
   由后续装配/worker 接入。
3. **逐分片持久化**：`file_uploads` schema 只有 `multipart_upload_id` / `multipart_part_size`，
   不新增分片表；分片 ETag/Size 由 S3 `ListParts` 校验，Complete 以服务端列表为准。
4. **配额与去重**：不实现上传配额、`global_files` 去重 / 回填、`insertToGlobalFiles`；`Complete`
   的 `file_hash` 仅受现有 FK 约束。
5. **限时与取消**：对象存储错误统一脱敏；HTTP 取消/超时通过 context 传播；不接入真实集群级重试策略。

## 7. 验收命令与原始输出

### 7.1 基线确认与 worktree

```text
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-rewrite rev-parse HEAD
739a9cd83f69a9c3be82839f9b7c5254f9d00a4a
$ git -C /home/hardy/Workspace/LobeHub/lobehub-native-knowledge-upload-b status --short --branch
## refactor/native-layer3-knowledge-upload-b
```

实现提交：`3b3fa92d3980808d6951dcbe32739c76ea6f551e`。

### 7.2 `go test -p 1 -count=1 ./internal/domain/knowledge/...`

```text
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	32.404s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.045s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	106.599s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	18.415s
```

### 7.3 vet / lint / 双构建 / gen-check

```text
=== go vet ./... ===
EXIT 0
=== golangci-lint run ./internal/domain/knowledge/... ===
0 issues.
EXIT 0
=== golangci-lint run ./internal/platform/storage/... ===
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
=== go test -count=1 ./internal/platform/storage ===
ok  	github.com/hardy-one/lobehub-native/internal/platform/storage	0.010s
EXIT 0
```

### 7.4 工作区与临时库检查

```text
$ git status --short --branch
## refactor/native-layer3-knowledge-upload-b
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_knowledge_%' ORDER BY 1"
（无输出）
$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

结论：criterion 要求的真实 PG + fake HTTP 测试、vet、knowledge 域 lint、普通与
`CGO_ENABLED=0` 双构建、`make gen-check` 全部 exit 0；worktree 干净；无
`lobe_native_knowledge_*` 临时库残留，未删除 `lobechat_test_hl`；未 push。
