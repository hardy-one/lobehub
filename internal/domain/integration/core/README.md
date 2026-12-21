# integration/core — 纯规则（无 I/O）

- 枚举与校验：device id / client identity source / metadata（最多 20 键、
  key ≤64、value ≤200）/ working_dirs（≤20 项且 path 非空）/ visibility；
  connector identifier/name/status/source/MCP URL(http/https)/visibility；
  inbound webhook kind/status/name/instructions/dedupe key/secret；exec grant note。
- 域 C 校验：plugin identifier / type(plugin|customPlugin) / optional source(≤255) /
  列表分页（默认 50、上限 200）、`settings.enabled` 推导与合并、
  `MergeServerComposioParams`（客户端 composio 块丢弃、已有服务端块保留）与
  `SanitizePluginCustomParams`（workspace 中非 linkedByUserId 调用者移除
  `redirectUrl`）；skill `validateSkillName`（小写/数字/单连字符 ≤80）、库技能名非空、
  description/identifier 非空、source(builtin|market|user)、visibility(private|public)、
  versionPolicy(latest|pinned) 与 `agent-skills:<name>` identifier 生成。
- 域 F 校验：agent mail 的 agent/account/direction(inbound|outbound)/provider/
  providerMessageId/fromAddress/deliveredAt 必填、列表 limit（默认 20、1..100）与
  thread 选择器（accountId + threadKey）。
- 域 B 校验：bot provider 的 agent/platform/applicationId、system provider 的
  platform/applicationId/connection_mode（≤20）、messenger installation 的
  platform/tenant/applicationId/accountId、messenger account link 的
  platform/tenant/platformUserId/applicationId、agent inbox 的 agent/source/sender
  与分页上限（默认 20，最大 100，mark-read 最多 200）。
- 访问规则：
  - `CanEditWorkspaceDevice`（owner / 注册者 / public 的 admin）
  - `CanOperateWorkspaceDevice`（public 非 viewer 或编辑权限）
  - `CanWriteWorkspace` / `CanGrantExecTo`
  - `CanMaintainConnector` / `CanManageConnectorCredentials` /
    `CanChangeConnectorVisibility`
  - `CanManageInboundWebhook` / `CanConfigureInboundWebhook`
  - `CanManageAgentBotProvider`（personal 创建者；workspace 创建者或 owner，
    viewer/admin 对他人行拒绝）
  - `CanManageMessengerInstallation`（仅 installer）
  - `CanUseAgent`（personal owner；workspace 同 workspace 且 public / owner）
  - `CanManageInstalledPlugin`（personal 仅本人；workspace 创建者或 owner，
    admin 不管理他人行）
  - `CanManageSkillRow`（personal 仅本人；workspace 库技能创建者或 owner，
    admin 不管理他人行）
- `SanitizeConnectorOIDCConfig`：响应前移除 `clientSecret` / `client_secret`。
- 错误：`ViolationError` 风格 `ValidationError{Field, Reason}`。

验证：`go test -count=1 ./internal/domain/integration/core/...`。
