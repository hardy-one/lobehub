# edge/authn — 认证原语与内部 Operation Token 装配

`internal/edge/authn` 实现五类认证主体（API Key / OIDC / Browser Session /
Webhook / Internal）的纯逻辑验证器与统一 `Authenticator` 管线，不直接访问
数据库或网络；SQL adapter 位于 `internal/edge/authn/store`。

## L4A-3 内部令牌装配

- `Authenticator.Internal` 字段接受 `*HeteroOperationVerifier`（RS256
  `hetero-operation` JWT，issuer `urn:lobehub:internal`，audience
  `urn:lobehub:hetero-operation`，purpose `hetero-operation`）。
- `AuthenticateOperationToken(ctx, req, edge)` 直接从 `Authorization: Bearer`
  验证 operation token，并校验 `X-Workspace-Id` 与 token `workspace_id` 绑定；
  成功返回带 `PrincipalInternal`、`HeteroOperationID` 与 capability 集合的
  `HeteroOperationResult`。
- `Authenticator.Authenticate` 在 `TransportTRPC` 与 `TransportRouteHandler`
  上识别 Bearer operation token（`Method="internal_operation"`），使
  `GetTopicTranscriptOperation` 等受 `PrincipalInternal + HeteroOperationID`
  保护的 ConnectRPC 可被内部运行期直接调用；失败仍按原表面顺序回退。
- `HeteroOperationResult.AuthorizeRoute(ctx, route, liveness)` 继续按路由表
  校验 capability，并通过 `OperationLivenessPort` 复查 operation 存活。
- `store.OperationLivenessStore`（真实 PG）实现 `OperationLivenessPort`：查询
  `agent_operations`，仅允许 `status='running'` 的行，返回
  `UserID/WorkspaceID/OperationID`。
- `edge/assembly` 从 `LOBE_INTERNAL_JWKS`（可选）解析 RS256 JWKS，
  `buildAuthenticator` 装配 `HeteroOperationVerifier`，并构造
  `Runtime.InternalVerifier()` 与 `Runtime.OperationLiveness()`；
  `JWKS_KEY`/`ENABLE_OIDC` 仍保持显式拒绝（OIDC user/session store 未交付）。
- `InterventionHandler` 支持 `WithInterventionResolvedHook` /
  `WithInterventionCancelledHook`，由 `edge/assembly` 透传，供
  `AgentRuntime` Step executor 在干预决策提交后续跑 operation。
