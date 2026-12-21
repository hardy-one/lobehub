# integration/app — 应用规则编排

- `DeviceService`：personal / workspace device 注册与查询、workspace 角色与
  可见性权限、设备可见性切换、exec grant 授权/撤销/校验/列表/管理列表、过期
  判定。
- `ConnectorService`：base connector 幂等创建/CRUD/状态更新、workspace
  visibility 与 membership 策略、credentials JSON 规范化（bearer / apikey /
  header）、keyvault 加密、OIDC/凭据权限、可见性冲突检查。
- `InboundWebhookService`：webhook 生命周期、默认状态（generic=active，
  mcp_events=pending）、一次性 secret 生成与加密、创建者/owner/admin 权限、
  topic 引用校验、dedupe 冲突映射。
- `AgentBotProviderService`：per-agent bot provider 生命周期、personal/workspace
  作用域、workspace 创建者/owner 行管理、agent 可用性校验、凭据 keyvault
  加密/清除、platform/application 唯一冲突、active 标记。
- `SystemBotProviderService`：部署级 per-platform provider upsert/patch/list/
  enable/delete，凭据加密且永不返回；当前仅要求已认证 actor。
- `MessengerInstallationService`：installer-scoped installation
  upsert/reinstall/revoke/rotate，重装保留 id/created_at 并清 `revoked_at`，
  已撤销不可轮换，凭据加密。
- `MessengerAccountLinkService`：user-scoped account link upsert/get/list/
  set active agent/unlink；校验 agent 个人/workspace 作用域与 workspace role，
  显式清空 active agent 同时清空 workspace，唯一/relink 冲突映射。
- `AgentInboxService`：幂等 source 投递、get/list keyset 分页与 next cursor、
  patch/delete、mark read/mark all read/unread count；workspace viewer 仅允许
  读侧动作。
- `PluginService`：`user_installed_plugins` 作用域列表/查询（分页过滤校验）、
  安装 upsert（保留已存 Composio 块）、更新/启停（workspace 创建者或 owner 行管理，
  settings.enabled 合并）、卸载（owner 删除全部可见 workspace 行、其他人仅自己行，
  幂等）、读取脱敏（`SanitizePluginCustomParams`）。
- `SkillService`：库/agent 自有技能创建（默认值、identifier/id 生成、agent 可用性、
  初始版本事务）、按 id/identifier/name 查询、列表过滤分页、patch 校验与行管理权限、
  硬删、不可变版本发布/陈旧基线 `FailedPrecondition`/版本列表读取、绑定/解绑/列表
  （latest/pinned 校验、跨作用域冲突与 agent/技能可用性）。
- `secret_object.go`：将 credentials `map[string]any` 序列化为 JSON 后经
  `integration.SecretCipher` 加密；无 cipher 返回 `FailedPrecondition`。
- `KeyVaultCipher`：`internal/platform/crypto.KeyVaultsGateKeeper` 到
  `integration.SecretCipher` 的适配器（解密要求 `WasAuthentic`）。
- `actor.go` / `errors.go`：actor 归一化、workspace 活跃角色加载、store sentinel
  到调用者安全 app 错误的映射。

验证：`go test -count=1 ./internal/domain/integration/app/...`（纯单测，含
`messenger_test.go` 的 secret 加密与 store sentinel 映射）以及 `api` 包的真实
PG 端到端测试覆盖编排路径。
