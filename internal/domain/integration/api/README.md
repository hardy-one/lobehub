# integration/api — ConnectRPC handlers

## Handler 与服务

| 类型 | 构造 | 实现接口 |
| --- | --- | --- |
| `DeviceHandler` | `NewDeviceHandler(db, opts...)` | `integrationv1connect.DeviceServiceHandler`（12 unary RPC） |
| `ConnectorHandler` | `NewConnectorHandler(db, opts...)` | `integrationv1connect.ConnectorServiceHandler`（6 unary RPC） |
| `ConnectorOAuthHandler` | `NewConnectorOAuthHandler(db, opts...)` | `integrationv1connect.ConnectorOAuthServiceHandler`（8 unary RPC） |
| `ConnectorToolHandler` | `NewConnectorToolHandler(db, opts...)` | `integrationv1connect.ConnectorToolServiceHandler`（7 unary RPC） |
| `ConnectorScopeHandler` | `NewConnectorScopeHandler(db, opts...)` | `integrationv1connect.ConnectorScopeServiceHandler`（9 unary RPC） |
| `InboundWebhookHandler` | `NewInboundWebhookHandler(db, opts...)` | `integrationv1connect.InboundWebhookServiceHandler`（6 unary RPC） |
| `AgentBotProviderHandler` | `NewAgentBotProviderHandler(db, opts...)` | `integrationv1connect.AgentBotProviderServiceHandler`（6 unary RPC） |
| `SystemBotProviderHandler` | `NewSystemBotProviderHandler(db, opts...)` | `integrationv1connect.SystemBotProviderServiceHandler`（6 unary RPC） |
| `MessengerInstallationHandler` | `NewMessengerInstallationHandler(db, opts...)` | `integrationv1connect.MessengerInstallationServiceHandler`（5 unary RPC） |
| `MessengerAccountLinkHandler` | `NewMessengerAccountLinkHandler(db, opts...)` | `integrationv1connect.MessengerAccountLinkServiceHandler`（5 unary RPC） |
| `AgentInboxHandler` | `NewAgentInboxHandler(db, opts...)` | `integrationv1connect.AgentInboxServiceHandler`（8 unary RPC） |
| `AgentMailHandler` | `NewAgentMailHandler(db, opts...)` | `integrationv1connect.AgentMailServiceHandler`（7 unary RPC） |
| `PluginHandler` | `NewPluginHandler(db, opts...)` | `integrationv1connect.PluginServiceHandler`（6 unary RPC） |
| `SkillHandler` | `NewSkillHandler(db, opts...)` | `integrationv1connect.SkillServiceHandler`（11 unary RPC） |

每个 handler 暴露 `Handler(opts ...connect.HandlerOption)` 与
`Mount(mux, opts...)`，遵循 `workspace` / `conversation` / `identity` API 的挂载
约定。当前 14/15 个有 RPC 的服务已由 `internal/edge/assembly/runtime.go` 挂载（空占位 `IntegrationService` 未挂载）。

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
  - `ConnectorOAuthService` 的 `ConnectorOAuthCredentials` 只作为写输入，
    `ConnectorLink` 不包含任何 token/refresh/secret 字段；`token_expires_at` 由账户
    `credentials.expiresAt` 最早值映射，`expired` 由注入时钟按 `token_expires_at`
    计算；`ConnectorTool` 暴露工具元数据与 permission，不涉及凭据。
  - `InboundWebhook.secret` 永不存在，只有 `has_secret`；明文仅出现在
    `CreateInboundWebhookResponse.secret` 与
    `RotateInboundWebhookSecretResponse.secret` 的一次性返回中。
  - `AgentBotProvider` / `SystemBotProvider` / `MessengerInstallation` /
    `MessengerAccountLink` 永不含 credentials 字段，只暴露
    `has_credentials`；写请求中的 credentials 是 `google.protobuf.Struct`，
    经 keyvault 加密后才进入 store。
- Plugin：`PluginType` 映射 plugin/customPlugin；`InstalledPlugin.enabled` 由
  `settings.enabled` 推导；`UpdateInstalledPlugin` 三态 `NullableStruct` 分别对应
  manifest/settings/custom_params 可清空列；`InstallPlugin.type` 必填、
  `ListInstalledPlugins.type` UNSPECIFIED 表示全部；响应与列表全部经
  `SanitizePluginCustomParams`，客户端 `composio` 块在服务端合并时丢弃且不覆盖已存块。
- Skill：`SkillSource`/`SkillVisibility`/`SkillBindingVersionPolicy` 枚举；
  `CreateSkill` 可选 id/agent_id/identifier/content/note/origin，agent 自有技能返回
  `version`（初始版本 1）；`UpdateSkill` 可选字符串字段用 `optional` 存在即设置、
  `NullableString`/`NullableStruct` 三态清空；`GetSkillVersion.version <= 0` 与
  `PublishSkillVersion` 空 content/负 base_version 返回 `InvalidArgument`；
  `Pinned` 绑定必须给正数 `pinned_version`；`PublishSkillVersion` 旧 base_version 映射
  `FailedPrecondition`。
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
- AgentMail：`AgentMailCursor{id, delivered_at}` 是 `(delivered_at, id)` 降序游标；
  `ListAgentMails` 默认 limit 20、最大 100，超出或 cursor 缺字段返回 `InvalidArgument`；
  `AgentMailAddress`/`AgentMailAttachment` 双向映射保持 jsonb 的 camelCase 存储键；
  `AgentMailbox` 只输出 agent_accounts 元数据与派生计数，不含加密账号字段；
  `MarkAgentMailRead` 只推进 `accessed_at`/`updated_at`，`DeleteAgentMail` 返回幂等
  `deleted=false`；starred/archived 无 schema 字段，不暴露 RPC。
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
- `connector_oauth_handler_test.go`
  - 8 个 RPC 的 missing actor / anonymous / nil DB；personal 授权创建/去重/重授权/
    identity 清除、OAuth 响应无 token、DB 密文可解密且无 `idToken`、`token_expires_at`
    与 `expired`、refresh/status、rename 冲突、remove 最后一账户清空凭证/过期并置
    disconnected、revoke、非法凭据/状态/目标、跨用户隔离；workspace 成员/public
    private 可见性、viewer/非成员写拒绝、跨 workspace 隔离、缺 cipher
    `FailedPrecondition`。
- `connector_tool_handler_test.go`
  - 7 个 RPC 的 missing actor / anonymous / nil DB；personal 同步/替换目录、用户权限
    保留、auto 行删除与 tombstone、disabled/unavailable 过滤、按 id/name 查询与 selector
    校验、权限更新、reset、prune、connector status 置 connected、非法枚举/UUID/缺失
    connector；workspace public/private 隔离、member 维护 public、viewer/非成员写拒绝、
    跨 workspace 隔离与 personal 不可见。
- `connector_scope_handler_test.go`
  - 9 个 RPC 的 missing actor / anonymous / nil DB；private binding 计数（agent 可用性/
    跨成员隐藏/personal 0）、base holders visibility 过滤与跨 workspace、move-to-base
    成功/已占用 conflict、visibility 变更持有者冲突/同值/agent 行拒绝/仅创建者、viewer/
    非成员拒绝；tool-set 解析（private agent own topic、teammate 仅 shared、tool prefix
    冲突、无 credentials 字段）、ResolveConnectors 优先级、ListConfigurableConnectors
    可见性与无凭证泄露；metadata guard 更新/删除 match/mismatch/权限校验。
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
- `agent_mail_handler_test.go`
  - 7 个 RPC 的 missing actor / anonymous / nil DB 统一错误码；
    personal record 幂等（created↔重复返回已有行）、全字段 proto 映射、get/list
    keyset 分页与全部过滤、thread/mailbox、非法 limit/cursor/direction/缺失
    deliveredAt、MarkRead 推进 accessed_at、删除幂等；跨用户隔离；workspace
    public/private 可见性、viewer 可读/可 MarkRead 但写拒绝。
- `agent_inbox_handler_test.go`
  - 幂等投递、跨用户与跨作用域 source 冲突、keyset 分页、全部过滤条件、
    update/topic 校验、mark read/count unread、删除幂等；workspace 公共/私有
    agent 可见性与 viewer 可读/可 mark-read 但不可写。
- `messenger_auth_test.go`
  - 5 个新 service 共 30 个 RPC 的 missing actor / anonymous / nil DB 统一错误码。
- `plugin_handler_test.go`
  - 6 个 RPC 的 missing actor / anonymous / nil DB（`Internal` 固定消息）；
    personal install/reinstall/update/clear/enable/disable/uninstall、client Composio
    丢弃/已存块保留、List 过滤/分页/非法参数、跨用户隔离；
    workspace 成员共享 list、Get 优先自有、owner 管理 teammate 行、owner 全量卸载、
    member 仅自删、viewer 写拒绝、跨 workspace 隔离、foreign `redirectUrl` 脱敏。
- `skill_handler_test.go`
  - 11 个 RPC 的 missing actor / anonymous / nil DB；
    库技能自动 `skl_` id/identifier、CRUD/名称与 id 冲突/查询 selector/三态 patch/
    List 过滤分页/非法参数；agent 自有技能初始版本 + 名称校验 + visibility 镜像 +
    agent 上下文 name 择优 + owned_only；workspace public/private、agent 可用性、
    创建者/owner 行管理与 viewer 拒绝；版本发布/陈旧 `FailedPrecondition`/列表/读取/
    跨用户隐藏；绑定 latest↔pinned、版本存在性、agent-owned 拒绝、解绑幂等、
    workspace 共享绑定与 DeleteSkill 级联。
- `main_test.go` 通过 `internal/pgtest` 创建并清理
  `lobe_native_integration_api_*` 临时数据库。

## 缺口

- 当前 integration 域 14/15 个有 RPC 的服务已由 `internal/edge/assembly/runtime.go` 挂载（空占位 `IntegrationService` 按设计保持未挂载）；仍未添加 HTTP webhook 回调或 OAuth 回调 handler。
- 未实现 streaming RPC、`MintDeviceExecToken` / `MintWorkspaceConnectToken`
  等设备令牌 RPC、inbound webhook 投递/check/test/route/delivery 日志 RPC。
- 域 D 未提供 OAuth 授权/回调 HTTP 路由、真实 token exchange/refresh 调度、外部 MCP
  工具拉取/执行、Composio 集成、agent bind/mount 写路径与 `connectorEval` 数据集
  作用域；域 D 的 ConnectRPC 服务（`ConnectorService`/`ConnectorOAuthService`/`ConnectorToolService`/`ConnectorScopeService`）均已由 `internal/edge/assembly/runtime.go` 挂载。
- 未实现 agent 编辑权限（`agent:update`）与 workspace connector member policy
  (`admins_only`) 的跨域适配；相关缺口在根 README 与 store README 中说明。
- 未实现部署管理员权限（`SystemBotProviderService` 目前只校验已认证 actor）、
  真实 IM 平台 OAuth/Webhook/push/QR 路由；`GetMessengerLink` 在缺失时返回
  `NotFound`，而基线 tRPC `getMyLink` 返回 `null`。
- 不提供 marketplace 插件目录/标签 RPC（冻结 schema 无表）；`PluginService` 不含真实
  插件安装执行/Composio OAuth/connector 迁移镜像清理。
- `SkillService` 不含用户技能库（`documents`/`files`）、ZIP/资源文件读写、GitHub/Market
  导入、脚本执行、同一 operation 原地修订版本与 agent `edit` 细粒度权限矩阵。

- `AgentMailHandler` 未提供 starred/archived/read 标志 RPC（冻结 schema 无字段），
  未实现真实 SMTP/IMAP/Gmail/Outlook 收发、OAuth、附件字节存储、病毒扫描、同步
  worker；`AgentMailService` 已由 `internal/edge/assembly/runtime.go` 挂载。


## 第十七批应用层收尾接口（LOBE-827）

在既有服务上新增向后兼容 RPC：`ConnectorToolService` 的
`StartConnectorToolCall`/`GetConnectorToolCall`/`ResolveConnectorToolCall`/
`CancelConnectorToolCall`；`ConnectorService` 的 agent bind/unbind/copy/mount/unmount 与
policy 查询/更新；`InboundWebhookService` 的 delivery targets、route upsert/remove、
delivery/run-started/status-guarded 维护写入与 `UpdateInboundWebhook.expected_config`；
`AgentInboxService` 的 entry join、wake claim/release/markWoken、digest claim、quota 与
wait-consumed；`MessengerAccountLinkService` 的 link token issue/peek/consume/consumed
查询。`HandlerOption` 新增 `WithMCPElicitationService`、`WithMCPElicitationTimeout` 与
`WithMessengerLinkTokenStore`，edge assembly 在 Redis 启用时注入持久化实现。

## 第十八批残余查询说明（LOBE-842）

AgentMail/Messenger/BotProvider 的 server-only runtime 查询（`FindByTenant`、`ListExpiringSoon`、`FindByPlatformUser*`、
`FindAllByPlatformWithCredentials`、`FindTextFromOtherSender`、`ListCodesFromOtherSenders`、`FindSecretRepeatedFromOtherSender`、
`HasSentInThreadTo`、`FindEnabledByPlatformAndApplication` 等）已在 `store/` 落地并经真实 PG 测试覆盖，
按基线安全边界**不新增 ConnectRPC RPC**（这些查询面向 gateway/入站边运行期，不暴露给外部客户端）。
公开 API 仍保持既有 7 个 AgentMail RPC 与 Messenger/BotProvider 契约不变。
