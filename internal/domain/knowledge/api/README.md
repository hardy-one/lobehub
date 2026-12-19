# knowledge API — `KnowledgeService` KnowledgeBase ConnectRPC handler

本目录把 `lobehub.v1.knowledge.KnowledgeService` 中 8 个 KnowledgeBase unary RPC
接到 Layer 3 已有的 PostgreSQL store `internal/domain/knowledge/store`
（`NewKnowledgeBaseStore`）。业务规则（作用域谓词、软删除、`knowledge_base_files`
关联、文档 `knowledge_base_id` 同步、workspace visibility 同步、写错误分类）在
`../store`；本层只做协议适配：生成接口实现、请求校验与映射、响应映射、错误码
翻译、actor 注入消费与按请求构造 store。

本任务只修改 `proto/lobehub/v1/knowledge/knowledge.proto` 与 `gen/**` 的
KnowledgeService KnowledgeBase 契约，并一并提交 Go（pb/gRPC/Connect）、Rust
（prost/tonic）、TS（protobuf/connect-es）生成物。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `knowledge_base_handler.go` | `KnowledgeBaseHandler`：实现生成的 `KnowledgeServiceHandler` 接口、`NewKnowledgeBaseHandler(db)`、`Handler`/`Mount` 挂载辅助、8 个 RPC、actor 解析与按请求构造 `store.KnowledgeBaseStore` |
| `mapping.go` | `KnowledgeBaseVisibility` 枚举 ↔ `private`/`public` 字符串；`store.KnowledgeBaseRecord` → `KnowledgeBase`（optional/Timestamp/Struct 映射）；`KnowledgeBaseFileRecord` → `KnowledgeBaseFile`；基线 `mergeKnowledgeBaseCover` |
| `errors.go` | store `WriteError`/sentinel → `connect.Code` 映射；Internal/未知错误固定通用消息，不携带 cause/SQL/绑定值 |
| `doc.go` | 包注释 |
| `knowledge_base_handler_internal_test.go` | 包内单元/fake store 测试：请求→store input/patch 映射、scope（personal `WorkspaceID=nil` / workspace 指针）、错误码映射与脱敏、NotFound、dedicated library 拒绝 |
| `knowledge_base_handler_test.go` | 无 DB Connect 端到端测试：8 个 RPC actor 缺失/匿名 → `Unauthenticated`；参数校验 → `InvalidArgument`；nil DB 与伪造请求头 → 通用 `Internal` |
| `knowledge_base_pg_test.go`、`main_test.go` | 真实 PostgreSQL 17 集成测试（唯一临时库 + 全量 Goose 迁移，结束 `DROP DATABASE ... WITH (FORCE)` 且校验无残留）：8 个 RPC 生命周期、personal/workspace 作用域隔离、不可见资源 `NotFound`、workspace 文件/文档关联、DeleteAll 作用域与专用库保护 |

## 2. Proto 契约与 RPC ↔ 基线 procedure 映射

`proto/lobehub/v1/knowledge/knowledge.proto`
（`package lobehub.v1.knowledge`，`go_package` → `gen/go/lobehub/v1/knowledge`）：

```protobuf
service KnowledgeService {
  rpc CreateKnowledgeBase(CreateKnowledgeBaseRequest) returns (CreateKnowledgeBaseResponse);
  rpc GetKnowledgeBase(GetKnowledgeBaseRequest) returns (GetKnowledgeBaseResponse);
  rpc ListKnowledgeBases(ListKnowledgeBasesRequest) returns (ListKnowledgeBasesResponse);
  rpc UpdateKnowledgeBase(UpdateKnowledgeBaseRequest) returns (UpdateKnowledgeBaseResponse);
  rpc DeleteKnowledgeBase(DeleteKnowledgeBaseRequest) returns (DeleteKnowledgeBaseResponse);
  rpc DeleteAllKnowledgeBases(DeleteAllKnowledgeBasesRequest) returns (DeleteAllKnowledgeBasesResponse);
  rpc AddFilesToKnowledgeBase(AddFilesToKnowledgeBaseRequest) returns (AddFilesToKnowledgeBaseResponse);
  rpc RemoveFilesFromKnowledgeBase(RemoveFilesFromKnowledgeBaseRequest) returns (RemoveFilesFromKnowledgeBaseResponse);
}
```

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基线 `5270b46b30a`；
路径相对 `apps/server/src/routers/lambda/knowledgeBase.ts` 与
`packages/database/src/models/knowledgeBase.ts`）。

| Proto RPC | 基线 procedure（router） | 基线模型方法 | 本层实现（handler → store） | 请求 → 响应 |
| --- | --- | --- | --- | --- |
| `CreateKnowledgeBase` | `createKnowledgeBase` | `KnowledgeBaseModel.create` | `CreateKnowledgeBase` → `store.Create` | `CreateKnowledgeBaseRequest{name, avatar?, description?, cover?, visibility?}` → `{id}` |
| `GetKnowledgeBase` | `getKnowledgeBaseById` | `KnowledgeBaseModel.findById` | `GetKnowledgeBase` → `store.FindByID` | `{id}` → `{knowledge_base}`（缺失/不可见/软删 → `NotFound`） |
| `ListKnowledgeBases` | `getKnowledgeBases` | `KnowledgeBaseModel.query` | `ListKnowledgeBases` → `store.Query` | `{visibility?}` → `{knowledge_bases[]}`（`updated_at DESC`，排除 `agent`/`project` 专用库） |
| `UpdateKnowledgeBase` | `updateKnowledgeBase` | `KnowledgeBaseModel.update` | `UpdateKnowledgeBase` → `findById` 校验可见 + `mergeKnowledgeBaseCover` → `store.Update` | `{id, value{avatar?, cover?, description?, name?}}` → `{updated}` |
| `DeleteKnowledgeBase` | `removeKnowledgeBase` | `KnowledgeBaseModel.deleteWithFiles`（DB 侧为 `delete`） | `DeleteKnowledgeBase` → `findById` + dedicated 类型守卫 → `store.Delete` | `{id}` → `{deleted}` |
| `DeleteAllKnowledgeBases` | `removeAllKnowledgeBases` | `query` + 逐个 `deleteWithFiles` | `DeleteAllKnowledgeBases` → `store.Query`（含 `isUserKnowledgeBase`）→ 逐个 `store.Delete` | `{}` → `{deleted}` |
| `AddFilesToKnowledgeBase` | `addFilesToKnowledgeBase` | `KnowledgeBaseModel.addFilesToKnowledgeBase` | `AddFilesToKnowledgeBase` → `findById` 校验可见 → `store.AddFilesToKnowledgeBase` | `{knowledge_base_id, ids[]}` → `{files[]}` |
| `RemoveFilesFromKnowledgeBase` | `removeFilesFromKnowledgeBase` | `KnowledgeBaseModel.removeFilesFromKnowledgeBase` | `RemoveFilesFromKnowledgeBase` → `findById` 校验可见 → `store.RemoveFilesFromKnowledgeBase` | `{knowledge_base_id, ids[]}` → `{removed}` |

### 2.1 请求/响应字段说明

- **身份绝不入请求**：8 个请求都不带 `user_id` / `workspace_id`；actor 只从
  `kernel.ActorContextFrom(ctx)` 获取。`X-User-Id`、`X-Workspace-Id` 等头对身份与
  作用域无影响（测试覆盖）。
- **`CreateKnowledgeBaseRequest`**：对应基线 zod
  `{avatar?, cover?, description?, name, visibility?}`。`name` 必填且 handler 拒绝空串；
  `cover` 设置时按基线 `cover ? { cover } : undefined` 写入 `settings.cover`（空串不写）；
  `visibility` 未设置使用 schema 默认 `public`，显式 `UNSPECIFIED` 返回 `InvalidArgument`。
  响应 `{id}` 对应基线 `return data?.id`。
- **`ListKnowledgeBasesRequest`**：`optional visibility` 对应基线可选入参
  `{ visibility?: 'private' | 'public' }`；未设置返回全部匹配行。
- **`UpdateKnowledgeBaseValue`**：对应基线 `updatableKnowledgeBaseFields`
  `{avatar, cover, description, name}`；`value` 消息本身必须存在。`cover` 按基线
  `mergeKnowledgeBaseCover` 合并进现有 `settings`（删除旧 `cover` 键，非空则写入新值，
  保留其它 settings 键；空串删除 `cover`）。`updated` 为 store `Update` 返回的 SQL
  受影响行数（命中 1；`findById` 命中后写入 0 也转 `NotFound`）。
- **`DeleteKnowledgeBase`**：先 `FindByID` 校验可见性；`type` 为 `agent` / `project`
  的专用库按基线 `assertNotDedicatedKnowledgeBase` 返回 `PermissionDenied`；`deleted`
  为 store `Delete` 受影响行数。
- **`DeleteAllKnowledgeBases`**：空请求消息；先 `store.Query`（套用基线 `query` 的 ownership 与 `isUserKnowledgeBase` 过滤，排除 `agent` / `project` 专用库）取出可见用户知识库，再按顺序逐个 `store.Delete` 并累加受影响行数作为 `deleted`。
- **`AddFilesToKnowledgeBase`**：`ids` 可包含直接 `file_id` 与 `docs_*` 文档 id；返回
  store `AddFilesToKnowledgeBase` 的 `knowledge_base_files` 行（对应基线 `.returning()`），
  字段 `knowledge_base_id/file_id/user_id/workspace_id?/created_at`。
- **`RemoveFilesFromKnowledgeBase`**：`removed` 为 store 删除的 `knowledge_base_files`
  行数（对应基线 delete 结果 `rowCount`）。
- **`KnowledgeBase`** 映射 store 完整投影（16 列）：`id/name/description/avatar/type/
  user_id/client_id/is_public/settings/workspace_id/visibility/is_deleted/deleted_at/
  accessed_at/created_at/updated_at`。可空文本使用 proto3 `optional`，`is_public` 保留
  SQL NULL（nil → unset）；`settings` 为 `google.protobuf.Struct`（nil map → unset，
  非 nil 空 map → 空 `Struct`）；时间戳为 `google.protobuf.Timestamp`。`visibility`
  使用枚举 `KnowledgeBaseVisibility`（`PRIVATE`/`PUBLIC`）。

## 3. Actor 来源与中间件接线

- `kernel.WithActorContext(ctx, actor)` 注入认证层产出的不可伪造
  `*kernel.ActorContext`；handler 每个 RPC 先 `resolveActor(ctx)`：
  - context 无 actor、actor 为 `anonymous` / `webhook`（无 UserID）或 principal
    非法/缺 UserID → `CodeUnauthenticated`（不构造 store、不调用 service）；
  - 否则取 `actor.UserID()` 与 `actor.WorkspaceID()`。
- 每个 RPC 都按请求构造新的 `store.NewKnowledgeBaseStore`：
  `UserID = actor.UserID()`；`actor.WorkspaceID()` 为空时 `WorkspaceID = nil`
  （personal 模式），非空时传指针拷贝（workspace 模式）。store 实例不跨请求复用。
- 当前 edge 路由尚未挂载本服务；后续在边缘按认证结果注入 actor 即可：

```go
mux := http.NewServeMux()
api.NewKnowledgeBaseHandler(db).Mount(mux)

// Future edge middleware (sketch):
next := func(w http.ResponseWriter, r *http.Request) {
    if outcome := authenticate(r); outcome.Authenticated() {
        r = r.WithContext(kernel.WithActorContext(r.Context(), outcome.Actor))
    }
    mux.ServeHTTP(w, r)
}
```

API key scope、RBAC / resource-permission 校验属于 edge/后续任务，handler 当前不读
`APIKeyScopes`，也不调用 `assertKnowledgeBaseBrowsable` / `assertKnowledgeItemsAccessible`
等权限助手。

## 4. 错误码映射

| 条件 | 来源 | ConnectRPC code | 消息 |
| --- | --- | --- | --- |
| 无 actor / 匿名 / 非法 principal | `resolveActor` | `CodeUnauthenticated` | `authentication required` |
| nil 请求、缺 `id` / `knowledge_base_id` / `name`、缺 `value`、非法或 `UNSPECIFIED` visibility | handler 校验 | `CodeInvalidArgument` | 固定安全消息（如 `id is required`） |
| 资源缺失、软删除、跨 user/workspace、他人 private | `FindByID` 返回 nil | `CodeNotFound` | `knowledge base not found` |
| `DeleteKnowledgeBase` 命中 `type=agent/project` | handler 守卫 | `CodePermissionDenied` | `knowledge base belongs to an agent or project` |
| `store.ErrInvalidInput`（`WriteErrorInvalidInput`） | `mapStoreError` | `CodeInvalidArgument` | `invalid knowledge base input` |
| `store.ErrConflict`（`WriteErrorConflict`，如 `23505` 重复 link） | `mapStoreError` | `CodeAlreadyExists` | `knowledge base resource already exists` |
| `store.ErrReferenceViolation`（`WriteErrorReference`，如 `23503` 缺失文件） | `mapStoreError` | `CodeNotFound` | `referenced resource not found` |
| `store.ErrNilDB`、`WriteErrorDatabase`、未知/驱动错误 | `mapStoreError` | `CodeInternal` | 固定 `"internal error"`，不携带 cause/SQL/绑定值 |
| `context.Canceled` / `context.DeadlineExceeded` | `mapStoreError` | `CodeCanceled` / `CodeDeadlineExceeded` | `request canceled` / `request deadline exceeded` |

`connect.NewError` 只包装 `errors.New(message)`，不附加 `WriteError.Cause()` 或 metadata
details；测试断言消息中不含 SQLSTATE、约束名、SQL 片段或绑定值。

## 5. 测试与运行

```bash
export PATH="$PWD/.tools/bin:$PWD/.tools/cargo/bin:$PWD/tools/ts/node_modules/.bin:$PATH"
make gen && make gen-check
go test -count=1 ./internal/domain/knowledge/...
go vet ./internal/domain/knowledge/...
golangci-lint run ./internal/domain/knowledge/...
go build ./...
CGO_ENABLED=0 go build ./...
```

- 单元 / fake 测试不依赖 DB：`knowledge_base_handler_internal_test.go`（包 `api`）与
  `knowledge_base_handler_test.go`（包 `api_test`）。覆盖：8 个 RPC actor 缺失/匿名
  `Unauthenticated`、参数校验 `InvalidArgument`、store 写错误类型到错误码映射及脱敏、
  NotFound、personal/workspace store scope 构造、Create/Update/Add/Remove 参数映射、
  cover 合并、dedicated 库删除拒绝、伪造请求头无效、nil DB 通用 `Internal`。
- 真实 PostgreSQL 17 集成测试（`knowledge_base_pg_test.go` + `main_test.go`）：不 skip；
  每次运行创建唯一临时库 `lobe_native_knowledge_api_<pid>_<token>_main`，经
  `internal/platform/postgres/migrate.Up` 应用全部 Goose 迁移，结束时
  `DROP DATABASE ... WITH (FORCE)` 并校验 `lobe_native_knowledge_api_` 前缀无残留
  （不触碰既有 `lobechat_test_hl` 等其它库）。覆盖：
  - 8 个 RPC 全生命周期（创建/查询/列表/更新/删除/删除全部/加文件/移文件），
    包含 settings cover 合并/清除、`docs_*` 镜像文件解析、重复 link
    `AlreadyExists`、缺失文件引用 `NotFound`、文档 `knowledge_base_id` 设置与清除；
  - personal 与 workspace 作用域隔离：同 workspace public 共享、private 仅创建者、
    跨 workspace 隔离、personal ↔ workspace 隔离、List 过滤与不可见资源
    `NotFound`（Get/Update/Delete/AddFiles/RemoveFiles）、伪造头不越权；
  - workspace 文件关联：creator-owned 文件/文档 visibility 同步、link 归属 workspace；
  - `DeleteAllKnowledgeBases` 仅删除当前调用者作用域内可见的 live 用户知识库，保留他人
    private、其它 workspace、personal、已软删行以及 `type=agent` / `type=project`
    专用库；
  - 若并发测试导致 PostgreSQL `SQLSTATE 53200`（内存不足），使用 `-p 1` 串行复跑。

## 6. 已知缺口 / 不在范围

任务范围仅为 8 个 KnowledgeBase RPC + 现有 store 能力；以下基线能力未实现，**未用
假实现伪装**：

1. **未暴露的基线 procedures**：`setKnowledgeBaseVisibility`、
   `publishKnowledgeBaseToWorkspace`、`transferKnowledgeBase`、
   `copyKnowledgeBaseToWorkspace`、`reorderKnowledgeItems`、`repairKnowledgeTree`、
   `getAgentSpaces`。对应 store 能力（`setVisibility` / `transferTo` /
   `copyToWorkspace` / `reorderItems` / `reRootUnreachableDocuments` / agentSpaces）
   尚未实现，故不在本任务新增 RPC。
2. **权限与资源可见性**：基线 `assertKnowledgeBaseBrowsable`、
   `filterRestrictedKnowledgeBases`、`getUseLevelKnowledgeBaseIds`、
   `getWorkspaceScopedPermissionMatches`、`withScopedPermission`（RBAC
   `knowledge_base:create/update/delete`）、`assertKnowledgeItemsAccessible` 均未在
   handler 实现；列表不返回 `memberRestricted` / `permissionManageable`。当前仅按
   store 的 user/workspace/visibility 作用域隔离。`DeleteKnowledgeBase` 的
   agent/project 专用库守卫已保留，但无 permission resource 过滤。
3. **文件对象存储清理**：基线 `removeKnowledgeBase` / `removeAllKnowledgeBases` 使用
   `deleteWithFiles` 并调用 `FileService.deleteFiles` 删除 exclusive 文件；本层
   `DeleteAllKnowledgeBases` 逐个调用 `Delete`，只执行数据库删除（`knowledge_base_files`
   级联、`documents.knowledge_base_id` 置 NULL），不删除 `files` 行或对象存储文件。
4. **DeleteAll 与基线的剩余差异**：`DeleteAllKnowledgeBases` 现在先
   `store.Query`（与基线 `query()` 一致，套 `isUserKnowledgeBase()` 排除
   `agent` / `project` 专用库）再顺序逐个 `store.Delete`，不再调用 store
   `DeleteAll`。未实现的仅是后续的 `filterRestrictedKnowledgeBases` 与
   `deleteWithFiles` 文件对象清理（见第 2、3 条）；restricted 库暂不会被跳过。
5. **Update 无法表达 `null` 清空**：基线 `updatableKnowledgeBaseFields` 中
   `avatar` / `cover` / `description` 为 `nullish()`，`null` 会写 SQL NULL；
   proto3 `optional string` 只能区分「未设置」与「设置为某字符串」，无法表达显式
   `null`。当前未设置 = 不修改；设置空串 = 写入空串（`cover` 空串按基线删除 cover
   键）。需要清空为 SQL NULL 时属于契约缺口。
6. **NULL 与空串读取区分**：store `KnowledgeBaseRecord` 把 SQL NULL 文本列映射为
   `""`，响应映射再将 `""` 编码为 proto unset；因此数据库中显式 `''` 与 `NULL` 在
   响应中不可区分（记录在 proto 注释与 §2.1）。
7. **store 保留的基线宽松语义**：`AddFilesToKnowledgeBase` 不校验直接 file id 的
   user/workspace scope、不去重、不跳过已存在 link（冲突返回 `AlreadyExists`），且
   无跨语句事务；`RemoveFilesFromKnowledgeBase` 的归属由 link 表 scope 约束。两者均
   由 store 既有实现（L3-13）锁定，本层未额外收紧，详见 `../store/README.md` §7。
8. **List 投影**：store `Query` 返回完整 16 列投影（基线 router 只 select 子集），
   本层把完整记录映射到 `KnowledgeBase`；过滤/排序语义不变。无分页/limit/keyword。
9. **未覆盖的其它 knowledge 能力**：Document RPC、`cmd/lobe-core`/edge 服务器装配、
   RAG/chunk、文件解析、附件解析、前端调用方均不在本任务范围；`KnowledgeService`
   其余占位 RPC 尚未定义。
10. **集成测试口径**：当前 `KnowledgeBaseHandler` 直接接收 `*sql.DB` 并按请求构造
    `store.NewKnowledgeBaseStore`，尚未接入 edge authn 中间件；测试通过 httptest
    注入 `kernel.ActorContext` 驱动连接器到真实 PostgreSQL。
