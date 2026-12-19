# integration/core — 纯规则（无 I/O）

- 枚举与校验：device id / client identity source / metadata（最多 20 键、
  key ≤64、value ≤200）/ working_dirs（≤20 项且 path 非空）/ visibility；
  connector identifier/name/status/source/MCP URL(http/https)/visibility；
  inbound webhook kind/status/name/instructions/dedupe key/secret；exec grant note。
- 访问规则：
  - `CanEditWorkspaceDevice`（owner / 注册者 / public 的 admin）
  - `CanOperateWorkspaceDevice`（public 非 viewer 或编辑权限）
  - `CanWriteWorkspace` / `CanGrantExecTo`
  - `CanMaintainConnector` / `CanManageConnectorCredentials` /
    `CanChangeConnectorVisibility`
  - `CanManageInboundWebhook` / `CanConfigureInboundWebhook`
- `SanitizeConnectorOIDCConfig`：响应前移除 `clientSecret` / `client_secret`。
- 错误：`ViolationError` 风格 `ValidationError{Field, Reason}`。

验证：`go test -count=1 ./internal/domain/integration/core/...`。
