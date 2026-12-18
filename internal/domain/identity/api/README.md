# identity API — `ResourcePermissionService` ConnectRPC handler

本目录把 `lobehub.v1.identity.ResourcePermissionService` 的 5 个 RPC 接通到 app 层
`app.ResourcePermissionService`。业务规则在 `../app` 与 `../core`，本层只做协议适配：
生成接口实现、请求校验与映射、响应映射、错误码翻译、actor 注入消费。

## 1. 文件

| 文件 | 职责 |
| --- | --- |
| `resource_permission_handler.go` | `ResourcePermissionHandler`：实现生成的 ConnectRPC handler 接口、`NewResourcePermissionHandler(service)`、`Handler`/`Mount` 挂载辅助、5 个 RPC 与 actor 解析 |
| `service.go` | 本层消费的 `Service` 接口（`*app.ResourcePermissionService` 满足）；协议测试可用 fake 替换 |
| `mapping.go` | 请求/响应枚举、资源类型、access level、legacy role、visibility、`UserProfile` 可选字段与 `Timestamp` 映射 |
| `errors.go` | `*app.Error` → `connect.Code` 映射；Internal/未知错误固定通用消息 |

## 2. RPC ↔ app 映射

| Proto RPC | 请求 → app input | 调用 app | 响应 |
| --- | --- | --- | --- |
| `AddCollaborators` | `resource_type`→`ResourceType`、`resource_id`、`access_level`、`user_ids` | `AddCollaborators(ctx, actor, AddCollaboratorsInput)` | `AddCollaboratorsResponse{items: Collaborator[]}` |
| `GetGeneralAccess` | `resource_type`、`resource_id` | `GetGeneralAccess(ctx, actor, type, id)` | `GetGeneralAccessResponse{access_level, can_manage, creator_id, visibility}` |
| `ListCollaborators` | `resource_type`、`resource_id` | `ListCollaborators(ctx, actor, type, id)` | `ListCollaboratorsResponse{items: Collaborator[]}` |
| `RemoveCollaborator` | `resource_type`、`resource_id`、`user_id` | `RemoveCollaborator(ctx, actor, type, id, user_id)` | `RemoveCollaboratorResponse{deleted, id}` |
| `SetGeneralAccess` | `resource_type`、`resource_id`、可选 `access_level` / 可选 legacy `role` | `SetGeneralAccess(ctx, actor, SetGeneralAccessInput)` | `SetGeneralAccessResponse{access_level, can_manage, creator_id, visibility}` |

枚举（`proto/lobehub/v1/identity/resource_permission.proto`）与基线对齐：

- `PermissionResourceType`：`AGENT` / `AGENT_GROUP` / `DOCUMENT` / `KNOWLEDGE_BASE` ↔
  `agent` / `agentGroup` / `document` / `knowledgeBase`（`PERMISSION_RESOURCE_TYPES`）。
- `ResourceAccessLevel`：`VIEW` / `USE` / `EDIT` ↔ `view` / `use` / `edit`
  （`RESOURCE_ACCESS_LEVELS`）。类型级合法性（如 document 不支持 `use`）仍由 app 判断，
  app BAD_REQUEST 映射为 `InvalidArgument`。
- `LegacyRole`：`EDITOR` / `VIEWER` ↔ `SetGeneralAccessInput.LegacyRole` 的
  `"editor"` / `"viewer"`；`SetGeneralAccess` 同时给 `access_level` 与 `role` 时由 app
  按基线 `accessLevel ?? legacyRole` 规则让 `access_level` 优先。
- `ResourceVisibility`：`PRIVATE` / `PUBLIC` ↔ app 响应字符串 `"private"` / `"public"`
  （SQL NULL 已由 app 归一为 `"public"`；其他意外值返回 `Internal`）。
- `UserProfile` 的 `avatar`/`email`/`full_name`/`username` 使用 proto3 `optional`，
  保留 SQL NULL 与空串的区别；`Collaborator.user` 未设置表示 profile 行缺失。
- `Collaborator.created_at` 为 `google.protobuf.Timestamp`（app `time.Time`）。

请求入口的语法校验（缺请求 / 未知或 UNSPECIFIED 枚举 / 空 `resource_id` / 空 `user_ids`
或空 `user_id` / `SetGeneralAccess` 缺 `access_level` 与 `role`）在 handler 侧返回
`InvalidArgument`；其余业务规则（批量上限、成员活跃性、类型级 access level、个人模式、
资源可见性、管理权）全部交给 app，保持单一规则源。

## 3. Actor 来源与中间件接线

- `kernel.WithActorContext(ctx, actor)` 把认证层产出的不可伪造 `*kernel.ActorContext`
  注入请求 context；`kernel.ActorContextFrom(ctx)` 供 handler 读取。context key 为未导出类型，
  外部不能用字符串 key 伪造。
- Handler 每个 RPC 先 `resolveActor(ctx)`：
  - context 无 actor、actor 为 `anonymous` / `webhook`（无 UserID）或 principal 非法 →
    `CodeUnauthenticated`（不调用 service）；
  - 否则调用 `app.ResourcePermissionService.ResolveActor(ctx, actor.UserID(), actor.WorkspaceID())`
    加载成员/RBAC，再以返回的 `app.ActorContext` 调用对应操作。
- **请求体/请求头不包含且不读取任何 actor、user id 或 workspace id**：请求只有资源数据
  （`resource_id` 与目标成员 `user_ids`/`user_id`）。`X-Workspace-Id`、`X-User-Id` 等头对
  handler 无影响。
- personal 模式（已认证 actor 的 `WorkspaceID()==""`）：`ResolveActor` 返回空 workspace
  actor，由 app 的 `validateActor` 拒绝为 `BAD_REQUEST "Resource permissions only apply
  inside a workspace"`，再映射为 `CodeInvalidArgument`（选择：个人模式属于请求语义错误，
  不是未认证；与基线 tRPC `permissionProcedure` 的 BAD_REQUEST 对齐）。
- 当前 edge 路由尚未挂载本服务；后续在 Hono/Connect 边缘路由为请求运行
  `authn.Authenticator.Authenticate` 后，把 `AuthOutcome.Actor` 通过
  `kernel.WithActorContext(r.Context(), outcome.Actor)` 注入即可（公开/匿名请求不注入
  或注入匿名 actor，handler 均回 `Unauthenticated`）：

```go
mux := http.NewServeMux()
api.NewResourcePermissionHandler(app.NewResourcePermissionService(db)).Mount(mux)

// Future edge middleware (sketch):
next := func(w http.ResponseWriter, r *http.Request) {
    if outcome := authenticate(r); outcome.Authenticated() {
        r = r.WithContext(kernel.WithActorContext(r.Context(), outcome.Actor))
    }
    mux.ServeHTTP(w, r)
}
```

API key scope 校验等授权维度属于未来 edge 中间件，handler 当前不读 `APIKeyScopes`。

## 4. 错误码映射

| app `ErrorKind` | 基线来源 | ConnectRPC code | 消息 |
| --- | --- | --- | --- |
| `BAD_REQUEST` | 个人模式、非法类型/级别/role/长度、非活跃成员 | `CodeInvalidArgument` | `app.Error.Message()` |
| `NOT_FOUND` | 资源缺失、软删除、跨 workspace、他人 private/owner | `CodeNotFound` | `app.Error.Message()`（`Resource not found`） |
| `FORBIDDEN` | 管理权不足（成员/非成员/缺 RBAC capability/被移除） | `CodePermissionDenied` | `app.Error.Message()` |
| `UNAUTHENTICATED` | app 收到无 UserID actor | `CodeUnauthenticated` | `app.Error.Message()` |
| `INTERNAL` | store/DB 故障 | `CodeInternal` | 固定 `"internal error"`，不携带 cause/SQL |
| 非 `*app.Error` / 未知 kind | — | `CodeInternal` | 固定 `"internal error"` |

handler 自身产生的前置校验/未认证错误同样只带安全消息；`connect.NewError` 只包装
`errors.New(message)`，不附加 `app.Error.Unwrap()` 的 cause 或任何 metadata details。

## 5. 生成与工具固定版本

- `protoc-gen-connect-go` 固定在 `Makefile` 的 `PROTOC_GEN_CONNECT_GO_VERSION := v1.21.1`
  （bootstrap 用 `go install connectrpc.com/connect/cmd/protoc-gen-connect-go@...` 到
  仓库本地 `.tools/bin`）；`proto/buf.gen.yaml` 增加 `local: protoc-gen-connect-go`，
  Go 产物落到 `gen/go`（`paths=source_relative`）。
- Go 模块 `connectrpc.com/connect v1.21.1` 锁定在 `go.mod`/`go.sum`，运行时 handler 与
  生成的 client/server 使用同一版本。
- 新增/修改的 proto、`gen/go`（protobuf + gRPC + ConnectRPC）、`gen/ts`（connect-es）、
  `gen/rust`（prost/tonic）均由 `make gen` 全量重生成并提交；`make gen-check` 校验零差异。
- `buf lint`（STANDARD，除已声明的 `PACKAGE_VERSION_SUFFIX`）与
  `buf breaking --against buf.baseline.bin` 通过；新增文件不破坏 Layer 0 基线。

## 6. 测试

- `resource_permission_handler_test.go`（无 DB，不 skip）：真实
  `ResourcePermissionHandler` + Connect Go client 经 `httptest`/h2c 覆盖 5 个 RPC 的
  请求→app input 与响应字段往返（枚举、legacy role、optional profile/字段、Timestamp）、
  protojson 字段名、空请求/畸形枚举/空 ID，以及错误码映射（含未知错误和内部错误脱敏、
  不泄漏原始 cause/SQL）。
- `resource_permission_pg_test.go` + `main_test.go`（真实 PG17，不 skip）：测试前创建唯一
  临时库 `lobe_native_identity_api_<pid>_<token>_main`，经 `internal/platform/postgres/migrate.Up`
  应用全量迁移，测试后 `DROP DATABASE ... WITH (FORCE)` 并检查无残留。通过注入真实
  `kernel.ActorContext` 的 HTTP 中间件 → handler → app → store 全链路验证：
  - 未认证/匿名 → `Unauthenticated`；personal 模式 → `InvalidArgument`；
  - owner 的 Add/List/Get/Set/Remove 成功链路、profile optional 字段、时间戳与 legacy role；
  - 跨 workspace 资源 → `NotFound`（即使请求带伪造 `X-Workspace-Id`/`X-User-Id` 头），
    他人 private 资源 → `NotFound`；
  - 非成员/普通成员管理他人资源 → `PermissionDenied`；
  - 非法枚举/空 ID/不支持的类型级 access level/非活跃成员/缺参 → `InvalidArgument`；
  - nil DB 导致的 store 错误 → `Internal` 且消息仅为 `"internal error"`。

运行：

```bash
go test -count=1 ./internal/domain/identity/... ./internal/edge/authn/... ./internal/kernel/...
go vet ./internal/domain/identity/... ./internal/kernel/... ./internal/edge/authn/...
golangci-lint run ./internal/domain/identity/... ./internal/kernel/... ./internal/edge/authn/...
go build ./...
make gen && make gen-check
```

## 7. 缺口 / 不在本任务范围

- 其余 18 个 identity service（`UserService`、`ApiKeyService` 等）仍未定义；`IdentityService`
  仍是 Layer 0 空占位。
- API key scope 限制、workspace membership 路由守卫、限流/tracing 等 edge 中间件尚未接线。
- 基线 `listCollaborators` 返回完整数组（OpenAPI 分页 schema 未在 tRPC 路由实现），proto 也
  不做分页；后续如需要再加 cursor/page 字段。
- 响应 `visibility` 仅暴露基线的 `private`/`public`；内部 `owner` 等非 schema 值会按
  `Internal` 处理，不对外暴露。
- `AddCollaborators` 批量写入仍由 app 逐条事务 upsert（≤100），不在 handler 层合并。
