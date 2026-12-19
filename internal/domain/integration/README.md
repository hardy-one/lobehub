# integration — Device / Connector / InboundWebhook + BotProvider / Messenger / AgentInbox（L3 integration 域 A/B）

本目录交付 native integration 限界上下文的两批基础能力：

- 第一批（域 A）：`Device` / `DeviceExecGrant`、`Connector`、`InboundWebhook`。
- 第二批（域 B）：`AgentBotProvider` / `SystemBotProvider`、`MessengerInstallation`、
  `MessengerAccountLink`、`AgentInbox`。

## 基线与范围

- 本次交付 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-integration-messenger-b`，
  分支 `refactor/native-layer3-integration-messenger-b`，从主线
  `/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`（`refactor/native-backend`）
  基线 SHA `6fca2da28edb95bc89bcf98ca4ced27b75566607` 创建；未 push。
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）。
- 域 A 对照：`packages/database/src/models/{device.ts,deviceExecGrant.ts,connector.ts,inboundWebhook.ts}`、
  `apps/server/src/routers/lambda/{device/**,inboundWebhook.ts,connector/**}`、
  `packages/types/src/{inboundWebhook.ts,managedDevice.ts}`、`db/schema.sql`。
- 域 B 对照：
  `packages/database/src/models/{agentBotProvider.ts,systemBotProvider.ts,messengerInstallation.ts,messengerAccountLink.ts,agentInbox.ts}`、
  `apps/server/src/routers/lambda/{agentBotProvider.ts,messenger/**,agentInbox.ts,agentAccount.ts}`、
  `apps/server/src/services/messenger/**`、`packages/database/migrations/{0101_add_messenger_tables.sql,0106_add_workspace_id_columns.sql,0123_resource_permissions_and_messenger_credentials.sql,0183_project_order_and_agent_signals.sql,0232_bot_provider_last_active_at.sql}`、
  `db/schema.sql`。
- 表：
  - `public.devices`、`public.device_exec_grants`、`public.user_connectors`、`public.inbound_webhooks`；
  - `public.agent_bot_providers`、`public.system_bot_providers`、`public.messenger_installations`、
    `public.messenger_account_links`、`public.agent_inbox_messages`；
  - 域 B 直接校验的关联表：`public.agents`、`public.agent_accounts`、`public.topics`、
    `public.workspace_members`、`public.users`、`public.workspaces`。

## 目录结构

| 层 | 内容 |
| --- | --- |
| `core/` | 无 I/O 纯规则：device / connector / webhook / bot provider / messenger / agent inbox 的字段校验、可见性、管理权限与 inbox 分页上限。 |
| `store/` | 真实 PostgreSQL 存储：`DeviceStore`、`DeviceExecGrantStore`、`ConnectorStore`、`InboundWebhookStore`、`AgentBotProviderStore`、`SystemBotProviderStore`、`MessengerInstallationStore`、`MessengerAccountLinkStore`、`AgentInboxStore`、`MembershipStore`；作用域谓词与错误分类。 |
| `app/` | 应用服务：`DeviceService`、`ConnectorService`、`InboundWebhookService`、`AgentBotProviderService`、`SystemBotProviderService`、`MessengerInstallationService`、`MessengerAccountLinkService`、`AgentInboxService`；成员角色加载、权限判定、默认值、KeyVault 加解密端口接线与错误映射。 |
| `api/` | ConnectRPC handler：`DeviceHandler`、`ConnectorHandler`、`InboundWebhookHandler`、`AgentBotProviderHandler`、`SystemBotProviderHandler`、`MessengerInstallationHandler`、`MessengerAccountLinkHandler`、`AgentInboxHandler`；只从 `kernel.ActorContext` 取 user/workspace，proto 映射与错误码转换。 |
| `ports.go` | 跨域端口：`integration.SecretCipher`、`integration.TokenGenerator`。 |
| `internal/pgtest/` | 测试专用临时 PG 数据库工具，数据库名前缀 `lobe_native_integration_*`，退出时删除并检查残留。 |

## Proto / RPC

- `proto/lobehub/v1/integration/integration.proto`：包声明与通用三态 patch
  wrapper（`NullableString` / `NullableBool` / `NullableStruct` /
  `NullableValue` / `NullableTimestamp`）。
- 域 A：
  - `device.proto`：`DeviceService` 12 个 RPC。
  - `connector.proto`：`ConnectorService` 6 个 RPC。
  - `inbound_webhook.proto`：`InboundWebhookService` 6 个 RPC。
- 域 B：
  - `bot_provider.proto`：
    - `AgentBotProviderService`：`CreateBotProvider`、`GetBotProvider`、
      `ListBotProviders`、`UpdateBotProvider`、`DeleteBotProvider`、
      `MarkBotProviderActive`。
    - `SystemBotProviderService`：`UpsertSystemBotProvider`、
      `GetSystemBotProvider`、`ListSystemBotProviders`、
      `UpdateSystemBotProvider`、`SetSystemBotProviderEnabled`、
      `DeleteSystemBotProvider`。
  - `messenger.proto`：
    - `MessengerInstallationService`：`UpsertInstallation`、
      `GetInstallation`、`ListInstallations`、`RevokeInstallation`、
      `RotateInstallationCredentials`。
    - `MessengerAccountLinkService`：`UpsertMessengerLink`、
      `GetMessengerLink`、`ListMessengerLinks`、
      `SetMessengerLinkActiveAgent`、`UnlinkMessenger`。
  - `agent_inbox.proto`：
    - `AgentInboxService`：`DeliverInboxMessage`、`GetInboxMessage`、
      `ListInboxMessages`、`UpdateInboxMessage`、`DeleteInboxMessage`、
      `MarkInboxMessagesRead`、`MarkAgentInboxRead`、
      `CountUnreadInboxMessages`。
- 生成物：`gen/go`、`gen/ts`、`gen/rust` 一并提交；`make gen-check` 验证不漂移。

## 作用域与访问规则

- **身份来源**：仅从 edge authn 注入的 `kernel.ActorContext` 读取 user id 与
  workspace id；请求消息不携带调用者身份。匿名 / 无 user id / webhook 主体一律
  拒绝为 `Unauthenticated`。
- **personal / workspace**：workspace 模式要求调用者在 `workspace_members` 中
  有活跃成员行；`viewer` 可读但写操作返回 `PermissionDenied`（inbox 的
  mark-read 属于读侧动作，允许 viewer）。personal 模式按 `user_id` +
  `workspace_id IS NULL` 隔离。
- **Agent 可用性**：`agents` 必须未软删；personal agent 要求 owner = caller 且
  `workspace_id IS NULL`；workspace agent 要求同一 workspace 且
  `visibility IS NULL/public` 或 `user_id = caller`。私有的他人 agent 及其绑定
  按 `NotFound` 隐藏。
- **Devices**：personal 按 `(user_id, device_id)`；workspace 按
  `(workspace_id, device_id)`，读路径仅返回 public 设备与调用者自己的 private
  设备。编辑权限 = owner / 注册者 / admin（仅 public 设备）；操作（exec）权限 =
  public 且非 viewer，或编辑权限。跨成员 private 注册冲突返回 `AlreadyExists`；
  managed cloud device（`identity-source = managed-cloud-device`）不可被客户端
  覆盖。
- **DeviceExecGrant**：仅 workspace 设备；创建/撤销/列表要求设备编辑权限。
  grantee 必须是活跃非 viewer 成员；`expires_at` 必须晚于服务时钟；再次授权会
  撤销旧的活跃 grant 保留审计行；`CheckDeviceExecAccess` 对管理者直接放行，对
  其他成员验证存在未撤销且未过期的 grant。
- **Connectors**：仅 base 行（`agent_id IS NULL`）。workspace 读可见 public +
  自己的 private；默认成员策略（`all_members`）下 public 行可由非 viewer 成员
  共同维护元数据；凭据 / 端点 / OIDC 修改与可见性变更仅限创建者或 owner；
  admin 不能修改他成员 private 行或凭据。credentials 经 keyvault 加密入库，
  所有响应只返回 `has_credentials`；`oidc_config` 返回前移除 `clientSecret` /
  `client_secret`。
- **InboundWebhook**：personal 按创建者隔离；workspace 成员可读整个 workspace
  的行。修改“运行内容”（name / instructions / config / topic）与轮换 secret 仅限
  创建者；暂停/状态更新与删除允许创建者或 workspace owner/admin。secret 只出现
  在 Create / Rotate 响应中一次，Get / List / Update 永不返回明文或密文。
- **AgentBotProvider**：personal 按 `user_id + workspace_id IS NULL`；workspace
  按 workspace + agent 可用性。`(platform, application_id)` 全局唯一，重复返回
  `AlreadyExists`（不泄露持有者身份）。workspace 写要求非 viewer，且只有创建者
  或 workspace owner 能修改/删除/标记活跃（admin 不能管理他人绑定）。凭据经
  keyvault 加密，响应仅含 `has_credentials`；`MarkBotProviderActive` 只更新
  `last_active_at`，不改 `updated_at`。
- **SystemBotProvider**：部署级 `(platform)` 单例，无 user/workspace 列。当前
  `ActorContext` 未携带部署管理员权限，只要求已认证调用者；admin RBAC 见缺口。
  credentials 经 keyvault 加密且永不返回，响应仅含 `has_credentials`。
  `UpsertSystemBotProvider` 按 platform 覆盖并保留 id/created_at；响应
  `created` 区分插入/更新。
- **MessengerInstallation**：系统级安装行，按 `installed_by_user_id = caller`
  隔离读写；`Upsert` 以 `(platform, application_id, tenant_id)` 为唯一键，
  重装保留 id/created_at 并清空 `revoked_at`，不得覆盖其他用户安装的行
  （`AlreadyExists`）。`ListInstallations` 只列出活跃（未撤销）行；
  `RevokeInstallation` 幂等写入 `revoked_at`；`RotateInstallationCredentials`
  仅允许活跃行并原子更新密文与 `token_expires_at`，已撤销返回
  `FailedPrecondition`。credentials 永不返回，仅 `has_credentials`。
- **MessengerAccountLink**：身份按 `user_id` 隔离；`workspace_id` 是由
  `active_agent_id` 推导的路由作用域，不是所有权边界。唯一约束覆盖
  `(platform, tenant_id, platform_user_id)`、`(user_id, platform, tenant_id)`
  与部分索引 `(platform, tenant_id, application_id)`；冲突分别映射为
  `AlreadyExists`，不会泄露现有 owner。`Confirm/Upsert` 与切换 active agent
  会重新校验 agent 作用域（personal owner / workspace 非 viewer + 可用性）；
  显式清空 active agent 同时清空 `workspace_id`。workspace viewer 可读与
  confirm 个人绑定，但 `UnlinkMessenger` 按写权限拒绝 viewer。link credentials
  经 keyvault 加密，永不返回明文或密文。
- **AgentInbox**：作用域为 personal `(user_id, workspace_id IS NULL)` 或
  workspace + agent 可用性；workspace 行不按单个 user_id 隐藏公开 agent 的
  inbox。`DeliverInboxMessage` 按 `(source_type, source_id)` 幂等，重复投递返回
  已有行与 `created=false`；跨作用域 source 冲突返回 `AlreadyExists`。创建/
  更新/删除要求非 viewer；`MarkInboxMessagesRead` / `MarkAgentInboxRead` /
  `CountUnreadInboxMessages` 是读侧动作，允许 viewer。列表支持
  `(received_at, id)` keyset 游标、limit 1..100（默认 20）、unread / 时间区间 /
  thread / account / sender / subject / 全字段查询过滤；创建与更新会校验
  `agent_accounts` 与 `topics` 位于同一 agent 与个人/workspace 作用域。

## KeyVaults 接线

- 端口：`integration.SecretCipher`（`Encrypt` / `Decrypt`）。
- 适配器：`app.KeyVaultCipher` 包装 `internal/platform/crypto.KeyVaultsGateKeeper`
  （与 Node `KeyVaultsEncrypt` 字节兼容的 AES-GCM）。`app.KeyVaultCipherFromEnv()`
  从 `KEY_VAULTS_SECRET` / `KEY_VAULTS_FALLBACK_SECRET` 构建。
- handler 通过 `api.WithSecretCipher(cipher)` 注入；未注入时，需要加密的写操作
  （带 credentials 的 connector / bot provider / installation / account link 写，
  system provider 写，webhook create/rotate secret）返回 `FailedPrecondition`，
  不把任何 secret 明文写入数据库。

## 验证命令

```bash
go test -p 1 -count=1 ./internal/domain/integration/...
go vet ./internal/domain/integration/...
golangci-lint run ./internal/domain/integration/...
go build ./...
CGO_ENABLED=0 go build ./...
make gen-check
```

测试使用真实 PostgreSQL 17+，自动创建 `lobe_native_integration_store_*` /
`lobe_native_integration_api_*` 临时库并迁移全部 Goose migrations，结束后删除并
检查残留；不会触碰 `lobechat_test_hl`。

## 差异与缺口

- 不实现 gateway 长连接 / RPC 隧道、真实设备命令执行、并发本地执行器与远程
  设备状态探测；`CheckDeviceExecAccess` 只做授权判定，不更新 `last_used_at`
  （store 提供 `Touch`）。
- 不实现 inbound webhook HTTP receiver、gateway 投递、测试调用、维护调度、投递
  日志、清理任务与 workspace audit log；仅交付行生命周期与 secret 轮换。
- 不实现 OAuth/OIDC 回调 HTTP 路由、token refresh 调度、Composio 账号、
  connector tool 同步、agent 绑定/挂载（`agent_id` 始终 NULL）与运行期
  connector 解析优先级。
- 不实现真实 Discord/Telegram/Slack/微信/Lark 平台连接、消息投递、webhook
  回调、OAuth 回调、bot 运行/连接状态探测、owner binding code、credential
  masking/格式校验、平台 feature access、Slack `auth.test` reconcile、
  WeChat/Linq QR/session、push window 与 `/api/v1/agent/inbox` HTTP 入口。
- 不实现 link token（Redis）签发/消费与 IM 平台 binder 确认通知；账户 link
  的 RPC 只覆盖已确认持久化的绑定、切换 agent 与解除绑定。
- 不实现 `AgentBotProvider` 跨作用域 reclaim/delete（严格作用域删除）；Node
  中删除后的 `GatewayService.stopClient` / router invalidation 运行期副作用
  留给 gateway 装配层。
- `SystemBotProvider` 当前只有认证门，没有部署管理员 RBAC；真实部署入口应在
  edge/develop-center 补上管理员权限校验。
- 不实现 `AgentInbox` 的 `agent_mails` 内容 join（正文/附件/codes）、wake
  claim/digest/`waitConsumedBy` 写入、投递配额、wake 调度与运行期上下文注入；
  `agent_accounts` / `topics` 仅做直接引用与作用域校验，未交付完整 agent
  域 store/API。
- 不实现完整 cloud RBAC `PermissionEvaluator` 对 agent/messenger 的细粒度
  权限矩阵；当前按 workspace 角色 + agent 可用性 + 创建者/owner 规则判定。
- 不实现 per-kind webhook Zod schema 校验、generic identifier 唯一化、channel
  delivery 目标校验与 MCP Events 握手。
- 不检查 device 的 fixed-agent binding（`agents.agency_config`）阻断删除/降级
  private；webhook 未实现 create limit / wake 配额 / state merge 等运行期规则。
- 不修改既有 Node 源码、`packages/**` 或数据库迁移；未接 edge/cmd 装配。
