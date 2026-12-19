# integration — Device / Connector / InboundWebhook（L3 integration 域 A）

本目录交付 native integration 限界上下文的第一批基础能力：`Device` /
`DeviceExecGrant`、`Connector`、`InboundWebhook` 的 PostgreSQL store、应用规则与
ConnectRPC API。

## 基线与范围

- 主线 worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-rewrite`
  （分支 `refactor/native-backend`），基线 SHA
  `a3f7da6488d6f4853836bf25dbd6989232e1709d`，已包含 LOBE-727 → LOBE-728 →
  LOBE-729 三个 merge。
- 行为基线：`/home/hardy/Workspace/LobeHub/lobehub`（冻结基准 `5270b46b30a`）。
  对照模型：
  `packages/database/src/models/{device.ts,deviceExecGrant.ts,connector.ts,inboundWebhook.ts}`、
  `apps/server/src/routers/lambda/device/**`、`inboundWebhook.ts`、
  `connector/**`、`packages/types/src/inboundWebhook.ts`、
  `packages/types/src/managedDevice.ts`、`db/schema.sql`。
- 表：`public.devices`（`db/schema.sql:2155`）、`public.device_exec_grants`
  （`:2120`）、`public.user_connectors`（`:5032`）、`public.inbound_webhooks`
  （`:3061`）。

## 目录结构

| 层 | 内容 |
| --- | --- |
| `core/` | 无 I/O 纯规则：device / connector / webhook 枚举与字段校验、device 可见性与编辑/操作权限、connector 维护/凭据/可见性策略、webhook 配置与管理策略。 |
| `store/` | 真实 PostgreSQL 存储：`DeviceStore`、`DeviceExecGrantStore`、`ConnectorStore`、`InboundWebhookStore`、`MembershipStore`；作用域谓词与错误分类。 |
| `app/` | 应用服务：`DeviceService`、`ConnectorService`、`InboundWebhookService`；成员角色加载、权限判定、默认值、keyvault 加解密端口接线与错误映射。 |
| `api/` | ConnectRPC handler：`DeviceHandler`、`ConnectorHandler`、`InboundWebhookHandler`；只从 `kernel.ActorContext` 取 user/workspace，proto 映射与错误码转换。 |
| `ports.go` | 跨域端口：`integration.SecretCipher`、`integration.TokenGenerator`。 |
| `internal/pgtest/` | 测试专用临时 PG 数据库工具，数据库名前缀 `lobe_native_integration_*`，退出时删除并检查残留。 |

## Proto / RPC

- `proto/lobehub/v1/integration/integration.proto`：包声明与通用三态 patch
  wrapper（`NullableString` / `NullableBool` / `NullableStruct` /
  `NullableValue` / `NullableTimestamp`）。
- `proto/lobehub/v1/integration/device.proto`：`DeviceService` 12 个 RPC。
- `proto/lobehub/v1/integration/connector.proto`：`ConnectorService` 6 个 RPC。
- `proto/lobehub/v1/integration/inbound_webhook.proto`：`InboundWebhookService`
  6 个 RPC。
- 生成物：`gen/go`、`gen/ts`、`gen/rust` 一并提交；`make gen-check` 验证不漂移。

### DeviceService

`RegisterDevice`、`RegisterWorkspaceDevice`、`ListDevices`、`GetDevice`、
`UpdateDevice`、`DeleteDevice`、`SetWorkspaceDeviceVisibility`、
`CheckDeviceExecAccess`、`GrantDeviceExec`、`RevokeDeviceExec`、
`ListDeviceExecGrants`、`ListManagedDeviceExecGrants`。

### ConnectorService

`CreateConnector`、`GetConnector`、`ListConnectors`、`UpdateConnector`、
`UpdateConnectorStatus`、`DeleteConnector`。

### InboundWebhookService

`CreateInboundWebhook`、`GetInboundWebhook`、`ListInboundWebhooks`、
`UpdateInboundWebhook`、`DeleteInboundWebhook`、`RotateInboundWebhookSecret`。

## 作用域与访问规则

- **身份来源**：仅从 edge authn 注入的 `kernel.ActorContext` 读取 user id 与
  workspace id；请求消息不携带调用者身份。匿名 / 无 user id / webhook 主体一律
  拒绝为 `Unauthenticated`。
- **personal / workspace**：workspace 模式要求调用者在 `workspace_members` 中
  有活跃成员行；`viewer` 可读但所有写操作返回 `PermissionDenied`。
  personal 模式按 `user_id` + `workspace_id IS NULL` 隔离。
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

## KeyVaults 接线

- 端口：`integration.SecretCipher`（`Encrypt` / `Decrypt`）。
- 适配器：`app.KeyVaultCipher` 包装 `internal/platform/crypto.KeyVaultsGateKeeper`
  （与 Node `KeyVaultsEncrypt` 字节兼容的 AES-GCM）。`app.KeyVaultCipherFromEnv()`
  从 `KEY_VAULTS_SECRET` / `KEY_VAULTS_FALLBACK_SECRET` 构建。
- handler 通过 `api.WithSecretCipher(cipher)` 注入；未注入时，仅需要加密的
  写操作（带 credentials 的 connector 写、webhook create/rotate secret）返回
  `FailedPrecondition`，元数据类写操作仍可工作。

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
- 不实现 inbound webhook HTTP receiver、gateway 投递、messenger 平台投递、测试
  调用、维护调度、投递日志、清理任务与 workspace audit log；仅交付行生命周期与
  secret 轮换。
- 不实现 OAuth/OIDC 回调 HTTP 路由、token refresh 调度、Composio 账号、
  connector tool 同步、agent 绑定/挂载（`agent_id` 始终 NULL）与运行期
  connector 解析优先级。
- 不实现 agent 权限校验（`agent:update` / `assertAgentUsableBy`）；webhook 创建
  仅做 agent / topic / connector 的调用者作用域存在性校验，不校验 agent 编辑权限。
- 不实现 per-kind webhook Zod schema 校验、generic identifier 唯一化、channel
  delivery 目标校验与 MCP Events 握手。
- 不实现 `workspace.config.connectorMemberManage = admins_only` 策略与 workspace
  connector admin 细则；当前采用默认 `all_members` 语义。
- 不检查 device 的 fixed-agent binding（`agents.agency_config`）阻断删除/降级
  private；webhook 未实现 create limit / wake 配额 / state merge 等运行期规则。
- 不修改既有 Node 源码、`packages/**` 或数据库迁移；本次未触碰 `identity` 域。
