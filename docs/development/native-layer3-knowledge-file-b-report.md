> **历史快照**：本文记录 LOBE-754 交付当时的 File 写路径与装配状态；当前 knowledge 域 10/10 服务（含 FileService、UploadService）均已由 `internal/edge/assembly/runtime.go` 挂载。当前状态请以 `internal/domain/knowledge/api/README.md` 与 `internal/edge/assembly/README.md` 为准；历史门禁证据与数字保持原样。

# L3 knowledge 文件域 B 交付报告（LOBE-754）

## 1. 基线与交付标识

| 项目 | 值 |
| --- | --- |
| 主线 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`） |
| 启动前基线 SHA（已核验，worktree clean） | `321af90f25b8e93e7a64a8478eba362706484077`（`321af90f25b`） |
| 只读基线语义参照 | `/home/hardy/Workspace/LobeHub/lobehub`（`next`，冻结 `5270b46b30a`） |
| 本任务 worktree | `/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-file-b` |
| 本任务分支 | `refactor/native-layer3-knowledge-file-b`（从上述基线创建） |
| 实现提交 SHA | `a14499d885c392b1f50d125452f2271962495f73`（`a14499d885c`） |
| 提交主题 | `✨ feat(knowledge): add file hard delete, FileService API and S3 URL accessor (LOBE-754)` |
| 报告提交 | 本报告作为后续 `📝 docs(knowledge)` 提交；不 push |

主线 worktree 与只读基线均未写入；本分支未 push。

## 2. 交付范围

- **File store 写路径补齐**：保留 LOBE-724 的 `FileWriteStore` 软删 / 批量软删 / CRUD /
  分页查询，新增 `HardDeleteFile` / `HardDeleteFiles`，对齐基线 `FileModel.delete` /
  `FileDeletionRepository.deleteMany` 的物理删除、事务行锁、chunk / embedding /
  mirror document / async task / `global_files` 级联与 `knowledge_base_files` FK 级联。
  仍保持既有 `FileStore` 读和 `UpdateTaskIDs` 行为不变。
- **FileService 元数据 API**：新增独立 `proto/lobehub/v1/knowledge/file.proto`，
  定义 `CreateFile` / `GetFile` / `ListFiles` / `UpdateFile` / `DeleteFile` /
  `DeleteFiles` / `GetFileAccessURL` 7 个 unary RPC；实现 ConnectRPC handler、请求校验、
  分页过滤、KB link 同事务写入、硬删/软删模式、访问 URL、错误映射与脱敏。
- **对象存储预签名与 FileURLAccessor**：`internal/platform/storage` 新增可注入时钟 /
  HTTP client 的确定性 S3 SigV4 Query presigner；`internal/domain/knowledge/wiring`
  新增 `S3FileURLAccessor`（实现 `core.FileURLAccessor`），支持 env / KeyVaults 凭据、
  `/f/{id}` key 解析、公共域名 URL、SigV4 预签名、无凭据 / 禁用错误与秘密脱敏。
- **测试**：真实 PostgreSQL 17 临时库测试（store 级 + 生成 ConnectRPC client 的 API 级）
  覆盖 CRUD、分页过滤、workspace/personal 隔离、软删/硬删、KB link 一致性、唯一/FK
  约束、URL 生成（代理 / 签名成功 / `/f/{id}` 解析 / 无凭据 / 禁用 / internal URL）；
  固定 SigV4 向量、clock 确定性、注入 presigner/HTTP client 与 KeyVaults 解密测试；
  全程无外部网络访问。

### 2.1 改动文件

| 文件 | 说明 |
| --- | --- |
| `proto/lobehub/v1/knowledge/file.proto` | 新 FileService 契约（7 RPC + File / FileVisibility / FileDeleteMode / delete results） |
| `gen/go/lobehub/v1/knowledge/file*.go`、`gen/go/.../knowledgev1connect/file.connect.go`、`gen/ts/.../file_{pb,connect}.ts`、`gen/rust/.../lobehub.v1.knowledge*.rs` | 生成的 Go / TS / Rust 产物 |
| `internal/domain/knowledge/store/file_hard_delete.go` | `HardDeleteFile` / `HardDeleteFiles`、级联、`global_files` 回收与 `FileHardDeleteResult` |
| `internal/domain/knowledge/store/file_hard_delete_test.go` | 真实 PG 硬删级联 / 隔离 / 选项 / nil-context 测试 |
| `internal/domain/knowledge/api/file_handler.go`、`file_mapping.go`、`errors.go` | FileService ConnectRPC handler、映射与 `ErrFileNotFound` 错误码 |
| `internal/domain/knowledge/api/file_service_handler_test.go`、`file_service_pg_test.go` | actor / 参数校验与真实 PG ConnectRPC 生命周期测试 |
| `internal/platform/storage/presign.go`、`storage.go`、`presign_clock_test.go` | 可注入 clock/HTTP 的 SigV4 presigner 与固定向量测试 |
| `internal/domain/knowledge/wiring/file_url_accessor.go`、`file_url_accessor_test.go` | `FileURLAccessor`、env/KeyVaults 凭据与 URL 测试 |
| `internal/domain/knowledge/{store,api,wiring}/README.md`、`doc.go` | 映射、测试矩阵、差异与缺口文档 |
| `internal/domain/knowledge/store/fixtures_test.go` | 临时库清表加入 `custom_emojis` / `file_uploads` / `async_tasks`，避免测试间残留 |

## 3. 基线映射

基线文件位于 `/home/hardy/Workspace/LobeHub/lobehub`（`5270b46b30a`）。

| 本层实现 | 基线位置 | 语义对齐 |
| --- | --- | --- |
| `FileWriteStore.HardDeleteFile` / `HardDeleteFiles` | `packages/database/src/models/file.ts:197-277,363-364`；`packages/database/src/repositories/fileDeletion/index.ts:103-130,275-330` | `FOR UPDATE` 锁定 scope 内 live ordinary 行；删除 `file_chunks` / `embeddings` / `document_chunks` / `chunks`、scope 内 `source_type='file'` 镜像 `documents`、关联 `async_tasks`、`files`；`knowledge_base_files` 等 FK 级联；`global_files` 仅在无剩余文件且无 `custom_emojis` 引用时回收；`RestrictToCreator` 及 `RemoveGlobalFile` 选项对齐 |
| `FileService.CreateFile` | `apps/server/src/routers/lambda/file/upload.ts:96-370`；`file.ts:101-133` | 用 `CreateFileInput` 生成 `file_<12>`、默认 `public`、剥离 metadata 顶层 `agentShare`、同事务写 `knowledge_base_files`；要求调用方先提供对象 key/URL，不处理 multipart |
| `GetFile` / `ListFiles` | `file/queries.ts:16-49,99-130`；`file.ts:370-500,556-570` | scope / visibility / 软删 / ordinary `agentShare` 过滤、分类 / keyword / fileType / parent / visibility / 排序 / 分页；默认 limit 50、最大 100，`id ASC` tie-breaker |
| `UpdateFile` | `file/update.ts:16-70`；`file.ts:718-722` | 可空字符串显式空串清为 SQL NULL，空 patch 仍刷新 `updated_at`；不自动执行 `DocumentModel.syncFromFile`（缺口见 §6） |
| `DeleteFile` / `DeleteFiles` | `file/remove.ts:57-145` | 默认 `HARD` 对齐基线物理删除；显式 `SOFT` 保留 L3-30 的 `is_deleted=true` + `deleted_at=Clock`；批量先 `findByIds` 预检全部可见，再执行物理 / 软删 |
| `GetFileAccessURL` | `apps/server/src/services/file/index.ts:216-223`；`apps/server/src/services/file/impls/s3.ts:189-220` | 非 dev 且 file id 存在返回 `${LOBEHUB_URL || APP_URL}/f/{id}` 代理；dev/显式 full URL 走 path-style / virtual-host key 解析、公网域 URL 或 SigV4 presign |
| `S3FileURLAccessor` / `storage.Presigner` | `apps/server/src/modules/S3/index.ts:470-507`；`file.ts` `getKeyFromFullUrl` 语义 | 可注入 clock / HTTP client 的 SigV4 Query 预签名；`/f/{id}` 经 unscoped `SELECT url FROM files` 反查；凭据从 env 或 KeyVaults AES-GCM 解密；错误不含 secret |

## 4. 行为与错误约定

- 身份仅来自 `kernel.ActorContext`；缺失 / 匿名 / 非法 principal → `Unauthenticated`；
  personal（空白 workspace）与 workspace scope 在所有 RPC 上一致。
- 请求校验先于 DB：空 `file_type` / `name` / `url`、负 size、非法 visibility、非法
  delete mode、零/超限 limit、负 offset、空 id、空 value 等均返回 `InvalidArgument`；
  `DeleteFiles` 空列表短路返回 `deleted=0`。
- `CreateFile` / `UpdateFile` 的 FK / 唯一约束经 store `WriteError` 映射：
  `ErrConflict` → `AlreadyExists`，`ErrReferenceViolation` → `NotFound`，
  `ErrInvalidInput` → `InvalidArgument`；`knowledge_base_files` 插入失败回滚文件行。
- `DeleteFile` / `DeleteFiles` 默认 `HARD`（与基线一致）；`SOFT` 写回收站戳并保留
  `knowledge_base_files` link；硬删返回 `deleted`、`global_files_deleted`、
  `released_objects`（实际对象删除不在本层）。
- `GetFileAccessURL`：代理模式不依赖 S3 凭据；签名模式缺凭据 / 禁用返回
  `FailedPrecondition`，`/f/{id}` 反查失败返回 `NotFound`，所有 URL 错误按白名单消息
  映射且不泄露内部路径/凭据。

## 5. 真实 PG 与签名测试矩阵

| 测试 | 覆盖 |
| --- | --- |
| `store/TestFileWriteStoreHardDeleteCascadeAndGlobalFiles` | 软删保留行与 KB link；硬删清理 KB link、chunks/embeddings/document_chunks/file_chunks、镜像文档、async tasks、file_uploads 指针与 unreferenced global file；共享 hash / emoji 引用保留；批量去重与无 hash 文件 |
| `store/TestFileWriteStoreHardDeleteScopeAndGlobalFileOption` | personal/workspace/跨 workspace/private/agentShare/soft-deleted 隔离；`RemoveGlobalFile=false`；`RestrictToCreator`；可见 public 行跨成员删除 |
| `store/TestFileWriteStoreHardDeleteNilDBAndContext` | nil store/DB、空批量短路、取消 context 不改行 |
| `api/TestFileServicePGLifecycle` | 生成 ConnectRPC client 端到端：创建 / 读取 / 列表过滤排序分页 / 更新 / 时钟推进 / 代理 URL / 软删隐藏保留 link / 恢复后硬删级联 / 批量预检与硬删 |
| `api/TestFileServicePGConstraintsAndWorkspaceScope` | 负 size、缺失 hash/KB 引用与回滚、重复 id / client_id、workspace public/private、跨 workspace、personal 隔离、成员更新 public、受限/非受限批量删除 |
| `api/TestFileServicePGAccessURLModes` | 签名成功、`/f/{id}` 经真实 PG 反查、代理模式、无凭据 `FailedPrecondition`、禁用 `FailedPrecondition`、缺失文件 `NotFound`、错误不泄露 secret |
| `api/TestFileServiceHandlerRequiresActor` / `ValidationBeforeDatabase` | 7 RPC 缺失/匿名 actor；无 DB 参数校验与空批量短路 |
| `storage/TestPresignGetMatchesFixedVector` 等 | 固定 SigV4 向量签名、clock 确定性、PUT ACL、缺凭据不泄露、注入 HTTP client、clock 变更签名 |
| `wiring/TestS3FileURLAccessor*` | 代理/公共域名/签名/`/f/{id}` key 解析、internal URL、env 与 KeyVaults 凭据、无凭据/禁用、注入 presigner、secret 脱敏 |

## 6. 已知差异与缺口

1. **不处理 multipart / `file_uploads` 会话**：`CreateFile` 只落元数据，要求已有对象
   key/URL；不实现预签名上传、multipart、大小校验、病毒扫描。
2. **不实际删除存储对象**：硬删返回 `released_objects`，本层不调用 S3 DeleteObject；
   `CreateFile` 不实现 `insertToGlobalFiles` / 文件 hash 去重。
3. **权限 B 不在本任务**：未接 restricted knowledge-base 守卫、`withScopedPermission`
   RBAC 动作校验；只做 scope / visibility / ordinary `agentShare` 过滤。
4. **`UpdateFile` 不 sync mirror document**：基线 router 的 `DocumentModel.syncFromFile`
   未接；文件与文档树同步留在后续 app 任务。
5. **响应形状差异**：`File.url` 保留存储 key，访问 URL 通过独立
   `GetFileAccessURL` 获取（基线 router 内联返回 signing/proxy URL）；`source` 不做
   `toFileSource` 丢弃未知值；`UpdateFile` 返回完整 `File`。
6. **未挂载 edge / `cmd/lobe-core`**：装配属 LOBE-752/后续任务，不在本任务范围。
7. **软删回收站 restore/purge 与 `trash_items` 仍缺**：软删保持 L3-30 契约，只有显式
   `SOFT` 模式；硬删只处理 live 行。

## 7. 质量门禁原始输出

以下命令均在提交后于 worktree
`/home/hardy/Workspace/LobeHub/lobehub-native-knowledge-file-b` 执行：

```text
$ go test -p 1 -count=1 ./internal/domain/knowledge/...
?   	github.com/hardy-one/lobehub-native/internal/domain/knowledge	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/api	28.603s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/app	0.009s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/core	1.015s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/store	83.967s
ok  	github.com/hardy-one/lobehub-native/internal/domain/knowledge/wiring	16.085s
EXIT_CODE=0

$ go test -count=1 ./internal/platform/storage
ok  	github.com/hardy-one/lobehub-native/internal/platform/storage	0.009s
EXIT_CODE=0

$ go vet ./...
# (无输出)
EXIT_CODE=0

$ golangci-lint run ./internal/domain/knowledge/... ./internal/platform/storage/...
0 issues.
EXIT_CODE=0

$ go build ./...
# (无输出)
EXIT_CODE=0

$ CGO_ENABLED=0 go build ./...
# (无输出)
EXIT_CODE=0

$ make gen-check
cd proto && buf generate
sqlc generate
EXIT_CODE=0

$ (cd proto && buf lint)
# (无输出)
EXIT_CODE=0
```

临时库清理与分支状态：

```text
$ docker exec lobe-postgres psql -U postgres -Atc \
  "SELECT datname FROM pg_database WHERE datname IN ('lobechat_test_hl') OR datname LIKE 'lobe_native_knowledge_%' ORDER BY 1"
lobechat_test_hl

$ git status --porcelain
# (报告提交后为空)

$ git rev-parse HEAD
a14499d885c392b1f50d125452f2271962495f73
```

`lobe_native_knowledge_*` 临时库无残留，`lobechat_test_hl` 未被触碰或删除；
本分支未 push。
