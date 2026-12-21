# L3 knowledge 存储 C 交付报告（LOBE-791）：Upload/File 对象写入删除闭环与 Document source 签名 URL

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`） |
| 启动前基线 SHA（已核验） | `3ee1fea7016cea7c231fcff6da820e811d728eed` |
| 只读基线语义参照 | `/home/hardy/Workspace/LobeHub/lobehub`（`next`，冻结 `5270b46b30a`） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-storage-c` |
| 本任务分支 | `refactor/native-layer3-knowledge-storage-c`（从上述基线创建） |
| 实现提交 SHA | `632d3c81487500e47f340173d28252b056ec4a40`（`632d3c81487`） |
| 提交主题 | `✨ feat(knowledge): close object storage write/delete loop and document source URLs (LOBE-791)` |
| 报告提交 | 本报告作为后续 `📝 docs(knowledge)` 提交；不 push |

主线 worktree 与只读基线均未写入；本分支未 push。

## 2. 交付范围

1. **Upload Complete 对象写入/确认闭环**（`proto/lobehub/v1/knowledge/upload.proto`、
   `internal/domain/knowledge/api/upload_handler.go`、`wiring/upload_object_store.go`）
   - `CompleteUploadRequest` 新增向后兼容的可选字段 `optional bytes content = 18` 与
     `optional string content_type = 19`（仅新增字段，`buf breaking` 通过）。
   - single 上传传入 `content` 时：先校验长度等于预留 `size`（不匹配 `InvalidArgument`，不写
     对象/元数据），再经可注入 `ObjectStorage.PutObject`（`wiring.WriteUploadObject`）写入，
     并用 `HeadObject` 复核；写入失败返回 `Unavailable`/`FailedPrecondition`，预留保持
     `active`、不落 `files` 元数据，可重试；已 settled 重放幂等返回既有 File，不重复写对象或
     元数据；multipart 拒绝 `content`；`content` 未设置时保持原 pre-signed PUT + `HeadObject`
     确认流程不变；零字节 `content` 与未设置可区分。
   - `AbortUpload` 复用 `wiring.DeleteUploadObject`（abort multipart + delete object，缺失幂等）。

2. **文件硬删对象清理**（`store/file_hard_delete.go`、`api/file_handler.go`、`wiring/upload_object_store.go`）
   - `FileHardDeleteOptions` 新增 `ObjectDeleter FileObjectDeleter`；`HardDeleteFile` /
     `HardDeleteFiles` 在数据库级联与 `global_files` 回收之后、事务提交之前，对 `Released` 行的
     `files.url` 去重并调用 `DeleteFileObject`。
   - 删除失败回滚整个事务并返回 `*store.ObjectCleanupError`，API 映射为 `Unavailable`
     （禁用/缺凭据为 `FailedPrecondition`），不泄露凭据/SQL/provider 细节；行与对象保留，可重试。
   - `FileServiceHandler` 默认装配 `S3ObjectStorageFromEnv`，支持
     `WithFileServiceObjectStorage` 注入 fake；对象存储禁用/未配置时退化为 DB-only 删除并返回
     `released_objects`（兼容旧行为）；`internal://`、`/f/{id}`、外部 URL 由
     `StoredObjectKey` / `S3ObjectStorage.ResolveObjectKey` 跳过，避免误删。

3. **过期上传清理**（`wiring/upload_object_store.go`）
   - 新增 `SweepExpiredUploads`：按 actor scope `ClaimExpired` → 删除 multipart/object →
     `MarkExpired` → `DeleteTerminal`，镜像基线 `sweepFileUploads`；单个清理失败保留 `cleaning`
     并计入 `Failed`，lease 过期后重试；无对象存储 fail closed。

4. **Document source 签名 URL 输出**（`api/document_handler.go`、`api/knowledge_base_handler.go`）
   - `KnowledgeBaseHandler` 新增 `urlAccessor`（默认 `NewS3FileURLAccessorFromEnv`，支持
     `WithKnowledgeBaseURLAccessor` 注入）。
   - `GetDocument` 按基线 `getDocumentById` 守卫（`source` 非空、`source_type='file'` 或有
     `file_id`、非绝对 `http(s)` URL）解析 `source`：非 development 返回
     `/f/{file_id || document_id}` 代理 URL；development 返回公共域名或 SigV4 预签名 URL
     （`X-Amz-Expires` 取 `S3_PREVIEW_URL_EXPIRE_IN`，默认 7200s）；禁用/缺凭据/缺配置返回
     `FailedPrecondition`，不静默回退原文。`QueryDocuments` / 历史读取保持数据库原文（基线仅
     `getDocumentById` 内联签名）。
   - 现有 `Document.source` 与 `FileService.GetFileAccessURL` 已承载该输出，未新增 RPC/字段。

5. **文档**：更新 `internal/domain/knowledge/{store,api,wiring}/README.md`（映射、测试矩阵、差异与缺口）。

### 2.1 改动文件

| 文件 | 说明 |
| --- | --- |
| `proto/lobehub/v1/knowledge/upload.proto` | `CompleteUploadRequest.content` / `content_type` 与对象写入语义 |
| `proto/lobehub/v1/knowledge/file.proto` | 硬删对象清理与 `released_objects` 说明（仅注释） |
| `proto/lobehub/v1/knowledge/knowledge.proto` | `GetDocument` source 解析说明与 `Document.source` 注释 |
| `gen/go/...`、`gen/ts/...`、`gen/rust/...` | `buf generate` 生成物 |
| `internal/domain/knowledge/store/file_hard_delete.go` | `FileObjectDeleter`、`ObjectCleanupError`、事务内对象清理 |
| `internal/domain/knowledge/wiring/upload_object_store.go` | URL→key、`FileObjectDeleter`、`WriteUploadObject`、`DeleteUploadObject`、`SweepExpiredUploads` |
| `internal/domain/knowledge/api/upload_handler.go` | `CompleteUpload` content 写入、`AbortUpload` 复用清理 helper |
| `internal/domain/knowledge/api/file_handler.go` | `FileServiceHandler` 对象存储注入与硬删错误映射 |
| `internal/domain/knowledge/api/knowledge_base_handler.go` | `urlAccessor` 与 handler options |
| `internal/domain/knowledge/api/document_handler.go` | `GetDocument` source 解析 |
| `internal/domain/knowledge/api/storage_closure_pg_test.go` | 真实 PG + fake object store 的 API 闭环测试 |
| `internal/domain/knowledge/wiring/upload_object_store_test.go` | URL→key、deleter、真实 PG sweep + httptest fake S3 测试 |
| `internal/domain/knowledge/store/file_hard_delete_test.go` | 事务边界对象清理与回滚重试测试 |
| `internal/domain/knowledge/{store,api,wiring}/README.md` | 映射、测试矩阵、差异与缺口 |

## 3. 基线语义映射

基线事实来自只读 `/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）：

| 本层实现 | 基线位置 | 语义 |
| --- | --- | --- |
| `CompleteUpload` + `WriteUploadObject` | `apps/server/src/services/file/index.ts` `uploadBuffer` / `S3StaticFileImpl.uploadBuffer`、`routers/lambda/upload.ts` | 服务端字节写入对象存储后落 File 元数据；本层以可选 `content` 接入既有 upload 预留状态机，未设置时保持 presigned 上传确认 |
| `FileObjectDeleter` / `HardDeleteFile(s)` 对象清理 | `routers/lambda/file/remove.ts` `removeFile` / `removeFiles`（`fileModel.delete` 后 `fileService.deleteFile(s)`）、`FileModel.delete` / `FileDeletionRepository.deleteRows` | 基线 DB 事务提交后删除 `released` 对象；本层改为事务提交前删除，失败回滚可重试，成功时响应仍返回 `released_objects` |
| `SweepExpiredUploads` | `apps/server/src/services/fileUpload.ts` `sweepFileUploads`、`FileUploadModel.claimExpiredBatch/deleteTerminalBatch` | `ClaimExpired` → abort multipart/delete object → `MarkExpired` → `DeleteTerminal`；失败保留 `cleaning` 供下轮重试 |
| `GetDocument` source 解析 | `apps/server/src/routers/lambda/document.ts:273-295` `getDocumentById`、`services/file/index.ts` `getFileAccessUrl` | 同一守卫（非空、`sourceType === 'file' || fileId`、非 `http(s)://`）→ 生产 `/f/{fileId || id}`、development `getFullFileUrl`（公共域名 / SigV4） |
| `GetFileAccessURL` | `services/file/index.ts:216-223` `getFileAccessUrl` | 既有实现保持不变；新增测试覆盖签名过期参数、禁用、缺凭据、缺配置路径 |

## 4. 真实 PG 与 fake 测试

所有 PG 测试复用既有 `lobe_native_knowledge_{api,store,wiring}_*` 临时库与 `DROP DATABASE ...
WITH (FORCE)` 清理，`-p 1` 串行运行；不删除 `lobechat_test_hl`。

- **API 真实 PG + fake object store（`api/storage_closure_pg_test.go`）**
  - `TestUploadServicePGCompleteWritesObjectContent`：`content` 写入 → 对象可 `HeadObject`、
    `GetFile` 元数据可见；Complete 重放幂等不重复；长度不匹配 `InvalidArgument` 且零写入；
    `PutObject` 失败 `Unavailable`、预留保持 `active`、零 `files` 行，恢复后重试成功；multipart
    拒绝 `content`；零字节 `content` 写入；无对象存储 `FailedPrecondition`。
  - `TestFileServicePGHardDeleteObjectCleanup`：单条/批量硬删删除对象与 global_files；对象删除
    失败 `Unavailable` 且 files/global_files/对象保留，重试成功；批量部分失败回滚全部行、重试
    完成；`RemoveGlobalFile=false` 保留对象；`internal://` 跳过；禁用存储退化为 DB-only 并返回
    `released_objects`。
  - `TestDocumentServicePGSourceURLResolution`：代理模式 `/f/{fileId}` 与 `/f/{docId}`；绝对
    URL / web / api source 原样；SigV4 签名 URL（`X-Amz-Expires=900`、`X-Amz-Signature`、
    `X-Amz-Date`，不含 secret）；禁用/缺凭据/缺配置（dev）`FailedPrecondition`；缺配置 prod 仍
    返回代理 URL；nil accessor 仅在需要解析时 `FailedPrecondition`。
- **Wiring 真实 PG + fake object store / httptest fake S3（`wiring/upload_object_store_test.go`）**
  - `TestStoredObjectKeyAndS3ResolveObjectKey`：raw key / leading slash / internal / proxy /
    full URL；path-style 与 virtual-host bucket 解析；外部 host 拒绝。
  - `TestFileObjectDeleter`：删除、跳过、缺失幂等、失败传播、禁用存储 no-op、nil deleter。
  - `TestSweepExpiredUploadsPG`：过期 single/multipart、stale cleaning、terminal retention 清理、
    非过期保留、失败保留 `cleaning` 后按 lease 重试成功、nil 存储与取消 context。
  - `TestSweepExpiredUploadsWithFakeS3HTTP`：`S3ObjectStorage` 经 httptest fake S3 完成过期上传
    对象删除并验证收到 `DELETE` 请求。
- **Store 真实 PG（`store/file_hard_delete_test.go`）**
  - `TestFileWriteStoreHardDeleteObjectDeleterTransactionBoundary`：失败 `ObjectCleanupError`
    （固定消息）回滚 files/global_files；重试成功；批量相同 URL 去重；`RemoveGlobalFile=false`
    不调用 deleter。

## 5. 验收命令原始输出

### 5.1 `go test -p 1 -count=1 ./internal/domain/knowledge/...`

```text
=== go test -p 1 -count=1 ./internal/domain/knowledge/... ===
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	69.721s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.013s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.094s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	97.025s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	23.823s
EXIT 0
```

### 5.2 `go vet` / `golangci-lint` / 双构建

```text
=== go vet ./... ===
EXIT 0
=== golangci-lint run ./internal/domain/knowledge/... ===
0 issues.
EXIT 0
=== go build ./... ===
EXIT 0
=== CGO_ENABLED=0 go build ./... ===
EXIT 0
```

### 5.3 `make gen-check` 与 proto 兼容检查

```text
=== make gen-check ===
cd proto && buf generate
sqlc generate
EXIT 0

$ cd proto && buf lint && buf breaking --against buf.baseline.bin
PROTO LINT/BREAKING OK
```

### 5.4 工作区与临时库检查

```text
$ git status --short --branch
## refactor/native-layer3-knowledge-storage-c

$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'lobe_native_knowledge_%' ORDER BY 1"
（无输出）

$ docker exec lobe-postgres psql -U postgres -Atc "SELECT datname FROM pg_database WHERE datname = 'lobechat_test_hl'"
lobechat_test_hl
```

## 6. 已知差异与缺口

1. **Document 删除级联不在本任务**：`DeleteDocument` / `DeleteDocuments` 仍只删 `documents`
   行与权限行，不删除关联 `files` 行 / 对象 / page room（基线 `DocumentService.deleteDocument`
   的 `deleteFile` 与 `dropPageRooms`）；本任务只补齐 `FileService` 硬删的对象清理。
2. **KB 删除对象清理不在本任务**：`DeleteKnowledgeBase` / `DeleteAllKnowledgeBases` 仍未实现
   基线 `deleteWithFiles` 的 exclusive 文件删除与对象清理。
3. **周期调度 / edge 装配不在本任务**：`SweepExpiredUploads` 仅提供一次性清理函数；周期任务
   调度、KeyVaults 按用户凭据注入与 `cmd/lobe-core` / edge 挂载由后续装配任务完成。
4. **S3 删除与 DB commit 非原子**：对象删除在事务提交前执行；若对象删除成功但 DB commit
   失败，行仍在而对象已缺失，重试会按幂等删除（缺失对象视为成功）并完成落库；若对象删除失败，
   事务回滚，行与对象均保留可重试。这是在不新增清理表前提下对“可重试清理边界”的取舍。
5. **不接真实 S3/集群与凭据运维**：测试使用 in-memory fake 与 httptest fake S3；真实
   S3/集群、multipart 流式路由、病毒扫描、解析/向量检索与对象生命周期归档不在范围。
6. **`CompleteUpload.content` 为单对象服务端写入**：不支持 multipart 内容写入（multipart 仍走
   presigned part 上传）；大对象应继续使用 presigned 直传。
