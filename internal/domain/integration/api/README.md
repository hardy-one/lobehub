# integration/api — ConnectRPC handlers

## Handler 与服务

| 类型 | 构造 | 实现接口 |
| --- | --- | --- |
| `DeviceHandler` | `NewDeviceHandler(db, opts...)` | `integrationv1connect.DeviceServiceHandler`（12 unary RPC） |
| `ConnectorHandler` | `NewConnectorHandler(db, opts...)` | `integrationv1connect.ConnectorServiceHandler`（6 unary RPC） |
| `InboundWebhookHandler` | `NewInboundWebhookHandler(db, opts...)` | `integrationv1connect.InboundWebhookServiceHandler`（6 unary RPC） |
| `AgentBotProviderHandler` | `NewAgentBotProviderHandler(db, opts...)` | `integrationv1connect.AgentBotProviderServiceHandler`（6 unary RPC） |
| `SystemBotProviderHandler` | `NewSystemBotProviderHandler(db, opts...)` | `integrationv1connect.SystemBotProviderServiceHandler`（6 unary RPC） |
| `MessengerInstallationHandler` | `NewMessengerInstallationHandler(db, opts...)` | `integrationv1connect.MessengerInstallationServiceHandler`（5 unary RPC） |
| `MessengerAccountLinkHandler` | `NewMessengerAccountLinkHandler(db, opts...)` | `integrationv1connect.MessengerAccountLinkServiceHandler`（5 unary RPC） |
| `AgentInboxHandler` | `NewAgentInboxHandler(db, opts...)` | `integrationv1connect.AgentInboxServiceHandler`（8 unary RPC） |

每个 handler 暴露 `Handler(opts ...connect.HandlerOption)` 与
`Mount(mux, opts...)`，遵循 `workspace` / `conversation` / `identity` API 的挂载
约定。未注入 edge 装配，由后续边缘集成任务挂到 `edge/server`。

Handler option：

- `WithClock(now func() time.Time)`：覆盖服务时钟（过期判定、时间戳）。
- `WithSecretCipher(cipher integration.SecretCipher)`：注入 keyvault 端口；
  例如 `app.NewKeyVaultCipher(gateKeeper)`。
- `WithTokenGenerator(gen integration.TokenGenerator)`：覆盖 webhook token 生成
  （测试用）。

## Actor 与作用域

- `resolveActor(ctx)` 只接受 edge authn 注入的 `kernel.ActorContext`；缺失、
  无 user id、非法主体类型或 anonymous 返回 `Unauthenticated("authentication
  required")`。
- 请求消息从不携带 caller user id；`app.Actor{UserID, WorkspaceID}` 仅由
  `ActorContext` 映射。
- 错误映射（`mapAppError`）：

| app kind | Connect code |
| --- | --- |
| `BAD_REQUEST` | `InvalidArgument` |
| `UNAUTHENTICATED` | `Unauthenticated` |
| `FORBIDDEN` | `PermissionDenied` |
| `NOT_FOUND` | `NotFound` |
| `CONFLICT` | `AlreadyExists` |
| `FAILED_PRECONDITION` | `FailedPrecondition` |
| `UNAVAILABLE` | `Unavailable` |
| `INTERNAL` / 未知错误 | `Internal` + 固定消息 `"internal error"` |
| `context.Canceled` / `DeadlineExceeded` | `Canceled` / `DeadlineExceeded` |

## Proto 映射要点

- 响应中的敏感列：
  - `Connector.credentials` 永不存在，只有 `has_credentials`；
  - `Connector.oidc_config` 通过 `core.SanitizeConnectorOIDCConfig` 移除
    `clientSecret` / `client_secret` 后输出；
  - `InboundWebhook.secret` 永不存在，只有 `has_secret`；明文仅出现在
    `CreateInboundWebhookResponse.secret` 与
    `RotateInboundWebhookSecretResponse.secret` 的一次性返回中。
  - `AgentBotProvider` / `SystemBotProvider` / `MessengerInstallation` /
    `MessengerAccountLink` 永不含 credentials 字段，只暴露
    `has_credentials`；写请求中的 credentials 是 `google.protobuf.Struct`，
    经 keyvault 加密后才进入 store。
- Bot provider：`AgentBotProvider` 的 `platform` / `application_id` 与
  `enabled` 为 NOT NULL patch（清空返回 `InvalidArgument`）；`credentials` /
  `settings` 可清空。`SystemBotProvider.credentials` 不可清空，`settings`
  不可清空（列 NOT NULL）。
- Messenger：`UpsertMessengerLinkRequest.active_agent_id` 是三态
  `NullableString`：缺省保留既有 agent/workspace，存在但无值清空两者；
  `platform_username` / `application_id` 缺省清除或保留按基线语义，其中
  `application_id` 空值表示清空。响应仅保留 `has_credentials`。
- AgentInbox：`InboxCursor{id, received_at}` 是 `(received_at, id)` 降序
  keyset 游标；`ListInboxMessages` 默认 limit 20、最大 100，超出返回
  `InvalidArgument`；`UpdateInboxMessage` 使用三态 patch，清空 `topic_id` /
  `read_at` 传空 wrapper。
- 三态 patch：`NullableString` / `NullableBool` / `NullableStruct` /
  `NullableValue` 缺省表示不修改，存在但无值表示清空（对 NOT NULL 列如
  connector name/visibility/status、webhook status 返回 `InvalidArgument`）。
- `Device.working_dirs` 使用 `google.protobuf.Value` 保留任意 JSON 数组/空值；
  metadata 使用 `google.protobuf.Struct`，注册时要求值为字符串。
- `DeviceService` 的 personal / workspace 选择：`DeviceScope` 默认（UNSPECIFIED）
  在 actor 带 workspace 时走 workspace，否则 personal。

## 测试矩阵（真实 PG + httptest/h2c）

- `device_handler_test.go`
  - 12 个 RPC 的未认证 / anonymous / nil DB 通用错误；
  - personal 注册 upsert、metadata 合并、更新/清空、列表/读取/删除、非法主体、
    managed 冲突；
  - workspace private 隐藏、发布、admin/owner/member/viewer 权限、非成员拒绝、
    跨 workspace 隔离；
  - exec grant 授权 / 校验 / 列表 / managed 上下文 / 撤销 / 过期 / viewer /
    非成员 / 过去时间 / note 长度校验 / 删除权限。
- `connector_handler_test.go`
  - 6 个 RPC 的未认证 / anonymous / nil DB；
  - personal 创建（bearer token 加密、OIDC clientSecret 剥离、响应与 DB 均无
    明文）、幂等 create、更新（apiKey 加密、清除 credentials/metadata）、状态
    更新、删除幂等、非法 UUID/URL/枚举；
  - workspace private/public 可见性、member/admin/owner/viewer 与非成员策略、
    创建者独占凭据与可见性、visibility 冲突、全局 workspace 隔离；
  - 未注入 cipher 时凭据写入 `FailedPrecondition`、纯元数据写入仍成功。
- `inbound_webhook_handler_test.go`
  - 6 个 RPC 的未认证 / anonymous / nil DB；
  - personal 创建返回一次性 token（DB 仅存密文，响应 JSON 中 webhook 不含
    secret）、Get/List/Update 无 secret、轮换（生成与显式）替换密文、默认隐藏
    pending、dedupe 冲突、agent/topic 作用域引用、校验错误、无 cipher
    `FailedPrecondition`；
  - workspace 读取/创建/暂停/删除/配置权限、owner/admin 管理与非创建者限制、
    viewer 拒绝、topic/agent 跨作用域拒绝、跨 workspace 隔离与全局 dedupe。
- `bot_provider_handler_test.go`
  - agent/provider 与 system provider 的认证、nil DB、personal/workspace 生命周期；
    agent 可用性与跨 workspace 隔离、workspace creator/owner 写权限、viewer 拒绝；
    `(platform, application_id)` 唯一冲突、密钥不泄露/密文可解密 round-trip、
    credentials/settings 清除、`markActive` 不改 `updated_at`、无 cipher 时
    `FailedPrecondition`。
- `messenger_handler_test.go`
  - installation upsert/reinstall/revoke/reactivate/rotate 与 installer 跨用户
    隔离、唯一键冲突、已撤销不可轮换、凭证密文；
  - account link upsert/get/list/set active agent/unlink，三种唯一冲突、
    workspace/agent 权限、viewer 写拒绝、清空 active agent 与凭据不泄露。
- `agent_inbox_handler_test.go`
  - 幂等投递、跨用户与跨作用域 source 冲突、keyset 分页、全部过滤条件、
    update/topic 校验、mark read/count unread、删除幂等；workspace 公共/私有
    agent 可见性与 viewer 可读/可 mark-read 但不可写。
- `messenger_auth_test.go`
  - 5 个新 service 共 30 个 RPC 的 missing actor / anonymous / nil DB 统一错误码。
- `main_test.go` 通过 `internal/pgtest` 创建并清理
  `lobe_native_integration_api_*` 临时数据库。

## 缺口

- 未挂载到 `edge/server` / `edge/app`（由后续集成任务完成），也未添加 HTTP
  webhook 回调或 OAuth 回调 handler。
- 未实现 streaming RPC、`MintDeviceExecToken` / `MintWorkspaceConnectToken`
  等设备令牌 RPC、connector 工具/agent 绑定/运行期解析 RPC、inbound webhook
  投递/check/test/route/delivery 日志 RPC。
- 未实现 agent 编辑权限（`agent:update`）与 workspace connector member policy
  (`admins_only`) 的跨域适配；相关缺口在根 README 与 store README 中说明。
- 未实现部署管理员权限（`SystemBotProviderService` 目前只校验已认证 actor）、
  真实 IM 平台 OAuth/Webhook/push/QR 路由；`GetMessengerLink` 在缺失时返回
  `NotFound`，而基线 tRPC `getMyLink` 返回 `null`。
