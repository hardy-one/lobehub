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
- 本服务已由 `internal/edge/assembly/runtime.go` 经 `NewResourcePermissionHandler` 挂载到 edge ConnectRPC mux；edge authn 中间件为请求运行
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

API key scope 校验由已挂载的 edge `internal/edge/middleware` 中间件完成（见 §9.3），handler 本身不读 `APIKeyScopes`。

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
  已扩展为 Session / SessionGroup RPC（见 §8），其余 RPC 待后续任务。
- API key scope 限制、workspace membership 路由守卫、限流/tracing 等 edge 中间件尚未接线。
- 基线 `listCollaborators` 返回完整数组（OpenAPI 分页 schema 未在 tRPC 路由实现），proto 也
  不做分页；后续如需要再加 cursor/page 字段。
- 响应 `visibility` 仅暴露基线的 `private`/`public`；内部 `owner` 等非 schema 值会按
  `Internal` 处理，不对外暴露。
- `AddCollaborators` 批量写入仍由 app 逐条事务 upsert（≤100），不在 handler 层合并。

## 8. Session / SessionGroup ConnectRPC（L3-26 identity API A）

`proto/lobehub/v1/identity/identity.proto` 的 `IdentityService` 已由 Layer 0 空占位扩展为
18 个 unary RPC，把 L3-25 合入的 `store.SessionStore` / `store.SessionGroupStore`
接到 ConnectRPC。`ResourcePermissionService`（`resource_permission.proto` +
`resource_permission_handler.go` + `service.go`）保持原有 API 与行为不变。

基线 checkout：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基线 `5270b46b30a`），主要依据：

- `packages/database/src/models/session.ts` / `sessionGroup.ts`（store 逐方法对齐的基线模型）
- `apps/server/src/routers/lambda/session.ts`（当前基线仅剩 `createSession` / `updateSession`
  兼容适配器）
- `apps/server/src/routers/lambda/sessionGroup.ts`（`createSessionGroup` /
  `publishSessionGroupToWorkspace` / `getSessionGroup` / `removeSessionGroup` /
  `updateSessionGroup` / `updateSessionGroupOrder`）
- `internal/domain/identity/store/session_store.go` / `session_group_store.go` /
  `session_records.go` 及其 README §6（作用域、软删/可见性、孤儿清理、发布与 FK 语义）

命名说明：`docs/development/native-migration-contract-map.md` §3.2 把 Session / SessionGroup
规划在 `lobehub.v1.conversation.SessionService` / `SessionGroupService`；本任务
（LOBE-719）明确要求扩展 `proto/lobehub/v1/identity/identity.proto` 的 `IdentityService`，
且 L3-25 存储位于 `internal/domain/identity/store`，因此本实现按任务口径落在
`IdentityService`。后续如按 contract-map 拆出 conversation service，可迁移/别名化而不改变
store 语义。

基线服务层对应（可复核）：`apps/server/src/services/` 下不存在独立的 Session / SessionGroup
service 文件；`apps/server/src/routers/lambda/session.ts` 当前只定义 `createSession`
（经 `AgentService.createAgent` + `createAgentDirectChannel` 适配，并直接拒绝 `type='group'`）
与 `updateSession`（`resolveAgentReference` + `assertCanUseConversationTargets` +
`AgentModel.touchUpdatedAt`），其余 Session 能力位于 `SessionModel`（store 对齐的
`query/findByIdOrSlug/hasMoreThanN/create/createInbox/update/delete/batchDelete/deleteAll/
deleteEmptyShellsByIds`）；`sessionGroup.ts` 的 6 个 procedure 直接调用 `SessionGroupModel`
（`create/query/findById/update/updateOrder/publishToWorkspace/delete`），REST 层
`packages/openapi/src/services/session-group.service.ts` 只是对这些 procedure 的复用，不引入
新的存储语义。本实现对这些 `session.ts` / `sessionGroup.ts` procedure 的映射见 §8.2 表，
对无 router 入口但 store/model 已支撑的操作直接暴露同名语义 RPC 并标注。

### 8.1 文件

| 文件 | 职责 |
| --- | --- |
| `session_handler.go` | `SessionHandler`：实现生成的 `IdentityServiceHandler` 接口（18 个 RPC）、`NewSessionHandler(db)`、`Handler`/`Mount`、`resolveActor`、按 actor 每请求构造 `SessionStore` / `SessionGroupStore` |
| `session_mapping.go` | `store.SessionRecord` / `SessionAgentRecord` / `SessionGroupRecord` → proto 映射；proto 请求 → store 输入 / `SessionUpdate` / `SessionGroupUpdate`；JSON（`Struct`/`Value`）、Timestamp、nullable 与 tri-state patch 映射 |
| `session_errors.go` | session store 错误 → ConnectRPC code：`InvalidArgument` / `NotFound` / `FailedPrecondition` / `Canceled` / `DeadlineExceeded` / 固定 `Internal`，不转发 SQL/cause |
| `session_test_support_test.go` | 测试共用：`startSessionServer`（h2c/httptest + 注入 `kernel.ActorContext`）、struct/value helper、通用 `Internal` 断言 |
| `session_handler_auth_test.go` | 全部 18 RPC：缺失 actor / anonymous → `Unauthenticated`；nil DB → 固定 `Internal "internal error"`；各类参数/枚举/空 patch 校验 → `InvalidArgument` |
| `session_handler_pg_test.go` | 真实 PG：session 创建（agent/group/默认配置/完整 config/JSON 字段/slug probe）、详情、列表/分页/关系、inbox、`HasMoreThanN`、更新（set/clear/NULL/时间戳）、单删/批量删/全部删、空 shell 删除、个人作用域跨用户隔离、孤儿 agent 清理 |
| `session_handler_workspace_pg_test.go` | 真实 PG：workspace 创建归属、同 workspace 成员可见/可更新、跨 workspace 与 personal 隔离 `NotFound`、伪造 `X-User-Id`/`X-Workspace-Id` 头无效、workspace `DeleteAllSessions` 范围 |
| `session_group_handler_pg_test.go` | 真实 PG：group 创建默认值/可见性、列表排序（sort ASC NULLS LAST, created_at DESC）、查找、更新/清空 sort、批量排序（忽略越权 id）、软删隐藏、单删/全部删；workspace public/private/legacy owner 可见性、publish 单向与 private 子项拒绝、删除 FK `SET NULL` 清理、跨 workspace/personal 隔离 |

### 8.2 文件/字段与 RPC ↔ 基线/store 映射

Proto 新增枚举与消息（`package lobehub.v1.identity`）：

- `SessionType`：`AGENT` / `GROUP` ↔ 基线 `SESSION_TYPE` `'agent'` / `'group'`。
- `SessionGroupVisibility`：`PRIVATE` / `PUBLIC` ↔ 基线 `SESSION_GROUP_VISIBILITY`；
  `OWNER` 为旧数据只读值（`session_groups.visibility='owner'`），响应可映射，create 拒绝。
- `NullableString` / `NullableBool` / `NullableInt32` / `NullableSessionType`：
  tri-state patch 包装（消息缺失=不改；消息存在但内部 `value` 缺失=写 SQL NULL；有值=赋值，
  包含空串/0/false），用于 `UpdateSession` 与 `UpdateSessionGroup.sort`。
- `Session`：`sessions` 全列（`id, slug, title, description, avatar, background_color, type,
  user_id, group_id, pinned, client_id, workspace_id, created_at, updated_at, accessed_at`），
  可空列用 proto3 `optional` 保留 SQL NULL 与值的区别。
- `SessionAgent`：`agents` 经 `agents_to_sessions` 读取的完整投影（36 字段，含 tags/
  chat_config/plugins/few_shots/params/tts/opening_questions/editor_data/pinned/
  session_group_id/agency_config/workspace_id/visibility/name/metadata/profile/society_id/
  deleted_at/is_deleted 等）；JSON 对象用 `Struct`、任意 JSON 用 `Value`，`nil` 表示 SQL NULL。
- `SessionGroup`：`session_groups` 全列（`id, name, sort, user_id, client_id, workspace_id,
  visibility, deleted_at, is_deleted, accessed_at, created_at, updated_at`），`sort` 为
  `optional int32` 区分 NULL 与 0。
- `SessionWithRelations`（列表项：session + 关联 agents + joined group）、`SessionDetail`
  （详情：session + 首个 live agent + group）。
- 创建请求映射 store 的 `CreateSessionParams` / `AgentCreateConfig` / `SessionCreateFields`；
  `id`/`slug` 是 store 支持的可选扩展（空值由 store 生成 `ssn_<12>` / 随机两段 slug），
  `AgentCreateConfig` 覆盖 `SessionModel.create` 映射的 17 个 agent config 字段。

| Proto RPC | 基线方法 / procedure | store 方法 | 请求 → 响应 |
| --- | --- | --- | --- |
| `ListSessions` | `SessionModel.query`（基线 `{current?, pageSize?}` 默认 0/9999） | `SessionStore.Query` | `{current?, page_size?}` → `{items: SessionWithRelations[]}`（排除 `inbox`，`updated_at DESC`） |
| `GetSession` | `SessionModel.findByIdOrSlug` | `SessionStore.FindByIdOrSlug` | `{id_or_slug}` → `{detail: SessionDetail}`；缺失/不可见/软删 → `NotFound` |
| `HasMoreThanNSessions` | `SessionModel.hasMoreThanN` | `SessionStore.HasMoreThanN` | `{n}` → `{has_more}`；`n < 0` → `InvalidArgument`；与基线一致不排除 inbox |
| `CreateSession` | `SessionModel.create`（基线 `session.createSession` 当前为 AgentService 适配器） | `SessionStore.Create` | `{id?, slug?, type, session?, config?}` → `{session: Session}`；`type` 必填；slug 命中同 scope 现有行时返回已有行 |
| `CreateInboxSession` | `SessionModel.createInbox` | `SessionStore.CreateInbox` | `{config?}` → `{session}`；已存在时返回现有行（基线返回 `undefined`） |
| `UpdateSession` | `SessionModel.update`（基线 `session.updateSession` 当前为 agent 触达适配器） | `SessionStore.Update` | `{id, value{...}}` → `{session}`；`value` 必填且至少一字段，不隐式 bump `updated_at`；不可见/缺失 → `NotFound` |
| `DeleteSession` | `SessionModel.delete` | `SessionStore.Delete` | `{id}` → `{orphaned_agent_ids[], deleted}`；缺失/跨 scope → `NotFound` |
| `BatchDeleteSessions` | `SessionModel.batchDelete` | `SessionStore.BatchDelete` | `{ids[]}` → `{orphaned_agent_ids[], deleted}`；空列表 no-op；非空全不可见 → `NotFound`；部分越权 id 按基线跳过 |
| `DeleteAllSessions` | `SessionModel.deleteAll` | `SessionStore.DeleteAll` | `{}` → `{deleted}`（按 store 语义删除 caller agents scope 内全部 live agents） |
| `DeleteEmptySessionShells` | `SessionModel.deleteEmptyShellsByIds` | `SessionStore.DeleteEmptyShellsByIDs` | `{ids[]}` → `{deleted}`（有 topics 或 messages 引用则保留） |
| `GetSessionGroup` | 基线 procedure `sessionGroup.getSessionGroup` / `SessionGroupModel.query` | `SessionGroupStore.Query` | `{}` → `{groups[]}`（`sort ASC NULLS LAST, created_at DESC`） |
| `FindSessionGroup` | `SessionGroupModel.findById` | `SessionGroupStore.FindByID` | `{id}` → `{group}`；缺失/软删/不可见 → `NotFound` |
| `CreateSessionGroup` | 基线 procedure `sessionGroup.createSessionGroup` / `SessionGroupModel.create` | `SessionGroupStore.Create` | `{name, sort?, visibility?}` → `{group}`；`name` 非空；`visibility` 缺省 public，拒绝 OWNER/UNSPECIFIED |
| `UpdateSessionGroup` | 基线 procedure `sessionGroup.updateSessionGroup` / `SessionGroupModel.update` | `SessionGroupStore.Update` | `{id, value{name?, sort?}}` → `{updated}`；只允许 name/sort；空 patch 仍刷新 `updated_at`；不可见/缺失 → `NotFound` |
| `UpdateSessionGroupOrder` | 基线 procedure `sessionGroup.updateSessionGroupOrder` / `SessionGroupModel.updateOrder` | `SessionGroupStore.UpdateOrder` | `{sort_map[{id, sort}]}` → `{}`；事务内逐条更新，越权/缺失 id 静默忽略 |
| `RemoveSessionGroup` | 基线 procedure `sessionGroup.removeSessionGroup` / `SessionGroupModel.delete` | `SessionGroupStore.Delete` | `{id}` → `{deleted}`；硬删，FK 将 sessions.group_id / agents.session_group_id / chat_groups.group_id 置 NULL；不可见/缺失 → `NotFound` |
| `DeleteAllSessionGroups` | `SessionGroupModel.deleteAll` | `SessionGroupStore.DeleteAll` | `{}` → `{deleted}`；保留软删行与其他 scope 行 |
| `PublishSessionGroupToWorkspace` | 基线 procedure `sessionGroup.publishSessionGroupToWorkspace` / `SessionGroupModel.publishToWorkspace` | `SessionGroupStore.PublishToWorkspace`（+ 0 更新时 `FindByID` 区分 NotFound） | `{id}` → `{updated}`；含 private agent/chat_group 子项 → `FailedPrecondition`；不可见/缺失 → `NotFound`；已 public/非 private → `updated=0` |

补充说明：

- `UpdateSession` 的 `value` 支持 `slug`、`title`、`description`、`avatar`、
  `background_color`、`type`、`group_id`、`client_id`、`pinned`、`updated_at`、`accessed_at`；
  可空字段通过 `Nullable*` 显式置 NULL；`updated_at`/`accessed_at` 使用 `Timestamp` 且需
  `CheckValid()`。
- `RemoveSessionGroup` 不暴露基线 zod 中未使用的 `removeChildren` 字段（`SessionGroupModel.delete`
  不读取它，删除由数据库 FK 清理）。
- `ListSessions` 不返回 total/has_more；需要时单独调用 `HasMoreThanNSessions`，与 store 能力一致。
- `SessionAgent.tags` / `opening_questions` 的 repeated 无法区分 SQL NULL 与空数组，响应中两者都
  表现为空列表；store 的 `nil`/空 slice 差异在 proto 层折叠。

### 8.3 Actor 来源、每请求 store 与错误码

- Handler 每个 RPC 先 `kernel.ActorContextFrom(ctx)`：
  - 无 actor、`anonymous`、无 `UserID`（含 `webhook`）、未知 principal → 返回
    `Unauthenticated "authentication required"`，不构造/调用 store；
  - 验证通过后从 actor 取 `UserID()` 与 `WorkspaceID()`，每请求构造
    `store.NewSessionStore(db, SessionStoreOptions{UserID, WorkspaceID})` /
    `store.NewSessionGroupStore(...)`；`WorkspaceID` 为空视为 personal scope，非空传指针；
  - 请求体、请求头（包括 `X-User-Id` / `X-Workspace-Id`）不参与身份或作用域。
- 本任务不额外查询 workspace membership/RBAC；作用域隔离由 store 的 `user_id`/`workspace_id`/
  `visibility` 谓词完成（与 store Pg 测试语义一致）。

| 条件 | ConnectRPC code | 消息/说明 |
| --- | --- | --- |
| 无 actor / anonymous | `Unauthenticated` | `"authentication required"` |
| nil request、缺必填 id/name、空 `value`、空 patch（store `ErrEmptyUpdate`）、空批删 id、负数分页/`n`、`type/visibility` 非法 | `InvalidArgument` | handler 校验或 `mapSessionStoreError` 的固定安全消息 |
| 记录缺失、跨用户、跨 workspace、软删、不可见、单删/批删/更新/删除/发布 0 命中且不存在 | `NotFound` | `"session not found"` / `"session group not found"` |
| session group publish 仍有 private agent/chat_group 子项 | `FailedPrecondition` | 基线拒绝消息（`ErrSessionGroupHasPrivateChildren`） |
| `context.Canceled` / `DeadlineExceeded` | `Canceled` / `DeadlineExceeded` | 固定安全消息 |
| nil DB（`ErrNilDB`）、SQL/驱动错误、未知错误 | `Internal` | 固定 `"internal error"`，不携带 cause/SQL/绑定值 |

### 8.4 Handler 用法

```go
mux := http.NewServeMux()
api.NewSessionHandler(db).Mount(mux) // 挂载 lobehub.v1.identity.IdentityService 的 18 个 RPC
// ResourcePermissionService 保持独立挂载，互不影响：
api.NewResourcePermissionHandler(app.NewResourcePermissionService(db)).Mount(mux)
```

与 ResourcePermission 相同，edge 层需在请求进入 mux 前完成认证并通过
`kernel.WithActorContext(r.Context(), outcome.Actor)` 注入已验证的 actor；公开/匿名请求不注入。

### 8.5 真实 PG 测试

- 测试复用 `main_test.go` 的临时 PG harness：每次测试运行创建唯一库
  `lobe_native_identity_api_<pid>_<token>_main`，通过 `migrate.Up` 应用全量 Goose 迁移，
  结束后 `DROP DATABASE ... WITH (FORCE)` 并检查同前缀残留；不会删除 `lobechat_test_hl`。
- `session_handler_pg_test.go` 覆盖：session CRUD（列表/分页/排序/详情/关系/JSON/配置/
  slug probe/inbox/`HasMoreThanN`/更新含清空 NULL/单删/批删/全部删/空 shell 保留
  topics+messages）、personal 跨用户隔离、孤儿 agent 清理与 `DeleteAll` scope。
- `session_handler_workspace_pg_test.go` 覆盖：workspace/personal 隔离、同 workspace 成员
  可见性与更新、跨 workspace `NotFound`、伪造请求头无效、workspace `DeleteAllSessions`。
- `session_group_handler_pg_test.go` 覆盖：group 列表排序、创建/查找/更新/清空 sort/排序/
  软删隐藏/删除/全部删、跨用户隔离；workspace public/private/legacy owner 可见性、publish
  单向与 private 子项拒绝、删除 FK `SET NULL` 清理、跨 workspace/personal 隔离。
- `session_handler_auth_test.go` 覆盖全部 18 RPC 的缺失/匿名 actor、nil DB 脱敏、参数校验。
- 运行（若遇 `SQLSTATE 53200` 保留串行 `-p 1`；本任务测试即用串行）：

```bash
go test -p 1 -count=1 ./internal/domain/identity/...
go vet ./internal/domain/identity/...
golangci-lint run ./internal/domain/identity/...
CGO_ENABLED=0 go build ./...
go build ./...
make gen && make gen-check
```

### 8.6 缺口与已知限制

- **基线适配器差异**：冻结基线 `session.ts` 只剩 `createSession`（转 `AgentService` 并
  `createAgentDirectChannel`）与 `updateSession`（resolve agent + `touchUpdatedAt`）；
  `sessionGroup.ts` 的 6 个 procedure 已全部映射。本任务按 store 支撑的模型能力提供完整
  Session 生命周期 RPC（列表/删除/批删/全部删/删除空 shell/inbox/hasMoreThanN 来自
  `SessionModel` 与 `SessionStore`），不实现 `createAgentDirectChannel` 等 AgentService
  副作用、`withScopedPermission` RBAC 检查或 REST/OpenAPI 层逻辑；后续接入 Agent/权限中间件时
  需在 handler 或 edge 层补齐（当前仅 actor 作用域与 store 语义）。
- **未实现**：topic/message/agent 独立存储与 RPC、OIDC/Passkey/用户资料 API；
  `ResourcePermissionService` 未改动；`IdentityService` 其他 identity service 仍占位。
- **JSON 空值表达**：`plugins`/`few_shots`/`editor_data` 使用 `google.protobuf.Value`，SQL NULL
  映射为未设置；若 DB 存 JSON `null`，经 store `decodeJSONValue` 也折叠为 nil（与「未设置」不可区分）。
  对象字段 `chat_config`/`params`/`tts`/`agency_config`/`metadata`/`profile` 使用 `Struct`，
  SQL NULL 与 JSON null 同样折叠为未设置。`tags`/`opening_questions` 的 NULL 与空数组折叠为空列表。
- **Agent visibility**：`ResourceVisibility` 仅 `private`/`public`；`agents` schema 也只允许这两值，
  若历史非法值出现映射失败返回固定 `Internal`。
- **SessionGroup OWNER**：`SESSION_GROUP_VISIBILITY_OWNER` 仅用于兼容读取历史
  `visibility='owner'` 行；create/update 不提供该值（update 本就不允许改 visibility）。
- **DB 约束错误**：例如创建/更新 session 时 `group_id` 指向不存在/跨 scope group、重复 slug 或
  `client_id` 唯一冲突，store 返回原始 PG 错误，handler 统一映射为固定 `Internal`（不泄漏 SQL）；
  尚未细分为 `InvalidArgument`/`NotFound`/`AlreadyExists`。
- **列表分页响应**：只返回当前页 `items`，不返回 total/has_more；无 cursor 分页。分页参数语义
  继承 store（`page_size=0` 默认 9999，`offset=current*pageSize`）。
- **批量删除/排序的越权行为**：`BatchDeleteSessions` 与 `UpdateSessionGroupOrder` 对越权/缺失
  id 按基线/store 静默跳过（批删若全不可见才由 handler 转 `NotFound`）；`UpdateSessionGroupOrder`
  不逐条校验可见性。
- **CreateInbox**：基线已存在时返回 `undefined`，本 RPC 与 store 一致返回已有行；`inbox` 的
  Query 排除与 `HasMoreThanN` 计入语义见 store README。
- **store 语义未改**：未新增 store 方法、未修改 store 查询/slug 生成/孤儿清理/时间戳语义；
  slug 随机形状差异与软删/孤儿规则详见 `../store/README.md` §6.3。

## 9. ApiKeyService ConnectRPC（L3 identity API Key）

新增独立 proto `proto/lobehub/v1/identity/api_key.proto`（不修改既有 `identity.proto` / `resource_permission.proto`）与 handler：

| 文件 | 职责 |
| --- | --- |
| `api_key_handler.go` | `ApiKeyHandler`：实现生成的 `ApiKeyServiceHandler` 全部 9 个 RPC、`NewApiKeyHandler(db)` / `NewApiKeyHandlerWithService(svc)`、`Handler`/`Mount`、`resolveActor` |
| `api_key_mapping.go` | `kernel.ActorContext` → `app.APIKeyActor`、`store.APIKeyRecord`/`DeletedAPIKey` → proto、Timestamp/optional/scope 三态 patch 映射 |
| `api_key_handler_auth_test.go` | 离线：缺失/匿名 actor 全部 9 RPC → Unauthenticated；请求校验 → InvalidArgument；nil DB → 固定 Internal；受限 API key actor / 显式 scope 越权 → PermissionDenied |
| `api_key_handler_pg_test.go` | 真实 PG：9 RPC 生命周期、workspace/admin 隔离、agent inbox key、真实 `authn.APIKeyVerifier` + `edge/authn/store` 端到端验证 |

### 9.1 Proto 与 RPC ↔ app/store 映射

`lobehub.v1.identity.ApiKeyService` 9 个 RPC 与基线 `apps/server/src/routers/lambda/apiKey.ts` 对应：

| Proto RPC | 请求 | app 调用 / store | 响应 | 基线 procedure / model |
| --- | --- | --- | --- | --- |
| `CreateApiKey` | `{name, expires_at?, scopes[]}`；空 `scopes` = full access (SQL NULL) | `CreateAPIKey` → `APIKeyStore.Create` | `{api_key, key}`；`key` 为一次性明文 | `createApiKey` / `ApiKeyModel.createWithPlaintext` |
| `CreateAgentInboxKey` | `{agent_id, expires_in_days?}` | `CreateAgentInboxKey` → `FindAgentForInboxKey` + `Create` | `{id, name, key, expires_at}` | `createAgentInboxKey` / `createAgentInboxKey` |
| `GetApiKeys` | `{}` | `ListAPIKeys` → `List` | `{items: ApiKey[]}`（无明文/密文/哈希） | `getApiKeys` / `ApiKeyModel.query` |
| `GetApiKey` | `{key}`（明文） | `GetAPIKeyByKey` → `FindByKey` | `{api_key}` 元数据；缺失/不可见/格式非法 → NotFound | `getApiKey` / `ApiKeyModel.findByKey` |
| `GetApiKeyById` | `{id}` | `GetAPIKeyByID` → `FindByID` | `{api_key}` 元数据；缺失/不可见 → NotFound | `getApiKeyById` / `ApiKeyModel.findById` |
| `UpdateApiKey` | `{id, value{name?, enabled?, expires_at?, scopes?}}` | `UpdateAPIKey` → `FindByID` + creator 校验 + `Update` | `{api_key}` 更新后元数据 | `updateApiKey` / `ApiKeyModel.update` |
| `DeleteApiKey` | `{id}` | `DeleteAPIKey` → `Delete` | `{deleted}`；不存在/不可见 → `false` | `deleteApiKey` / `ApiKeyModel.delete` |
| `DeleteAllApiKeys` | `{}` | `DeleteAllAPIKeys` → `DeleteAll`（mine） | `{items: DeletedApiKey[]}` = `{id,name,scopes,full_access}` | `deleteAllApiKeys` / `ApiKeyModel.deleteAll` |
| `ValidateApiKey` | `{key}`（明文） | `ValidateAPIKey` → `ValidateKey` | `{valid}`（可见、enabled、未过期；格式非法/未知 → false） | `validateApiKey` / `ApiKeyModel.validateKey` |

消息映射要点：

- `ApiKey` 字段：`id/name/user_id/workspace_id?/enabled/scopes/full_access/expires_at/last_used_at/accessed_at/created_at/updated_at/creator?/is_mine`。`key` 与 `key_hash` 不属于任何响应消息类型。
- `scopes` 是 repeated，无法表达 SQL NULL 与 `[]` 的差异：`full_access` 显式给出语义（NULL 或含 `*` 为 true）；受限空列表表现为空 repeated + `full_access=false`。
- `workspace_id` / `creator` 使用 proto3 `optional` 保留 SQL NULL 与值的区别；`expires_at` / `last_used_at` 未设置即 SQL NULL；`accessed_at/created_at/updated_at` 为 `google.protobuf.Timestamp` 且校验 `CheckValid`。
- `CreateApiKey` 空 `scopes` = 基线 `null/undefined` → SQL NULL full access；非空必须全部在 `API_KEY_SCOPES` 目录内，含 `*` 时归一化为 `['*', ...explicit scopes]`。
- `UpdateApiKeyValue` 用 presence 表达 patch：`optional string name`、`optional bool enabled`、`ApiKeyTimestampPatch{optional Timestamp value}`（消息存在且 value 缺失 = 清 NULL）、`ApiKeyScopesPatch{repeated string values}`（消息存在且 values 空 = 清 NULL full access）；全部缺失 → InvalidArgument。
- `CreateAgentInboxKey` 不经过 `API_KEY_SCOPES` 目录校验（`agent-inbox:<agentId>` 按基线为特殊 scope，`isValidApiKeyScope` 本身拒绝它）。

### 9.2 Actor、scope 与错误约定

- Handler 每个 RPC 先 `resolveActor(ctx)`：无 actor / anonymous / 无 UserID / 非法 principal → `Unauthenticated "authentication required"`（不调用 service）。actor 仅从 `kernel.ActorContextFrom(ctx)` 获取，请求体/请求头中的 `user_id`/`workspace_id`/`X-User-Id`/`X-Workspace-Id` 不参与身份与作用域。
- `app.APIKeyService` 进一步校验：受限 API key actor 调用整个 `ApiKeyService` 被拒绝（`PermissionDenied "API keys cannot manage API keys"`）；full access API key actor 可通过，但创建/更新时不能授予自己未持有的 explicit scope（`device:operate`）→ `PermissionDenied`。session/OIDC/internal actor 不受 explicit scope 限制。
- workspace owner/admin（活跃成员且 role owner/admin）通过 `store.HasWorkspaceAdminAccess` 获得同 workspace 全部 key 的可见/删除权；普通成员仅本人；编辑始终仅 key 创建者（workspace admin 编辑他人 key → `PermissionDenied "Only the API Key creator can edit this key"`）。
- personal（actor WorkspaceID 为空）只操作 `workspace_id IS NULL` 的本人 key；workspace 只操作该 workspace；二者与跨 workspace 严格隔离，越权读/改按 `NotFound "API key not found"` 防探测。
- 错误映射（`mapAppError` + `mapSessionStoreError` 共用基础映射，新增 `ErrorKindFailedPrecondition → CodeFailedPrecondition`）：

| 条件 | Connect code | 消息 |
| --- | --- | --- |
| 无 actor / anonymous / app UNAUTHENTICATED | `Unauthenticated` | `"authentication required"` |
| 缺 name/key/id/value、空 update value、非法 Timestamp、未知 scope、空 scope 字符串、名称空白/超长、空 id 等 | `InvalidArgument` | 具体安全校验消息（如 `"name is required"`、`"Unknown API key scope: ..."`） |
| key/id 缺失、不在 actor 作用域、跨用户/跨 workspace/personal 越界 | `NotFound` | `"API key not found"`（inbox agent 为 `"Agent not found"`） |
| 受限 API key actor、explicit scope 越权、非创建者编辑 | `PermissionDenied` | `"API keys cannot manage API keys"` / `"An API key cannot grant a scope it does not hold: ..."` / `"Only the API Key creator can edit this key"` |
| 非 hosted External Agent 的 inbox key | `FailedPrecondition` | `"Only a hosted External Agent has an inbox"` |
| context canceled / deadline exceeded | `Canceled` / `DeadlineExceeded` | `"request canceled"` / `"request deadline exceeded"`（`mapAppError` 先判 cause 链） |
| nil DB、store/SQL 故障、加解密/配置错误、未知错误 | `Internal` | 固定 `"internal error"`（不携带 SQL、cause、key、hash 或 secret） |

### 9.3 edge/authn 接线与当前挂载状态

> 当前状态（基线 8b89827）：identity 域 11/11 个 ConnectRPC 服务均已由 `internal/edge/assembly/runtime.go` 挂载，包含 `ApiKeyService`、`AuthService`、通知/OIDC/Favorite/Transfer 等；以下保留交付当时的接口说明，并按当前装配更新过期「未挂载」表述。

- **已具备并可测试的接口**：`internal/edge/authn` 现有 `APIKeyVerifier`（`Store`/`LastUsed`/`Workspace`/`Prefix`/`Clock` 可注入端口）、`TransportTRPC`（`X-API-Key`）与 `TransportOpenAPI`（`Authorization: Bearer`）、`Authenticator` 统一流水线、`edge/server` 的 authn 中间件（默认 `TransportTRPC`，将 `AuthOutcome.Actor` 通过 `kernel.WithActorContext` 注入）。
- **scope 守卫**：`authn.RequireAPIKeyScopes(scopes, required...)`、`(*APIKeyResult).RequireScopes(required...)`、`(*AuthOutcome).RequireAPIKeyScopes(required...)`（`apikey.go` + `apikey_scope_test.go`）供 edge 中间件在 `Verify`/`Authenticate` 成功后做多 scope 判定；`full access` 不隐含 explicit scope（`device:operate`），`x:write` 隐含 `x:read`。`internal/edge/middleware/scope.go` 已按路径/服务执行 API key scope 规则，并由 `internal/edge/assembly` 真实流量矩阵测试覆盖。
- **真实 PG 端到端**：`api_key_handler_pg_test.go` 的 `TestAPIKeyPGEdgeVerifierIntegration` 通过真实 `ApiKeyService` 创建/禁用/过期/撤销/workspace key，再用真实 `edge/authn/store.NewAPIKeyStore` + `NewWorkspaceAccess` + `authn.APIKeyVerifier` 经同一 `api_keys` 表验证：认证成功、last_used 回调、disabled/expired/revoked/unknown/malformed 拒绝、scope 允许/拒绝与显式 scope 拒绝、workspace header 绑定、活跃成员校验、OpenAPI bearer、route-handler 拒绝；`edge/authn/store` 既有 PG 测试继续覆盖 store 层同一矩阵。
- **当前挂载状态**：
  1. `ApiKeyService` handler 已由 `internal/edge/assembly/runtime.go` 挂载（`NewApiKeyHandlerWithService`，显式注入 hash secrets / gatekeeper / clock）；`edge/server` 仍要求显式注入服务工厂，`cmd/lobe-core` 经 `assembly.New` 完成装配。
  2. `cmd/lobe-core` / `internal/edge/app` 已通过 `internal/edge/assembly` 接入生产 `ApiKeyHandler` 与 `db` 连接；`edge/server` 默认只保留必需的 `ResourcePermissionService` 与 `LLMGenerationTracingService`。
  3. OpenAPI `/api/v1` 边缘 HTTP 路由仍属 Layer 5 未交付；API key scope 的逐路径规则已由 `internal/edge/middleware/scope.go` 在 ConnectRPC 边缘执行。
  4. workspace 管理限制（`settings.apiKey.memberCreation=admins_only`）、审计日志、`workspace` 级 API key 权益开关（当前基线与 edge 端口均为常量 true）尚未实现；限流/tracing/scope 中间件已由 edge 装配提供，API key 管理审计尚未接入。

### 9.4 真实 PG 测试

复用 `main_test.go` 临时库（`lobe_native_identity_api_<pid>_<token>_main`，`migrate.Up`，结束 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`）：

- `api_key_handler_auth_test.go`（离线，不依赖 DB）：9 RPC 的缺失/匿名 actor → Unauthenticated；12 类参数/时间戳/空 patch 校验 → InvalidArgument；nil DB 全部 → 固定 `Internal "internal error"`；受限 API key actor 与 full access API key 显式 scope 越权 → PermissionDenied。
- `api_key_handler_pg_test.go`（真实 PG17，不 skip）：
  - `TestAPIKeyPGPersonalLifecycleAndIsolation`：创建（full/受限/归一化 scopes/一次性明文、DB 密文与 HMAC、creator、时间戳）、列表排序与 protojson 不泄漏明文/密文/哈希、GetApiKey/ById、NotFound、Validate active/expired、Update（改名/禁用/清过期/换 scope/清 scope/patch 空/缺失）、跨用户读改删与校验隔离、Delete/DeleteAll 仅删本人、full access API key actor 管理与 explicit scope 越权拒绝。
  - `TestAPIKeyPGWorkspaceAdminAndInboxKey`：workspace 成员仅本人、admin 见全部、creator-only 编辑拒绝、personal/workspace/跨 workspace 隔离、admin DeleteAll mine-only、agent inbox key（个人/workspace 作用域、name、scope、默认 30 天、1/365 clamp、非 inbox FailedPrecondition、跨用户/跨 workspace NotFound）。
  - `TestAPIKeyPGEdgeVerifierIntegration`：`ApiKeyService` 签发/禁用/过期/撤销/workspace key → 真实 `authn.APIKeyVerifier` + `authn/store` 全链路成功/失败/过期/禁用/撤销/scope 拒绝/workspace header 与成员校验/OpenAPI/route-handler 拒绝。

运行：

```bash
go test -p 1 -count=1 ./internal/domain/identity/... ./internal/edge/authn/...
go vet ./internal/domain/identity/... ./internal/edge/authn/...
golangci-lint run ./internal/domain/identity/... ./internal/edge/authn/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

## 10. AuthService ConnectRPC（L3 identity Auth B，LOBE-739）

新增独立 `proto/lobehub/v1/identity/auth.proto`（不改 `identity.proto`/`api_key.proto`/`resource_permission.proto`）；包名 `lobehub.v1.identity`，服务 `AuthService`，共 31 个 unary RPC，覆盖：

- Profile（5）：`GetUserProfile` / `EnsureUserProfile` / `CreateUserProfile` / `UpdateUserProfile` / `DeleteUserProfile`
- Accounts（5）：`ListUserAccounts` / `GetUserAccount` / `CreateUserAccount` / `UpdateUserAccount` / `DeleteUserAccount`
- Auth sessions（7）：`ListAuthSessions` / `GetAuthSession` / `CreateAuthSession` / `UpdateAuthSession` / `RevokeAuthSession` / `RevokeAllAuthSessions` / `PurgeExpiredAuthSessions`
- Verifications（6）：`ListUserVerifications` / `GetUserVerification` / `CreateUserVerification` / `UpdateUserVerification` / `DeleteUserVerification` / `ConsumeUserVerification`
- Passkeys（5）：`ListPasskeys` / `GetPasskey` / `CreatePasskey` / `UpdatePasskey` / `DeletePasskey`
- 2FA（3）：`GetTwoFactor` / `SetTwoFactor` / `DeleteTwoFactor`

### 10.1 消息与安全约定

- `UserAuthProfile` 完整映射 `public.users` 读取字段（含 JSONB `preference/onboarding/agent_onboarding`、`interests` 数组、全部 nullable 时间/布尔/文本）；`UpdateUserProfileValue` 只允许用户可编辑字段，使用 `AuthStringPatch/AuthBoolPatch/AuthInt32Patch/AuthTimestampPatch/AuthJsonPatch/AuthStringListPatch` 三态 patch（消息缺失=不改，消息存在无值=清 NULL，有值=写入）。
- `UserAccount`/`AuthSession`/`UserVerification`/`TwoFactor` 不包含 token/credential hash/verification value/2FA secret/backup codes；只暴露 `has_*` 或 `expired/configured/enabled`。`Passkey` 映射基线表字段（`credential_id/public_key/counter/device_type/backed_up/transports/aaguid/name/created_at`），不发明 WebAuthn challenge/RP 字段。
- 所有请求不携带调用者 user id/workspace id；handler 仅从 `kernel.ActorContextFrom(ctx)` 取 actor。六张表无 workspace 列，actor 的 workspace 选择不参与查询。
- 列表协议 `limit/offset`：limit=0 用 50，上限 200；负数/超限由 handler 返回 InvalidArgument。

### 10.2 错误映射补充

`mapAppError` 新增 `ErrorKindAlreadyExists → CodeAlreadyExists`；其余映射保持既有行为：

| 条件 | Connect code |
| --- | --- |
| 无 actor / anonymous | `Unauthenticated "authentication required"` |
| 缺必填字段、空 patch、非法 Timestamp、负分页、非法 username/fullName/interests | `InvalidArgument` |
| 缺失/跨用户/不在 scope 的 profile/account/session/verification/passkey | `NotFound` |
| 唯一字段冲突（email/username/phone/account id/session token/credential id/2FA/...） | `AlreadyExists` |
| verification 不属于 actor（创建/修改） | `PermissionDenied` |
| account/passkey/2FA 操作缺 users 行（FK） | `FailedPrecondition` |
| nil DB/store/SQL 故障/未知错误 | `Internal "internal error"`（不携带 SQL/cause/secret） |

### 10.3 真实 PG 测试与缺口

- `auth_handler_auth_test.go`（离线）：31 RPC 缺失/匿名 actor → Unauthenticated；nil DB 全部 → 固定 Internal；30 类缺参/空 patch/非法时间戳/分页边界 → InvalidArgument。
- `auth_handler_pg_test.go`（真实 PG17）：资料确保/创建/三态更新/清空/唯一冲突/删除、账号限制与敏感响应检查（protojson 不含 token/hash）、会话分页/过期/更新/清理/隔离、验证 owner 过滤/consume/过期/跨用户拒绝、passkey CRUD/全局唯一、2FA 开关同步与响应脱敏。
- 装配：handler 已由 `internal/edge/assembly/runtime.go` 挂载到 edge ConnectRPC mux。缺口：未实现登录/注册/OAuth 回调、WebAuthn 验签、通知、头像上传；验证归属为启发式（`public.verifications` 无 user_id），`DeleteUserProfile` 按该启发式清理；`accounts` 无 `(provider_id, account_id)` 唯一约束；`two_factor` 无 `verified` 列；profile 管理仅 self scope，无 admin 跨用户管理 RPC。

## 11. OIDC / handoff / notification / push token ConnectRPC（L3 identity C，LOBE-749）

新增独立 proto 与 handler：

- `proto/lobehub/v1/identity/oidc.proto`：`OauthAppService`（7 RPC）、`OauthHandoffService`（4 RPC）；生成 Go/TS/Rust 与 connect 文件。
- `proto/lobehub/v1/identity/notification.proto`：`NotificationService`（16 RPC：列表/计数/已读/归档/创建/删除/delivery 创建/状态更新/列表）。
- `proto/lobehub/v1/identity/push_token.proto`：`PushTokenService`（2 RPC：Register/Unregister）。
- `api/oauth_app_handler.go`、`oauth_handoff_handler.go`、`notification_handler.go`、`push_token_handler.go`：每个均提供 `New*HandlerWithService` 与 `Handler/Mount`，默认从 `kernel.ActorContext` 取 actor（handoff 为公开服务）；不依赖请求中的 caller id/workspace id。
- `api/data_mapping.go`：proto ↔ store/app 记录映射、可选字段三态 patch、时间戳校验与 `OauthAppType` 枚举映射；读取路径不包含 secret/token 列。

### 11.1 错误映射与安全

- 复用 `mapAppError`/`newConnectError`：匿名/缺失 actor → `Unauthenticated`；非法输入/空 patch/非法 cursor/limit/时间戳 → `InvalidArgument`；跨用户/跨 workspace/缺失 → `NotFound`；workspace 非成员/普通成员写 OIDC/非创建者操作 machine client → `PermissionDenied`；唯一冲突 → `AlreadyExists`；store/SQL/加密故障 → 固定 `Internal "internal error"`（不包含 SQL、cause、client_secret、expo_token、payload）。
- `OauthApp` 读响应只含 `has_secret`；plaintext secret 只在 `CreateOauthApp` 与 `RotateOauthAppSecret` 返回一次。`OauthHandoff` 的 `Create` 响应不回显 payload，`FetchAndConsume` 才返回一次。`Notification` 与 `PushToken` 响应不包含凭据。
- 公开 `OauthHandoff` 服务有意不要求 actor；其余 3 个服务要求非匿名有效 principal。

### 11.2 真实 PG 测试与缺口

真实 PG17 测试复用 `main_test.go` 临时库 `lobe_native_identity_api_*`，结束 `DROP DATABASE ... WITH (FORCE)` 并核对残留，不触碰 `lobechat_test_hl`：

- `oauth_app_handler_pg_test.go`：web/device 创建与默认值、secret 只返回一次且 DB 加密、List/Get 不泄漏、issue_secret=false + rotate、三态更新/校验、启用禁用、删除级联（consents + authorization codes + grants/tokens/device codes）、跨用户/跨 workspace 隔离、workspace 成员读/admin 写/非成员拒绝、machine client creator guard、未认证拒绝。
- `oauth_handoff_handler_pg_test.go`：公开创建幂等/冲突/不回显 payload、exists、错误 client 不消费、fetch 一次性消费、5 分钟边界与 cleanup。
- `notification_handler_pg_test.go`：创建/去重、列表分页/过滤/cursor、计数、已读/归档/删除、delivery 创建/状态三态更新/列表、跨用户隔离、workspace 作用域与成员守卫。
- `push_token_handler_pg_test.go`：注册/upsert/响应脱敏、Lobot 校验、无效输入、唯一索引作用域、注销匹配/幂等、跨用户隔离、未认证拒绝。

装配：4 个 handler 已由 `internal/edge/assembly/runtime.go` 挂载。缺口：`withScopedPermission`/API key scope 守卫、OIDC 授权/回调/token 交换、通知/推送发送、notification 实时流均不在本切片。

## 12. OAuth/OIDC 授权服务 ConnectRPC（L3 identity 域 D，LOBE-778）

新增独立 `proto/lobehub/v1/identity/oauth_server.proto`（不改 `oidc.proto`/`oauth_handoff` RPC 语义），生成 Go/TS/Rust + Connect 文件；`api/oauth_server_handler.go`、`oauth_server_flow_handler.go`、`oauth_server_mapping.go` 实现 `OauthServerService` 32 个 unary RPC：

- 授权码：`CreateAuthorizationCode` / `ConsumeAuthorizationCode`（明文 `code` 仅 Create 返回一次；Consume 响应无明文；过期/重放/错误 client/user 映射）。
- 访问/刷新令牌：`IssueAccessToken` / `ValidateAccessToken` / `RevokeAccessToken`；`IssueRefreshToken` / `ValidateRefreshToken` / `RotateRefreshToken` / `RevokeRefreshToken`（令牌明文仅 Issue/Rotate 返回一次；`Validate*` 返回 `active` + 元数据记录，无明文；`Revoke*` 越权/缺失返回 `revoked=false`）。
- 授权/同意：`UpsertGrant` / `GetGrant` / `ListGrants` / `RevokeGrant`；`GrantConsent` / `GetConsent` / `ListConsents` / `RevokeConsent`。
- 交互/会话：`CreateInteraction` / `GetInteraction` / `UpdateInteraction` / `DeleteInteraction`；`CreateOauthSession` / `GetOauthSession` / `UpdateOauthSession` / `ListOauthSessions` / `DeleteOauthSession`（`interaction_id`/`session_id` 明文仅在 Create 返回一次）。
- 设备码：`CreateDeviceCode`（一次返回 `device_code` + `user_code` + record）/ `PollDeviceCode`（派生 `OauthDeviceCodeStatus`）/ `ApproveDeviceCode` / `DenyDeviceCode` / `ConsumeDeviceCode`。
- 过期清理：`CleanupExpiredOAuthArtifacts`（按 actor user/workspace client scope 清理过期 authorization codes/access tokens/refresh tokens/grants/consents/sessions/device codes，并清理已过期且无 owner 列的 interactions；返回各表计数与总数）。

### 12.1 映射与边界

- records 直接映射八张表列（`id` 为存储哈希、`grant_id`/`consumed_at`/`user_id`/`expires_at` 按 nullable 映射 `optional`；`OauthDeviceCode` 不暴露 `user_code` 明文或哈希）。
- handler 每个 RPC 先 `resolveDataActor(ctx)`（无 actor/匿名 → `Unauthenticated "authentication required"`），请求体无 caller user/workspace；时间戳缺失/非法 → `InvalidArgument`；`mapAppError` 映射 InvalidArgument/NotFound/PermissionDenied/FailedPrecondition/AlreadyExists/Unauthenticated/Internal；Internal 固定 `"internal error"`，不泄漏 SQL/hash/secret/token。
- 装配：handler 提供 `Handler`/`Mount`/`NewOauthServerHandler(WithService)`，已由 `internal/edge/assembly/runtime.go` 挂载。缺口：未实现授权/令牌/设备 HTTP 路由、审计日志、限流/tracing、API key scope 守卫；`oidc_interactions` 无 user/workspace 列，过期清理只删过期行。

### 12.2 真实 PG 与离线测试

- `oauth_server_handler_pg_test.go`：授权码/access/refresh 全生命周期（明文仅一次、protojson 不含明文、hash 落库、过期边界、错误 client/user NotFound、重放 FailedPrecondition、grace/reuse family 撤销、revoke）。
- `oauth_server_grants_pg_test.go`：grants upsert/冲突/列表过滤/撤销级联、consents upsert/归一化/隔离、first-party 跨用户独立行、workspace 客户端成员/跨 workspace 隔离、非成员 PermissionDenied、disabled client FailedPrecondition。
- `oauth_server_flow_pg_test.go`：interaction/session 哈希 capability、过期/删除、跨用户会话隔离、protojson 无明文 id；device code create/poll/approve/deny/consume/expired/reuse 撤销与跨 client/user/workspace 隔离。
- `oauth_server_handler_auth_test.go`（离线）：32 RPC 无 actor 全部 `Unauthenticated "authentication required"`；缺参/非法输入 `InvalidArgument`；nil DB/nil service 固定 `Internal "internal error"`。
- `oauth_server_cleanup_pg_test.go`（真实 PG17）：过期 artifact 清理计数、未过期行保留、跨用户隔离；`oauth_server_store_test.go`/`oauth_server_handler_pg_test.go` 覆盖其余生命周期。
- `oauth_server_test_support_test.go`：测试服务/客户端与 PG fixture helpers。

真实 PG17 临时库前缀 `lobe_native_identity_api_*`，结束 DROP + 残留检查，不触碰 `lobechat_test_hl`。

## 13. Favorite + ResourceTransferRequest ConnectRPC（L3 identity 域 E，LOBE-785）

新增独立 `proto/lobehub/v1/identity/identity_resources.proto`（不改既有 Auth/ApiKey/OIDC/notification/permission proto 与服务），定义：

- `FavoriteService`（8 unary RPC）：`AddFavorite` / `RemoveFavorite` / `RemoveFavoriteByTarget` / `ListFavorites` / `CheckFavorite` / `CountFavorites` / `ReorderFavorites` / `UpdateFavorite`。
- `ResourceTransferRequestService`（6 unary RPC）：`CreateTransferRequest` / `GetTransferRequest` / `ListTransferRequests` / `ApproveTransferRequest` / `RejectTransferRequest` / `CancelTransferRequest`。

生成物（`make gen`）：`gen/go/lobehub/v1/identity/{identity_resources.pb.go,identity_resources_grpc.pb.go,identityv1connect/identity_resources.connect.go}`、`gen/ts/lobehub/v1/identity/{identity_resources_pb.ts,identity_resources_connect.ts}`、`gen/rust/lobehub/v1/identity/lobehub.v1.identity{.rs,.tonic.rs}`。

### 13.1 文件与映射

| 文件 | 职责 |
| --- | --- |
| `favorite_handler.go` | `FavoriteHandler`：`NewFavoriteHandler(db, opts...)` / `NewFavoriteHandlerWithService(svc)`、`Handler`/`Mount`、8 RPC 协议校验与调用 |
| `transfer_request_handler.go` | `TransferRequestHandler`：`NewTransferRequestHandler(WithService)`、`Handler`/`Mount`、6 RPC 协议校验与调用 |
| `identity_resources_mapping.go` | `FavoriteActor`/`TransferActor` 从 kernel actor 映射；`FavoriteType`、`TransferResourceType`、`TransferRequestStatus` 枚举双向映射；store record → proto（Timestamp/optional/Struct） |

枚举与字段对齐基线：

- `FavoriteType` 对应 `FAVORITE_TYPES` 10 种（`AGENT`→`agent` 等）；`Favorite` 映射 `user_favorites` 全列（`workspace_id`/`icon` 用 proto3 `optional` 保留 SQL NULL，`sort_order` 为 int32，时间戳为 `Timestamp`）。
- `TransferResourceType` 对应 `TRANSFER_RESOURCE_TYPES` 5 种（`AGENT`→`agent`、`AGENT_GROUP`→`agentGroup`、`KNOWLEDGE_BASE`→`knowledgeBase` 等）；`TransferRequestStatus` 对应 pending/accepted/declined/cancelled/expired；`ResourceTransferRequest` 映射 `resource_transfer_requests` 全列（`initiator_id`/`recipient_id`/`previous_owner_id`/`resolved_at`/`options` 用 optional/Struct 表达 null）。
- 列表响应 `items` + `total_count`；Favorite list `limit` 默认 1000（1..1000）、offset ≥0；Transfer list `limit` 默认 50（1..100），支持 status/resource_type 过滤。

### 13.2 Actor、错误码与安全边界

- 全部 14 RPC 先 `resolveDataActor(ctx)`：无 `kernel.ActorContext` / 匿名 / 空 user / 非法 principal → `Unauthenticated "authentication required"`；请求体与 `X-User-Id`/`X-Workspace-Id` 等头不参与身份或作用域。
- 映射复用 `mapAppError`：`BAD_REQUEST → InvalidArgument`（Favorite 上限为 `"A sidebar holds at most 1000 favorites"`；Transfer personal/类型不支持/recipient 校验等），`NOT_FOUND → NotFound`（Favorite 删除/检查为空按幂等 false；Transfer 非 party/跨 workspace/私有或删除资源/缺失请求统一安全 NotFound），`FORBIDDEN → PermissionDenied`，`ALREADY_EXISTS → AlreadyExists`（重复 pending 请求），`FAILED_PRECONDITION → FailedPrecondition`（过期/已解决/资源变化），`UNAUTHENTICATED → Unauthenticated`，nil service / nil DB / store/SQL 未知故障 → 固定 `Internal "internal error"`（不包含 SQL、cause 或资源元数据）。
- 奖励/响应不含调用者越权数据：Favorite 永远按 caller user + workspace 过滤；Transfer Get/List 仅返回 party 请求行，不附加资源标题等摘要；私有/软删/跨 workspace 资源创建请求按 NotFound 隐藏；审批仅 recipient 且事务内复核成员状态与资源归属。

### 13.3 真实 PG 与离线测试

- `favorite_handler_pg_test.go`（真实 PG17）：Add 截断 title/刷新幂等保留 id/sort_order/created_at、第二项 sort_order=-1、List 排序/过滤/分页/total、Check 存在/缺失、Count 全量/过滤、跨用户隔离、workspace 与 personal sidebar 隔离、Remove/RemoveByTarget 幂等与越权、workspace 存活；非成员 PermissionDenied、11 类参数校验 InvalidArgument、1000 上限刷新仍成功与基线错误消息。
- `transfer_request_handler_pg_test.go`（真实 PG17）：personal/非成员拒绝；owner/member creator/group 创建成功与默认 TTL/options/previous_owner；重复 pending AlreadyExists；member 转移他人资源 PermissionDenied；private/deleted/跨 workspace/缺失 NotFound（含 primary owner 不可见他人 private）；recipient 为 initiator/inactive/viewer 校验；List/Get party 隔离、过滤/分页/total；Reject/Cancel/Approve 状态迁移、越权 NotFound、终态 FailedPrecondition；Approve 后资源 owner 迁移到 recipient、linked notification settle、recipient 获得 transfer 权限而旧 owner 失去；过期 lazy stamp、过期后替换、资源 owner 变化失效取消（stale）、recipient 降级 viewer/移除拒绝。
- `favorite_update_reorder_pg_test.go`、`transfer_request_lifecycle_pg_test.go`（真实 PG17）：Favorite Reorder/Update（icon 三态、跨用户 NotFound、校验）；Transfer 强行触发失败的事务回滚（owner/请求状态/notification 均不变）与 agentGroup 整体迁移（group、rosters、owned agents 迁移，referenced agent 留原 owner）。
- `identity_resources_handler_auth_test.go`（离线）：14 RPC 无 actor / 匿名 → Unauthenticated；nil service / nil DB → 固定 Internal。
- `identity_resources_test_support_test.go`：`startFavoriteClient` / `startTransferRequestClient`。

真实 PG 复用 `main_test.go` 临时库前缀 `lobe_native_identity_api_*`，结束 `DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`；运行 `go test -p 1 -count=1 ./internal/domain/identity/...`。

### 13.4 缺口与边界

- 两个 handler 已由 `internal/edge/assembly/runtime.go` 挂载；未修改既有 Auth/ApiKey/OIDC RPC。
- `ApproveTransferRequest` 在单事务内完成状态迁移、成员/资源/代转权限复核、资源 owner 迁移（agent/agentGroup）与 linked notification settle；失败/资源变化/guards（share、pending job、owned group、hidden member）按基线回滚或取消。深度历史 backfill（agent_history_jobs 异步迁移）、跨域文档/连接器/expertise/VFS 全量重挂仍属 agent 域异步任务，不执行真实通知发送。后台过期清理 worker、审计集成/audit log、限流/tracing、API key scope 守卫未实现。
- 成员转移仅支持 agent / agentGroup（与基线一致），document/file/knowledgeBase 枚举保留但创建返回 InvalidArgument；Get 不提供调用方查询任意 request 的管理员视图；Favorite 已补 Reorder/Update，list 暂不附加 task status join。


## 14. LOBE-825 Identity 生命周期收尾（转移/收藏/删除/OIDC 清理）

- **Transfer**：`store.TransferRequestStore.Approve` 改为单事务执行：锁请求行 → 复核 recipient 活跃成员/非 viewer → 在同一事务内锁资源行（agents/chat_groups）并复核 owner/workspace/软删，代转请求通过 `store.LoadPermissionContextTx` 在事务内重跑 initiator transfer 权限；执行 agent/chat_group owner 迁移（chat_groups_agents 同步，owned member agents、cron jobs/bot providers 禁用并重归属、labels/account bindings/knowledge mounts/file mounts/document bindings/agent spaces 尽力迁移；private agent 解除他人 group/project/task 关联）→ 请求置 accepted/expired/cancelled → 按 `notifications.metadata.transfer.requestId` settle 未读通知。共享链接、owned group、pending transfer/copy job、隐藏 member 等 guard 失败整体回滚；stale 资源/代转权限失效会条件取消请求并 settle。`Reject`/`Cancel`/lazy expiry/invalidate 同样在事务内 settle 关联通知。
- **Favorite**：新增 `FavoriteService.ReorderFavorites` / `UpdateFavorite`（`identity_resources.proto` + 生成物），`FavoriteStore.Reorder` 复刻基线顺序（未列出的收藏按原顺序排在前面、列表内 id 按请求顺序、越权 id 忽略、不更新 updated_at），`FavoriteStore.Update` 支持 path/title/icon 三态 patch、保留 sort_order/created_at、跨用户/缺失返回 NotFound。
- **DeleteUserProfile**：`store.UserProfileStore.Delete` 单事务清理（待处理 agent transfer job 阻止删除 → FailedPrecondition）：goals、share-visitor topics（`topics.sender_id`）、personal/agent channels、digest channel_messages、personal agent_account_pools/task_labels、project environments（共享环境归还项目 owner、无实例环境随项目删除）、OIDC client 级 artifacts（含 pending device codes）+ user sessions、按启发式归属清理 verifications，最后删除 users 走 schema 级联。`oidc_clients` 的 `DeleteOauthApp` 级联补齐 `oidc_authorization_codes`。
- **OIDC 清理**：`OauthServerService.CleanupExpiredOAuthArtifacts` 在单事务内按 actor user/workspace client scope 删除过期 authorization codes/access tokens/refresh tokens/grants/consents/sessions/device codes（未绑定 device code 按可见 client 判断），并删除已过期 interactions（无 owner 列，仅删过期行）；响应返回各表计数与 total。
- **测试/门禁**：见 `docs/development/native-layer3-identity-lifecycle-report.md`。
