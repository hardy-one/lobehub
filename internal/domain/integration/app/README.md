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
- `KeyVaultCipher`：`internal/platform/crypto.KeyVaultsGateKeeper` 到
  `integration.SecretCipher` 的适配器（解密要求 `WasAuthentic`）。
- `actor.go` / `errors.go`：actor 归一化、workspace 活跃角色加载、store sentinel
  到调用者安全 app 错误的映射。

验证：`go test -count=1 ./internal/domain/integration/app/...`（纯单测）以及
`api` 包的真实 PG 端到端测试覆盖编排路径。
