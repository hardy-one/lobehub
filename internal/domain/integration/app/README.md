# integration/app — 应用规则编排

- `DeviceService`：personal / workspace device 注册与查询、workspace 角色与
  可见性权限、设备可见性切换、exec grant 授权/撤销/校验/列表/管理列表、过期
  判定。
- `ConnectorService`：base connector 幂等创建/CRUD/状态更新、workspace
  visibility 与 membership 策略、credentials JSON 规范化（bearer / apikey /
  header）、keyvault 加密、OIDC/凭据权限、可见性冲突检查。
- `ConnectorLinkService`：OAuth 账户生命周期（列表/读取/完成授权/刷新/状态/
  重命名/移除/全部撤销）；凭据构造 `{type:'oauth2', accessToken, ...}` 经
  `integration.SecretCipher` 加密，未注入 cipher 返回 `FailedPrecondition`；
  `IsLinkExpired` 使用服务时钟推导过期；workspace 写要求非 viewer 成员且
  connector 可维护。
- `ConnectorToolService`：工具元数据清单/按 id 或名称读取/同步（upsert 或替换
  目录并置 connector connected）/prune/权限更新/reset；按 connector 可见性与
  `CanMaintainConnector` 校验；工厂/非法枚举映射 `InvalidArgument`。
- `ConnectorScopeService`：私有绑定计数（校验 agent 可用性）、base holders
  查询、move-to-base、可见性变更（仅创建者且 advisory lock 防护）、
  `ResolveConnectors` / `ResolveConnectorToolSets` 运行期解析、
  `ListConfigurableConnectors` 与 metadata guard 更新/删除。
- `connector_access.go`：按 actor 作用域加载可见 connector、校验
  `CanMaintainConnector`（creator/owner/admin 与 public/private 行规则）。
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
- `AgentMailService`：幂等 record、get/list keyset 分页与 next cursor、thread/
  mailbox 查询、`MarkAgentMailRead`（accessed_at 回执）与硬删；记录/删除要求非
  viewer，读取与已读回执允许 viewer；引用与冲突错误映射为 caller-safe 错误。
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
  到调用者安全 app 错误的映射（含 `ErrConnectorLinkNotFound` /
  `ErrConnectorLinkNameTaken` / `ErrConnectorToolConflict` / `ErrCipherUnavailable`）。

验证：`go test -count=1 ./internal/domain/integration/app/...`（纯单测，含
`messenger_test.go` 的 secret 加密与 store sentinel 映射）以及 `api` 包的真实
PG 端到端测试覆盖编排路径。


## 第十七批应用层收尾（LOBE-827）

- `ConnectorService` 增加 Bind/Unbind/Copy/Mount/Unmount agent 写路径与
  `Get/UpdateConnectorManagePolicy`；connector 维护/凭据/可见性/新建写路径接入
  workspace `connector.memberManage`（`admins_only`/`all_members`）并写 workspace audit。
- `InboundWebhookService` 增加 delivery target 查询、route upsert/remove、config
  `expected_config` CAS、delivery/run-started/status-guarded 维护写路径与 workspace audit。
- `ConnectorToolService` 增加远程 MCP `Start/Get/Resolve/CancelConnectorToolCall`
  交互式 Elicitation 流程（默认内存或注入 Redis store、binding 校验、超时/取消/拒绝/幂等）。
- `AgentInboxService` 增加 mail join 列表/详情、wake claim/release/markWoken、digest claim、
  wait-consumed 与每小时 30/5 配额；`MessengerAccountLinkService` 增加 Redis link token
  Issue/Peek/Consume/PeekConsumed。
