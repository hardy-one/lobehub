# edge — 共享边缘认证与数据面

`internal/edge` 为 `lobe-core` 与 `lobe-gateway` 提供共享的认证/授权基础件：

- `authn`：五类主体、API Key、OIDC、Browser Session、内部令牌与 Webhook 验签规则；
- `authn/store`：API Key 与 workspace membership 的 L3 SQL store；
- `server` / `app` / `middleware` / `webapi`：`lobe-core` 的 ConnectRPC/HTTP 入口与中间件；
- `assembly`：`lobe-core` 可运行装配。

`lobe-gateway` 的 Browser Session / OIDC 用户状态 SQL 适配与 HTTP 接线位于
`internal/gateway/auth`。它们只适配 `identity/store` 中已交付的 `AuthSessionStore` /
`UserProfileStore` 到 `authn` 端口，不复制 SQL 或验证规则；`lobe-core` 既有装配保持兼容。
领域权限仍由各 domain 提供，例如 Device Gateway 复用
`integration/app.DeviceService.CheckDeviceExecAccess`。
